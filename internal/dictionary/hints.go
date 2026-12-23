package dictionary

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"

	"github.com/tsundoku-shelf/tsundoku/internal/dictionary/postag"
)

// Word hints: a short explanation for rare words, shown above them in the reader ("Word Wise").
//
// While installing, the importer keeps the first usable gloss and the synonyms of every entry
// (hint_src). Once the frequency list is loaded (freq: word_norm -> Zipf), buildHints turns them
// into hints(word_norm, hint). At read time the thresholds below decide which words get one.
//
// Senses with an annotation (annotations.go, sense_hints) are preferred: their level and hint win.
// The rules of this file are the fallback for words and senses without one.

const (
	maxHintLen   = 44 // bytes
	maxHintWords = 7
	// A synonym is only used if it is clearly more common than the word and common enough in itself.
	synonymMargin = 1.0
	synonymMinZ   = 3.0
	// Words that are not in the frequency list (below Zipf 1) get this value.
	unknownZipf = 0.0
	// An unknown word is only hinted if it looks like a real word.
	minUnknownLen = 4
	// Two readings of a word whose lemmas are this close in Zipf are too close to call: no hint.
	ambiguityMargin = 0.5
	// hintsVersion is stored in meta.hints. 1: first version; 2: casefolded frequencies, no cut before
	// relative clauses, no pronoun-only hints; 3: hints are complete phrases or nothing (see
	// hintFromGloss); 4: word formation (parts), grammar-form entries are forms, German noun phrases end in
	// their head noun; 5: annotations per sense with a level and a hint (sense_hints). Older installs keep
	// working (the reading side compensates) but are reported as outdated.
	hintsVersion = 5
)

// HintLevels maps the reader's level (1..5) to the Zipf threshold: words rarer than this get a
// hint. The Zipf scale is log10 of the frequency per billion words: 3 is one word in a million,
// 4 one in 100,000, 5 one in 10,000.
var HintLevels = [5]float64{2.3, 3.0, 3.4, 3.7, 4.0}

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

// relativePronouns start a relative clause; a gloss is never cut before one (", der ...").
var relativePronouns = map[string]bool{
	"der": true, "die": true, "das": true, "welcher": true, "welche": true, "welches": true, "dem": true,
	"den": true, "deren": true, "dessen": true, "wo": true, "wer": true, "was": true,
	"who": true, "which": true, "that": true, "whose": true,
}

// weakWords are pronouns, indefinite words and articles: a hint made of nothing else says nothing.
var weakWords = map[string]bool{
	"jemand": true, "jemanden": true, "jemandem": true, "jemandes": true, "etwas": true, "man": true,
	"irgendjemand": true, "irgendwer": true, "irgendetwas": true, "irgendwas": true, "wer": true, "was": true,
	"person": true, "mensch": true, "sache": true, "ding": true, "personen": true,
	"someone": true, "something": true, "somebody": true, "anyone": true, "anything": true, "one": true,
	"thing": true, "people": true, "somewhat": true, "stuff": true,
	"ein": true, "eine": true, "einer": true, "einem": true, "einen": true, "eines": true, "der": true,
	"die": true, "das": true, "a": true, "an": true, "the": true,
}

// isWeakHint reports whether a hint consists only of pronouns, indefinite words and articles
// ("jemand", "etwas", "a person", "eine Person").
func isWeakHint(h string) bool {
	f := strings.Fields(strings.ToLower(h))
	if len(f) == 0 || isGrammarHint(h) {
		return true
	}
	for _, w := range f {
		if !weakWords[strings.Trim(w, ".,;:!?\"'„“«»()")] {
			return false
		}
	}
	return true
}

// grammarWords describe inflection, not meaning: a hint with one of them is grammar metadata.
var grammarWords = map[string]bool{
	"hilfsverb": true, "partizip": true, "präsens": true, "präteritum": true, "plural": true, "singular": true,
	"genitiv": true, "dativ": true, "akkusativ": true, "nominativ": true, "konjunktiv": true, "imperativ": true,
	"infinitiv": true, "komparativ": true, "superlativ": true, "deklination": true, "konjugation": true,
	"auxiliary": true, "participle": true, "inflection": true, "inflected": true, "gerund": true,
	"flexion": true, "perfekt": true, "futur": true, "deklinierte": true, "konjugierte": true,
}

