package dictionary

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/cases"
)

// Effective difficulty: rarity alone is not difficulty. A word that is made of common words ("raincoat",
// "Regenmantel") or of a common stem and a productive affix ("unhappiness", "Freundlichkeit") is easy
// to read although it is rare itself. easyZipf returns the frequency such a word is treated as having
// (the lowest of its parts or the stem, minus easyPenalty), or 0 if the word is not transparent. The
// hint threshold compares max(Zipf of the word, easyZipf) with the level. It is computed when reading,
// from the frequency list and the headwords, so it also works for dictionaries installed earlier.
const (
	easyPartZipf = 4.0 // parts and stems must be at least this common
	easyPenalty  = 0.5
	minPartLen   = 3

	// Word formation from Wiktionary is reliable: its parts may be less common than guessed ones.
	formationPartZipf = 3.3
	formationPenalty  = 0.3
	familyDepth       = 1
	relaxedPartLen    = 3 // parts of the relaxed guesses
)

var (
	enPrefixes = []string{"un", "re"}
	enSuffixes = []string{"ness", "less", "ful", "able", "ish", "ly", "er"}
	dePrefixes = []string{"un"}
	deSuffixes = []string{"erin", "ung", "heit", "keit", "lich", "los", "bar", "chen", "lein", "er"}
)

var figurativeTags = map[string]bool{
	"idiomatic": true, "figurative": true, "figuratively": true, "idiomatisch": true,
	"übertragen": true, "bildlich": true, "metaphoric": true,
}

// zipfOfWord looks a word up in the frequency list (casefolded as well).
func (s *Store) zipfOfWord(ctx context.Context, w string) (float64, bool) {
	if s.eff.freq == nil {
		return 0, false
	}
	var z float64
	if s.eff.freq.QueryRowContext(ctx, w).Scan(&z) == nil {
		return z, true
	}
	if f := fold(cases.Fold(), w); f != w && s.eff.freq.QueryRowContext(ctx, f).Scan(&z) == nil {
		return z, true
	}
	return 0, false
}

// easyPart reports the frequency of w if it is a headword (or form) at least as common as easyPartZipf.
func (s *Store) easyPart(ctx context.Context, w string, relaxed bool) (float64, bool) {
	if relaxed {
		// Relaxed guesses: longer parts, judged by the frequency of their family ("Spirale" with "Spiralen").
		if utf8.RuneCountInString(w) < relaxedPartLen || !s.has(ctx, w) {
			return 0, false
		}
		if z := s.familyZipf(ctx, w, 0); z >= formationPartZipf {
			return z, true
		}
		return 0, false
	}
	if utf8.RuneCountInString(w) < minPartLen {
		return 0, false
	}
	if z, ok := s.zipfOfWord(ctx, w); ok && z >= easyPartZipf && s.has(ctx, w) {
		return z, true
	}
	return 0, false
}

// figurativeOnly reports whether every sense of the word is marked idiomatic or figurative: the
// compound then means something other than its parts.
func (s *Store) figurativeOnly(ctx context.Context, w string) bool {
	if s.eff.senses == nil {
		return false
	}
	rows, err := s.eff.senses.QueryContext(ctx, w)
	if err != nil {
		return false
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var js string
		var senses []SenseJSON
		if rows.Scan(&js) != nil || json.Unmarshal([]byte(js), &senses) != nil {
			return false
		}
		for _, sn := range senses {
			n++
			fig := false
			for _, t := range sn.Tags {
				if figurativeTags[strings.ToLower(t)] {
					fig = true
				}
			}
			if !fig {
				return false
			}
		}
	}
	return rows.Err() == nil && n > 0
}

// easyZipf returns the effective frequency of a transparent compound or derivation, 0 otherwise.
// Word formation from Wiktionary (parts) is reliable and counts first; the guessed splits below are the
// fallback (and the only source in dictionaries installed before parts existed).
//
// The dictionary is read-only, so results are cached for the life of the Store (see effCache).
func (s *Store) easyZipf(ctx context.Context, w string) float64 {
	if z, ok := s.eff.cache.getEasy(w); ok {
		return z
	}
	z := s.computeEasyZipf(ctx, w)
	if ctx.Err() == nil { // queries of a cancelled context fail and yield 0: never cache that
		s.eff.cache.putEasy(w, z)
	}
	return z
}

