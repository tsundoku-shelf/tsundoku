package dictionary

import (
	"context"
	"database/sql"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Word hints: a short explanation for rare words, shown above them in the reader ("Word Wise").
//
// While installing, the importer keeps the first usable gloss and the synonyms of every entry
// (hint_src). Once the frequency list is loaded (freq: word_norm -> Zipf), buildHints turns them
// into hints(word_norm, hint). At read time the thresholds below decide which words get one.

const (
	maxHintLen   = 32 // bytes
	maxHintWords = 5
	// A synonym is only used if it is clearly more common than the word and common enough in itself.
	synonymMargin = 1.0
	synonymMinZ   = 3.0
	// Words that are not in the frequency list (below Zipf 1) get this value.
	unknownZipf = 0.0
	// An unknown word is only hinted if it looks like a real word.
	minUnknownLen = 4
)

// HintLevels maps the reader's level (1..5) to the Zipf threshold: words rarer than this get a
// hint. The Zipf scale is log10 of the frequency per billion words: 3 is one word in a million,
// 4 one in 100,000, 5 one in 10,000.
var HintLevels = [5]float64{2.5, 3.0, 3.5, 3.75, 4.0}

// MaxHintWords is how many words one request may ask about.
const MaxHintWords = 2000

var nameTags = map[string]bool{
	"name": true, "proper noun": true, "proper-noun": true, "eigenname": true, "vorname": true,
	"nachname": true, "familienname": true, "toponym": true, "prop": true,
}

var badSenseTags = map[string]bool{
	"obsolete": true, "archaic": true, "dialectal": true, "regional": true, "dated": true,
	"vulgar": true, "slur": true, "derogatory": true, "offensive": true, "ethnic-slur": true,
	"nonstandard": true, "misspelling": true, "veraltet": true,
}

var badGlossPrefixes = []string{
	"alternative", "abbreviation", "initialism", "acronym", "obsolete", "archaic", "misspelling",
	"plural of", "singular of", "synonym of", "variant", "diminutive of", "form of", "short for",
	"contraction", "nonstandard", "eye dialect", "inflection", "present participle", "past participle",
	"gerund", "genitive", "dative", "(abbrev", "clipping", "ellipsis", "an inflection",
	"nebenform", "abkürzung", "kurzform", "partizip", "plural von", "präteritum", "genitiv", "imperativ",
	"veraltet", "siehe", "variante", "umgangssprachlich", "verkleinerungsform", "konjunktiv",
}

func isNamePos(pos string) bool { return nameTags[strings.ToLower(strings.TrimSpace(pos))] }

// hintFromGloss shortens a gloss to a few words: leading "(tags)" are dropped and the text is cut at
// the first ";", "," or "(". It returns "" if nothing short and clear is left.
func hintFromGloss(gloss, wordNorm string) string {
	g := strings.TrimSpace(gloss)
	// Leading markers: "(transitive) to walk" and "[1] Haus".
	for {
		switch {
		case strings.HasPrefix(g, "("):
			if i := strings.Index(g, ")"); i > 0 {
				g = strings.TrimSpace(g[i+1:])
				continue
			}
		case strings.HasPrefix(g, "["):
			if i := strings.Index(g, "]"); i > 0 {
				g = strings.TrimSpace(g[i+1:])
				continue
			}
		}
		break
	}
	if i := strings.IndexAny(g, ";,([:"); i >= 0 {
		g = g[:i]
	}
	g = strings.Trim(strings.TrimSpace(g), ".!?\"'„“«» ")
	if g == "" || len(g) > maxHintLen || utf8.RuneCountInString(g) < 2 {
		return ""
	}
	if len(strings.Fields(g)) > maxHintWords {
		return ""
	}
	low := strings.ToLower(g)
	for _, p := range badGlossPrefixes {
		if strings.HasPrefix(low, p) {
			return ""
		}
	}
	if strings.Contains(low, wordNorm) && len(wordNorm) >= 4 {
		return ""
	}
	return g
}

// hintFromSynonyms picks the most common synonym of one or two words that is clearly more common
// than the word itself.
func hintFromSynonyms(syns []string, wordNorm string, zipf map[string]float32) string {
	wz := float64(unknownZipf)
	if z, ok := zipf[wordNorm]; ok {
		wz = float64(z)
	}
	best, bestZ := "", -1.0
	for _, s := range syns {
		s = strings.TrimSpace(s)
		fields := strings.Fields(s)
		if len(fields) == 0 || len(fields) > 2 || len(s) > maxHintLen {
			continue
		}
		z := 100.0
		ok := true
		for _, f := range fields {
			n := Normalize(f)
			fz, known := zipf[n]
			if n == "" || !known || n == wordNorm {
				ok = false
				break
			}
			if float64(fz) < z {
				z = float64(fz)
			}
		}
		if !ok || z < wz+synonymMargin || z < synonymMinZ {
			continue
		}
		// Prefer a single word on a tie.
		if z > bestZ || (z == bestZ && len(fields) == 1 && strings.Contains(best, " ")) {
			best, bestZ = s, z
		}
	}
	return best
}

// buildFreq stores the frequency list; zipf is also returned for the hints.
func buildFreq(ctx context.Context, tx *sql.Tx, zipf map[string]float32) error {
	if _, err := tx.ExecContext(ctx, `CREATE TABLE freq (word_norm TEXT PRIMARY KEY, zipf REAL NOT NULL) WITHOUT ROWID`); err != nil {
		return err
	}
	ins, err := tx.PrepareContext(ctx, `INSERT INTO freq (word_norm, zipf) VALUES (?, ?)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	i := 0
	for w, z := range zipf {
		if i++; i%20000 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if _, err := ins.ExecContext(ctx, w, float64(z)); err != nil {
			return err
		}
	}
	return nil
}

// buildHints fills hints from hint_src and drops hint_src. Names are skipped; of a word with several
// entries the first one that is not a name decides.
func buildHints(ctx context.Context, tx *sql.Tx, zipf map[string]float32) (int64, error) {
	if _, err := tx.ExecContext(ctx, `CREATE TABLE hints (word_norm TEXT PRIMARY KEY, hint TEXT NOT NULL) WITHOUT ROWID`); err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.word_norm, e.pos, COALESCE(h.gloss, ''), COALESCE(h.syns, '')
		FROM entries e LEFT JOIN hint_src h ON h.entry_id = e.id ORDER BY e.id`)
	if err != nil {
		return 0, err
	}
	type hint struct{ w, h string }
	var out []hint
	seen := map[string]bool{}
	for rows.Next() {
		var wn, pos, gloss, syns string
		if err := rows.Scan(&wn, &pos, &gloss, &syns); err != nil {
			rows.Close()
			return 0, err
		}
		if isNamePos(pos) || seen[wn] || strings.ContainsAny(wn, " \t") {
			continue
		}
		seen[wn] = true
		var list []string
		if syns != "" {
			list = strings.Split(syns, "\n")
		}
		h := hintFromSynonyms(list, wn, zipf)
		if h == "" {
			h = hintFromGloss(gloss, wn)
		}
		if h != "" && Normalize(h) != wn {
			out = append(out, hint{wn, h})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	ins, err := tx.PrepareContext(ctx, `INSERT INTO hints (word_norm, hint) VALUES (?, ?)`)
	if err != nil {
		return 0, err
	}
	defer ins.Close()
	for i, h := range out {
		if i%20000 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
		}
		if _, err := ins.ExecContext(ctx, h.w, h.h); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE hint_src; INSERT OR REPLACE INTO meta (key, value) VALUES ('hints', '1')`); err != nil {
		return 0, err
	}
	return int64(len(out)), nil
}

// ---- reading ----

const hintBatch = 200

// inStmt is a prepared "... WHERE col IN (?, ... ?)" with hintBatch placeholders; short batches are
// padded with "" which matches nothing.
type inStmt struct{ st *sql.Stmt }

func prepareIn(db *sql.DB, query string) (*inStmt, error) {
	q := strings.Replace(query, "(?)", "("+strings.TrimSuffix(strings.Repeat("?,", hintBatch), ",")+")", 1)
	st, err := db.Prepare(q)
	if err != nil {
		return nil, err
	}
	return &inStmt{st}, nil
}

func (s *inStmt) each(ctx context.Context, keys []string, fn func(a, b string, z float64)) error {
	args := make([]any, hintBatch)
	for i := 0; i < len(keys); i += hintBatch {
		chunk := keys[i:min(i+hintBatch, len(keys))]
		for j := range args {
			if j < len(chunk) {
				args[j] = chunk[j]
			} else {
				args[j] = ""
			}
		}
		if err := s.run(ctx, args, fn); err != nil {
			return err
		}
	}
	return nil
}

func (s *inStmt) run(ctx context.Context, args []any, fn func(a, b string, z float64)) error {
	rows, err := s.st.QueryContext(ctx, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	for rows.Next() {
		var a, b string
		var z float64
		switch {
		case len(cols) == 2 && cols[1] == "zipf":
			err = rows.Scan(&a, &z)
		default:
			err = rows.Scan(&a, &b)
		}
		if err != nil {
			return err
		}
		fn(a, b, z)
	}
	return rows.Err()
}

type hintStmts struct{ freq, hint, forms *inStmt }

func (s *Store) prepareHints() {
	var ok int
	if s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('freq', 'hints')`).Scan(&ok) != nil || ok != 2 {
		return
	}
	var h hintStmts
	var err error
	if h.freq, err = prepareIn(s.db, `SELECT word_norm, zipf FROM freq WHERE word_norm IN (?)`); err != nil {
		return
	}
	if h.hint, err = prepareIn(s.db, `SELECT word_norm, hint FROM hints WHERE word_norm IN (?)`); err != nil {
		return
	}
	if h.forms, err = prepareIn(s.db, `SELECT form_norm, lemma_norm FROM forms WHERE form_norm IN (?)`); err != nil {
		return
	}
	s.hints = &h
}

// HasHints reports whether the dictionary was installed with frequencies and hints.
func (s *Store) HasHints() bool { return s.hints != nil }

// Hints returns a short explanation for each of the words that is rarer than the threshold of level
// (1..5, see HintLevels). The keys of the result are the words as given. A word is looked up as
// such and as the lemma of its inflected forms; the rarity is the highest Zipf value of those.
// Words that are not in the frequency list are hinted only if they have a hint and at least four letters.
func (s *Store) Hints(ctx context.Context, words []string, level int) (map[string]string, error) {
	if s.hints == nil {
		return nil, ErrNoHints
	}
	return s.hintsVia(ctx, words, level, s.hints.hint.each)
}

// hintText reads the hint text of normalised words: the explanations of the dictionary itself, or
// the translations of another one.
type hintText func(ctx context.Context, keys []string, fn func(a, b string, z float64)) error

// hintsVia is Hints with the source of the hint texts. The rarity and the lemmas (inflected forms) are
// always those of this dictionary, whose language the words are in.
func (s *Store) hintsVia(ctx context.Context, words []string, level int, text hintText) (map[string]string, error) {
	level = max(1, min(level, len(HintLevels)))
	limit := HintLevels[level-1]
	if len(words) > MaxHintWords {
		words = words[:MaxHintWords]
	}
	norms := make([]string, len(words))
	uniq := map[string]bool{}
	var keys []string
	for i, w := range words {
		if len(w) > 100 {
			continue
		}
		n := Normalize(w)
		if utf8.RuneCountInString(n) < 3 || !hasLetter(n) {
			continue
		}
		norms[i] = n
		if !uniq[n] {
			uniq[n] = true
			keys = append(keys, n)
		}
	}
	zipf := map[string]float64{}
	hint := map[string]string{}
	lemmas := map[string][]string{}
	hs := s.hints
	if err := hs.freq.each(ctx, keys, func(a, _ string, z float64) { zipf[a] = z }); err != nil {
		return nil, err
	}
	if err := text(ctx, keys, func(a, b string, _ float64) { hint[a] = b }); err != nil {
		return nil, err
	}
	// Inflected forms: through the lemma. Forms that are headwords themselves with a hint are done.
	var formKeys []string
	for _, k := range keys {
		if _, ok := hint[k]; !ok {
			formKeys = append(formKeys, k)
		}
	}
	var lemmaKeys []string
	seenLemma := map[string]bool{}
	if err := hs.forms.each(ctx, formKeys, func(f, l string, _ float64) {
		lemmas[f] = append(lemmas[f], l)
		if !seenLemma[l] {
			seenLemma[l] = true
			lemmaKeys = append(lemmaKeys, l)
		}
	}); err != nil {
		return nil, err
	}
	lemmaZipf := map[string]float64{}
	if err := hs.freq.each(ctx, lemmaKeys, func(a, _ string, z float64) { lemmaZipf[a] = z }); err != nil {
		return nil, err
	}
	if err := text(ctx, lemmaKeys, func(a, b string, _ float64) {
		if _, ok := hint[a]; !ok {
			hint[a] = b
		}
	}); err != nil {
		return nil, err
	}

	out := map[string]string{}
	for i, w := range words {
		n := norms[i]
		if n == "" {
			continue
		}
		h, known := hint[n], false
		z := unknownZipf
		if v, ok := zipf[n]; ok {
			z, known = v, true
		}
		// The best-known lemma with a hint wins; the word is as common as its most common lemma.
		bestLemmaZ := -1.0
		for _, l := range lemmas[n] {
			lz, ok := lemmaZipf[l]
			if ok {
				known = true
				z = max(z, lz)
			}
			if _, has := hint[n]; has {
				continue
			}
			if lh, has := hint[l]; has && (h == "" || lz > bestLemmaZ) {
				h, bestLemmaZ = lh, lz
			}
		}
		if h == "" {
			continue
		}
		if known {
			if z >= limit {
				continue
			}
		} else if utf8.RuneCountInString(n) < minUnknownLen {
			continue
		}
		out[w] = h
	}
	return out, nil
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}