// isGrammarHint reports whether a hint contains a grammar term ("Hilfsverb", "plural of").
func isGrammarHint(h string) bool {
	for _, w := range strings.Fields(strings.ToLower(h)) {
		if grammarWords[strings.Trim(w, ".,;:!?\"'„“«»()")] {
			return true
		}
	}
	return false
}

// startsRelative reports whether s begins with a relative pronoun.
func startsRelative(s string) bool {
	f := strings.Fields(strings.ToLower(s))
	return len(f) > 0 && relativePronouns[f[0]]
}

// hasRelativeComma reports whether g has a comma before a relative pronoun (the clause belongs to the
// definition, so the gloss must not be cut there).
func hasRelativeComma(g string) bool {
	for i := 0; i < len(g); i++ {
		if g[i] == ',' && startsRelative(g[i+1:]) {
			return true
		}
	}
	return false
}

// rewriteWer turns the common German definition "jemand, der X" into "wer X" ("etwas, das X" into
// "was X"). ok is false if g does not have that shape.
func rewriteWer(g string) (string, bool) {
	i := strings.Index(g, ",")
	if i < 0 {
		return "", false
	}
	head := strings.ToLower(strings.TrimSpace(g[:i]))
	rest := strings.Fields(g[i+1:])
	if len(rest) < 2 {
		return "", false
	}
	pron := strings.ToLower(rest[0])
	body := strings.Join(rest[1:], " ")
	switch head {
	case "jemand", "eine person", "person", "ein mensch", "mensch", "derjenige", "diejenige":
		if pron == "der" || pron == "die" {
			return "wer " + body, true
		}
	case "etwas", "ein ding", "eine sache", "dasjenige":
		if pron == "das" {
			return "was " + body, true
		}
	}
	return "", false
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
		if !ok || z < wz+synonymMargin || z < synonymMinZ || isWeakHint(s) {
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
func buildHints(ctx context.Context, tx *sql.Tx, lang string, zipf map[string]float32) (int64, error) {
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
			h = hintFromGloss(gloss, wn, pos, lang)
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
	if _, err := tx.ExecContext(ctx, `DROP TABLE hint_src; INSERT OR REPLACE INTO meta (key, value) VALUES ('hints', '`+strconv.Itoa(hintsVersion)+`')`); err != nil {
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
	return batches(keys, func(args []any) error { return s.run(ctx, args, fn) })
}

// query calls scan for every row of the keys.
func (s *inStmt) query(ctx context.Context, keys []string, scan func(*sql.Rows) error) error {
	return batches(keys, func(args []any) error {
		rows, err := s.st.QueryContext(ctx, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	})
}

// batches calls fn with the keys in arguments of hintBatch.
func batches(keys []string, fn func(args []any) error) error {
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
		if err := fn(args); err != nil {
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

type hintStmts struct {
	freq, hint, forms, pos *inStmt
	// nil for dictionaries installed before annotations (no sense_hints table).
	sense  *inStmt
	senses *sql.Stmt // senses_json of an entry
}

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
	if h.pos, err = prepareIn(s.db, `SELECT word_norm, pos FROM entries WHERE word_norm IN (?)`); err != nil {
		return
	}
	if s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'sense_hints'`).Scan(&ok) == nil && ok == 1 {
		if h.sense, err = prepareIn(s.db, `SELECT word_norm, entry_id, sense, word, pos, level, hint FROM sense_hints
			WHERE word_norm IN (?) ORDER BY word_norm, ord`); err != nil {
			return
		}
		if h.senses, err = s.db.Prepare(`SELECT senses_json FROM entries WHERE id = ?`); err != nil {
			return
		}
	}
	s.hints = &h
}

// HasHints reports whether the dictionary was installed with frequencies and hints.
func (s *Store) HasHints() bool { return s.hints != nil }

// HintsOutdated reports whether the hints were built by an older version (see hintsVersion). They still
// work, with the fixes that can be made when reading, but a reinstall improves them.
func (s *Store) HintsOutdated() bool {
	if s.hints == nil {
		return false
	}
	var v string
	if s.db.QueryRow(`SELECT value FROM meta WHERE key = 'hints'`).Scan(&v) != nil {
		return true
	}
	n, err := strconv.Atoi(v)
	return err != nil || n < hintsVersion
}

// fold is wordfreq's preprocessing of a word (Python str.casefold after NFC): the frequency list
// holds "weiss" and "gross" where the dictionaries have "weiß" and "groß".
func fold(f cases.Caser, n string) string { return f.String(n) }

// reading is one candidate meaning of a word: the word itself as a headword, or a lemma it is a form of.
type reading struct {
	lemma string
	hint  string // "" if the reading has none (or only a useless one)
	z     float64
	known bool
	pos   []string // parts of speech of the entries of the lemma (see posMatches)
}

// HintToken is a word of a sentence with the part of speech the tagger gave it ("" if unknown).
type HintToken struct {
	Word string
	Tag  string // UPOS tag, see internal/dictionary/postag
}

// Hints returns a short explanation for each of the words that is rarer than the threshold of level
// (1..5, see HintLevels). The keys of the result are the words as given. Without a sentence there is
// no part-of-speech tagging; see HintsInContext for the better variant, which is what the reader uses.
//
// A word can have several readings: it is a headword itself ("weiß", the colour) and a form of other
// lemmas ("weiß" of "wissen"). Without part-of-speech tagging the reading is chosen by frequency: the
// word is as common as its most common reading, and only that reading's hint is shown. If the most
// common reading has no hint, or another reading with a different hint is within ambiguityMargin
// of it, there is no hint. Frequencies are looked up the way wordfreq stores them (casefolded).
// Words that are not in the frequency list are hinted only if they have a hint and at least four letters.
//
// If the winning reading is annotated, the annotations decide instead of these rules (see wordEase and
// annotatedDecision) and the hint is that of its primary sense; here there is no sentence, so no other
// sense is ever chosen.
func (s *Store) Hints(ctx context.Context, words []string, level int) (map[string]string, error) {
	if s.hints == nil {
		return nil, ErrNoHints
	}
	if len(words) > MaxHintWords {
		words = words[:MaxHintWords]
	}
	toks := make([]HintToken, len(words))
	for i, w := range words {
		toks[i].Word = w
	}
	res, err := s.hintTokens(ctx, toks, nil, level)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for i, h := range res {
		if h != "" {
			out[words[i]] = h
		}
	}
	return out, nil
}

// PositionedHint is a hint for token Token of sentence Sentence.
type PositionedHint struct {
	Sentence, Token int
	Hint            string
}

// MaxHintTokens is how many tokens one request may contain.
const MaxHintTokens = 20000

// HintsInContext is Hints for whole sentences. Every sentence is the list of its tokens in order: the
// words and the punctuation marks (no whitespace), as a text segmenter produces them. The sentences
// are tagged with the part-of-speech tagger of the language (when there is one), and a word's reading
// is chosen among the readings of the right part of speech. Tokens without letters are only context.
func (s *Store) HintsInContext(ctx context.Context, sentences [][]string, level int) ([]PositionedHint, error) {
	if s.hints == nil {
		return nil, ErrNoHints
	}
	tagger, _ := postag.Load(s.lang)
	var toks []HintToken
	type pos struct{ s, t int }
	var at []pos
	var ids []int // sentence of every token
	for si, sent := range sentences {
		var tags []string
		if tagger != nil {
			tags = tagger.Tag(sent)
		}
		for ti, w := range sent {
			if len(toks) >= MaxHintTokens {
				break
			}
			tok := HintToken{Word: w}
			if tags != nil {
				tok.Tag = tags[ti]
			}
			toks = append(toks, tok)
			at = append(at, pos{si, ti})
			ids = append(ids, si)
		}
	}
	res, err := s.hintTokens(ctx, toks, ids, level)
	if err != nil {
		return nil, err
	}
	out := []PositionedHint{}
	for i, h := range res {
		if h != "" {
			out = append(out, PositionedHint{at[i].s, at[i].t, h})
		}
	}
	return out, nil
}

// hintTokens returns the hint of every token ("" for none). sentences gives the sentence of every token
// (tokens of a sentence are adjacent); nil if the tokens are no sentences.
func (s *Store) hintTokens(ctx context.Context, toks []HintToken, sentences []int, level int) ([]string, error) {
	if err := s.acquireHints(ctx); err != nil {
		return nil, err
	}
	defer s.releaseHints()
	level = max(1, min(level, len(HintLevels)))
	limit := HintLevels[level-1]
	folder := cases.Fold()
	norms := make([]string, len(toks))
	uniq := map[string]bool{}
	var keys []string
	for i, tk := range toks {
		if len(tk.Word) > 100 {
			continue
		}
		n := Normalize(tk.Word)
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
	poses := map[string][]string{}
	hs := s.hints
	// zipfOf is the frequency under the word's own key or its casefolded one, whichever is higher.
	zipfOf := func(n string) (float64, bool) {
		z, ok := zipf[n]
		if fz, fok := zipf[fold(folder, n)]; fok && (!ok || fz > z) {
			z, ok = fz, true
		}
		return z, ok
	}
	withFolds := func(ks []string) []string {
		out := slices.Clone(ks)
		for _, k := range ks {
			if f := fold(folder, k); f != k {
				out = append(out, f)
			}
		}
		return out
	}
	if err := hs.freq.each(ctx, withFolds(keys), func(a, _ string, z float64) { zipf[a] = z }); err != nil {
		return nil, err
	}
	if err := hs.hint.each(ctx, keys, func(a, b string, _ float64) { hint[a] = b }); err != nil {
		return nil, err
	}
	// Inflected forms: all of them, also of headwords (weiß is the adjective and a form of wissen).
	var lemmaKeys []string
	seenLemma := map[string]bool{}
	if err := hs.forms.each(ctx, keys, func(f, l string, _ float64) {
		lemmas[f] = append(lemmas[f], l)
		if !seenLemma[l] {
			seenLemma[l] = true
			lemmaKeys = append(lemmaKeys, l)
		}
	}); err != nil {
		return nil, err
	}
	if err := hs.freq.each(ctx, withFolds(lemmaKeys), func(a, _ string, z float64) { zipf[a] = z }); err != nil {
		return nil, err
	}
	if err := hs.hint.each(ctx, lemmaKeys, func(a, b string, _ float64) { hint[a] = b }); err != nil {
		return nil, err
	}
	annotated := map[string][]senseHint{}
	if hs.sense != nil {
		ks := slices.Clone(keys)
		for _, l := range lemmaKeys {
			if !uniq[l] {
				ks = append(ks, l)
			}
		}
		if err := s.loadSenseHints(ctx, ks, annotated); err != nil {
			return nil, err
		}
	}
	// The parts of speech of the entries decide between readings once the tagger has spoken.
	tagged := slices.ContainsFunc(toks, func(t HintToken) bool { return t.Tag != "" })
	// With annotations they are always needed: every headword is a reading and some words are left out.
	if tagged || hs.sense != nil {
		add := func(a, b string, _ float64) { poses[a] = append(poses[a], b) }
		if err := hs.pos.each(ctx, append(slices.Clone(keys), lemmaKeys...), add); err != nil {
			return nil, err
		}
	}

	usable := func(h string) string {
		if isWeakHint(h) {
			return "" // hints of dictionaries installed before they were checked: "jemand"
		}
		return h
	}
	memo := map[string]decision{}
	easyMemo := map[string]float64{}
	// decide is what does not depend on the sentence.
	decide := func(n, tag string, lower, upper bool) decision {
		ease, never := s.wordEase(n, lemmas[n], annotated, lower)
		if never {
			return decision{}
		}
		var rs []reading
		z, known := zipfOf(n)
		// With annotations every headword is a reading, so that a common word without a hint does not lose
		// to a rare lemma.
		if h, ok := hint[n]; ok || hs.sense != nil && len(poses[n]) > 0 {
			rs = append(rs, reading{n, usable(h), z, known, poses[n]})
		}
		for _, l := range lemmas[n] {
			lz, lk := zipfOf(l)
			rs = append(rs, reading{l, usable(hint[l]), lz, lk, poses[l]})
		}
		rs = preferTagged(rs, tag)
		if len(rs) == 0 {
			return decision{}
		}
		slices.SortStableFunc(rs, func(a, b reading) int { return cmp.Compare(b.z, a.z) })
		if senses, ok := s.annotatedEntry(annotated[rs[0].lemma], rs[0].pos, tag, lower); ok {
			// Neither the frequency limit nor the effective difficulty applies.
			switch {
			case ease > level,
				known && z >= maxAnnotatedZipf || rs[0].known && rs[0].z >= maxAnnotatedZipf,
				known && z >= functionWordZipf && isFunctionWord(poses[n]),
				s.lang == "en" && upper && slices.ContainsFunc(poses[n], isNamePos):
				return decision{}
			}
			return s.annotatedDecision(rs, senses, n, tag, lower, annotated, poses)
		}
		for _, r := range rs {
			if r.lemma != n && r.known {
				known = true
				z = max(z, r.z)
			}
		}
		// Without any hint there is nothing to show, and the effective difficulty is expensive.
		if (!known || z < limit) && slices.ContainsFunc(rs, func(r reading) bool { return r.hint != "" }) {
			// Rare but easy: made of common words or a common stem and an affix.
			for _, w := range append([]string{n}, lemmas[n]...) {
				e, ok := easyMemo[w]
				if !ok {
					e = s.easyZipf(ctx, w)
					easyMemo[w] = e
				}
				if e > 0 {
					known, z = true, max(z, e)
				}
			}
		}
		return decision{hint: pickHint(rs, n, z, known, limit)}
	}
	var chooser *contextChooser
	lo, hi := 0, 0 // the sentence of the current token
	out := make([]string, len(toks))
	for i, tk := range toks {
		n := norms[i]
		if n == "" {
			continue
		}
		lower := s.lang == "en" && startsLower(tk.Word)
		upper := s.lang == "en" && startsUpper(tk.Word)
		key := n + "\x00" + tk.Tag
		switch {
		case lower:
			key += "\x00l"
		case upper:
			key += "\x00u"
		}
		d, ok := memo[key]
		if !ok {
			d = decide(n, tk.Tag, lower, upper)
			memo[key] = d
		}
		out[i] = d.hint
		if d.senses == nil || sentences == nil {
			continue
		}
		if chooser == nil {
			chooser = s.newContextChooser()
		}
		if i >= hi {
			for lo, hi = i, i+1; lo > 0 && sentences[lo-1] == sentences[i]; lo-- {
			}
			for hi < len(toks) && sentences[hi] == sentences[i] {
				hi++
			}
		}
		h, err := chooser.hint(ctx, d, toks, max(lo, i-contextWindow), min(hi, i+contextWindow+1), i, n)
		if err != nil {
			return nil, err
		}
		out[i] = h
	}
	return out, nil
}

// preferTagged keeps the readings whose part of speech fits the tag; if none does (or there is no tag)
// all readings stay.
func preferTagged(rs []reading, tag string) []reading {
	if tag == "" {
		return rs
	}
	var fit []reading
	for _, r := range rs {
		if posFits(tag, r.pos) {
			fit = append(fit, r)
		}
	}
	if len(fit) == 0 {
		return rs
	}
	return fit
}

// pickHint applies the frequency and ambiguity rules to the readings of the word n, whose own
// frequency (the highest among its readings) is z.
func pickHint(rs []reading, n string, z float64, known bool, limit float64) string {
	if known {
		if z >= limit {
			return ""
		}
	} else if utf8.RuneCountInString(n) < minUnknownLen {
		return ""
	}
	rs = slices.Clone(rs)
	slices.SortStableFunc(rs, func(a, b reading) int { return cmp.Compare(b.z, a.z) })
	best := rs[0]
	if best.hint == "" {
		return ""
	}
	for _, r := range rs[1:] {
		if r.hint != best.hint && best.z-r.z <= ambiguityMargin {
			return ""
		}
	}
	return best.hint
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}