func (s *Store) computeEasyZipf(ctx context.Context, w string) float64 {
	best := 0.0
	if z, ok := s.formationZipf(ctx, w); ok {
		best = z
	}
	if utf8.RuneCountInString(w) >= 2*minPartLen {
		for _, relaxed := range []bool{false, true} {
			z, ok := s.compoundZipf(ctx, w, 0, relaxed)
			if dz, dok := s.derivedZipf(ctx, w, 0, relaxed); dok && (!ok || dz > z) {
				z, ok = dz, true
			}
			if ok {
				pen := easyPenalty
				if relaxed {
					pen = formationPenalty
				}
				best = max(best, roundZipf(z-pen))
			}
		}
	}
	if best == 0 || s.figurativeOnly(ctx, w) {
		return 0
	}
	return best
}

func roundZipf(z float64) float64 { return math.Round(z*100) / 100 }

// partsOf is one analysis of a word from the parts table.
type partsOf struct{ parts, affixes []string }

// formations reads the analyses of w (none without a parts table).
func (s *Store) formations(ctx context.Context, w string) []partsOf {
	if !s.hasParts || s.eff.parts == nil {
		return nil
	}
	rows, err := s.eff.parts.QueryContext(ctx, w)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []partsOf
	last := int64(-1)
	for rows.Next() {
		var g int64
		var p, k string
		if rows.Scan(&g, &p, &k) != nil {
			return nil
		}
		if g != last || len(out) == 0 {
			out = append(out, partsOf{})
			last = g
		}
		cur := &out[len(out)-1]
		if k == kindAffix {
			cur.affixes = append(cur.affixes, p)
		} else {
			cur.parts = append(cur.parts, p)
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}

// formsOfLemma reads (up to 40) inflected forms of a lemma and releases the connection before returning.
func (s *Store) formsOfLemma(ctx context.Context, lemma string) []string {
	if s.eff.forms == nil {
		return nil
	}
	rows, err := s.eff.forms.QueryContext(ctx, lemma)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var f string
		if rows.Scan(&f) == nil {
			out = append(out, f)
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}

// familyZipf is the frequency of a word family: the highest Zipf value of the word, its lemmas and
// all their inflected forms, and (once, for a word derived from a single base) of that base's family:
// "erforschen" counts with "erforscht" and "forschen", "nageln" with "Nagel".
func (s *Store) familyZipf(ctx context.Context, w string, depth int) float64 {
	k := familyKey{w, depth}
	if z, ok := s.eff.cache.getFamily(k); ok {
		return z
	}
	z := s.computeFamilyZipf(ctx, w, depth)
	if ctx.Err() == nil {
		s.eff.cache.putFamily(k, z)
	}
	return z
}

func (s *Store) computeFamilyZipf(ctx context.Context, w string, depth int) float64 {
	members := []string{w}
	if ls, err := s.lemmas(ctx, w); err == nil {
		for _, l := range ls {
			members = append(members, l.lemma)
		}
	}
	best := 0.0
	seen := map[string]bool{}
	for _, m := range members {
		if seen[m] {
			continue
		}
		seen[m] = true
		if z, ok := s.zipfOfWord(ctx, m); ok {
			best = max(best, z)
		}
		// The rows are read completely and closed before the frequencies are looked up: holding a
		// connection while asking for another one deadlocks the pool under concurrent requests.
		for _, f := range s.formsOfLemma(ctx, m) {
			if seen[f] {
				continue
			}
			seen[f] = true
			if z, ok := s.zipfOfWord(ctx, f); ok {
				best = max(best, z)
			}
		}
	}
	if depth < familyDepth {
		for _, m := range members {
			for _, f := range s.formations(ctx, m) {
				if len(f.parts) == 1 && f.parts[0] != m {
					best = max(best, s.familyZipf(ctx, f.parts[0], depth+1))
				}
			}
		}
	}
	return best
}

// formationZipf: a word whose Wiktionary word formation consists of parts (apart from affixes) that all
// have a common family is as easy as the least common of them, minus formationPenalty.
func (s *Store) formationZipf(ctx context.Context, w string) (float64, bool) {
	best, found := 0.0, false
	for _, f := range s.formations(ctx, w) {
		if len(f.parts) == 0 {
			continue
		}
		low := 100.0
		for _, p := range f.parts {
			low = min(low, s.familyZipf(ctx, p, 0))
		}
		if low >= formationPartZipf {
			if z := roundZipf(low - formationPenalty); !found || z > best {
				best, found = z, true
			}
		}
	}
	return best, found
}

// compoundZipf splits w into parts that are all common words: the lowest frequency of the parts.
// German parts may carry a Fugen letter ("Regen|s|mantel"); English compounds are closed ("rain|coat").
func (s *Store) compoundZipf(ctx context.Context, w string, depth int, relaxed bool) (float64, bool) {
	r := []rune(w)
	for i := len(r) - minPartLen; i >= minPartLen; i-- {
		tz, ok := s.easyPart(ctx, string(r[i:]), relaxed)
		if !ok {
			continue
		}
		head := string(r[:i])
		if hz, ok := s.easyHead(ctx, head, relaxed); ok {
			return min(tz, hz), true
		}
		if depth < 2 {
			if hz, ok := s.compoundZipf(ctx, head, depth+1, relaxed); ok {
				return min(tz, hz), true
			}
		}
	}
	return 0, false
}

func (s *Store) easyHead(ctx context.Context, head string, relaxed bool) (float64, bool) {
	if z, ok := s.easyPart(ctx, head, relaxed); ok {
		return z, true
	}
	if s.lang == "de" {
		// The final -e of the first part may drop out: Spiral|arm from Spirale.
		if z, ok := s.easyPart(ctx, head+"e", relaxed); ok {
			return z, true
		}
		for _, f := range fugen {
			if f == "" {
				continue
			}
			if b, ok := strings.CutSuffix(head, f); ok {
				if z, ok := s.easyPart(ctx, b, relaxed); ok {
					return z, true
				}
			}
		}
	}
	return 0, false
}

// derivedZipf strips productive affixes: the frequency of the stem if it is a common word.
func (s *Store) derivedZipf(ctx context.Context, w string, depth int, relaxed bool) (float64, bool) {
	pre, suf := enPrefixes, enSuffixes
	if s.lang == "de" {
		pre, suf = dePrefixes, deSuffixes
	}
	var stems []string
	for _, p := range pre {
		if b, ok := strings.CutPrefix(w, p); ok {
			stems = append(stems, b)
		}
	}
	// German verbs from nouns: nageln from Nagel, hämmern from Hammer.
	if s.lang == "de" && (strings.HasSuffix(w, "eln") || strings.HasSuffix(w, "ern")) {
		stems = append(stems, strings.TrimSuffix(w, "n"))
	}
	for _, x := range suf {
		if b, ok := strings.CutSuffix(w, x); ok && utf8.RuneCountInString(b) >= minPartLen+boolInt(x == "er" || x == "ly") {
			stems = append(stems, b)
		}
	}
	for _, st := range stems {
		if utf8.RuneCountInString(st) < minPartLen {
			continue
		}
		for _, v := range stemVariants(st, s.lang) {
			if z, ok := s.easyPart(ctx, v, relaxed); ok {
				return z, true
			}
		}
		if depth < 2 {
			for _, v := range stemVariants(st, s.lang) {
				if z, ok := s.derivedZipf(ctx, v, depth+1, relaxed); ok {
					return z, true
				}
			}
		}
	}
	return 0, false
}

var deUmlaut = strings.NewReplacer("äu", "au", "ä", "a", "ö", "o", "ü", "u")

// stemVariants lists the spellings the stem may have as a word of its own ("happi" -> "happy",
// "runn" -> "run", "Rett" -> "retten", "Häus" -> "Haus").
func stemVariants(st, lang string) []string {
	out := []string{st, st + "e"}
	if lang == "de" {
		u := deUmlaut.Replace(st)
		out = append(out, st+"en", st+"n", u, u+"e", u+"en")
		return out
	}
	if b, ok := strings.CutSuffix(st, "i"); ok {
		out = append(out, b+"y")
	}
	if r := []rune(st); len(r) >= 3 && r[len(r)-1] == r[len(r)-2] {
		out = append(out, string(r[:len(r)-1]))
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
