package dictionary

import (
	"context"
	"encoding/json"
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
	var z float64
	if s.db.QueryRowContext(ctx, `SELECT zipf FROM freq WHERE word_norm = ?`, w).Scan(&z) == nil {
		return z, true
	}
	if f := fold(cases.Fold(), w); f != w && s.db.QueryRowContext(ctx, `SELECT zipf FROM freq WHERE word_norm = ?`, f).Scan(&z) == nil {
		return z, true
	}
	return 0, false
}

// easyPart reports the frequency of w if it is a headword (or form) at least as common as easyPartZipf.
func (s *Store) easyPart(ctx context.Context, w string) (float64, bool) {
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
	rows, err := s.db.QueryContext(ctx, `SELECT senses_json FROM entries WHERE word_norm = ?`, w)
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
	return n > 0
}

// easyZipf returns the effective frequency of a transparent compound or derivation, 0 otherwise.
func (s *Store) easyZipf(ctx context.Context, w string) float64 {
	if utf8.RuneCountInString(w) < 2*minPartLen {
		return 0
	}
	z, ok := s.compoundZipf(ctx, w, 0)
	if dz, dok := s.derivedZipf(ctx, w, 0); dok && (!ok || dz > z) {
		z, ok = dz, true
	}
	if !ok || s.figurativeOnly(ctx, w) {
		return 0
	}
	return z - easyPenalty
}

// compoundZipf splits w into parts that are all common words: the lowest frequency of the parts.
// German parts may carry a Fugen letter ("Regen|s|mantel"); English compounds are closed ("rain|coat").
func (s *Store) compoundZipf(ctx context.Context, w string, depth int) (float64, bool) {
	r := []rune(w)
	for i := len(r) - minPartLen; i >= minPartLen; i-- {
		tz, ok := s.easyPart(ctx, string(r[i:]))
		if !ok {
			continue
		}
		head := string(r[:i])
		if hz, ok := s.easyHead(ctx, head); ok {
			return min(tz, hz), true
		}
		if depth < 2 {
			if hz, ok := s.compoundZipf(ctx, head, depth+1); ok {
				return min(tz, hz), true
			}
		}
	}
	return 0, false
}

func (s *Store) easyHead(ctx context.Context, head string) (float64, bool) {
	if z, ok := s.easyPart(ctx, head); ok {
		return z, true
	}
	if s.lang == "de" {
		for _, f := range fugen {
			if f == "" {
				continue
			}
			if b, ok := strings.CutSuffix(head, f); ok {
				if z, ok := s.easyPart(ctx, b); ok {
					return z, true
				}
			}
		}
	}
	return 0, false
}

// derivedZipf strips productive affixes: the frequency of the stem if it is a common word.
func (s *Store) derivedZipf(ctx context.Context, w string, depth int) (float64, bool) {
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
			if z, ok := s.easyPart(ctx, v); ok {
				return z, true
			}
		}
		if depth < 2 {
			for _, v := range stemVariants(st, s.lang) {
				if z, ok := s.derivedZipf(ctx, v, depth+1); ok {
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
