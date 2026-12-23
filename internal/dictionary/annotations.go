package dictionary

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"

	"github.com/tsundoku-shelf/tsundoku/internal/dictionary/postag"
)

// Word hint annotations: a level (1..5, or "never") and a short hint per Wiktionary sense, precomputed
// once and shipped as a gzipped JSONL file per language. The importer matches them to the senses it
// stores (see senseKey) and writes sense_hints; for annotated senses they replace the rules of hints.go,
// which remain the fallback for everything else.

const (
	maxAnnotationBytes = 128 << 20 // uncompressed
	maxAnnotationLine  = 64 << 10
	maxAnnotationHint  = 60 // bytes
	// maxAnnotatedSenses is how many senses of an entry were annotated (see annotatable).
	maxAnnotatedSenses = 4
	// contextWindow is how many tokens on each side of a word count as its sentence.
	contextWindow = 50
	// maxAnnotatedZipf: words at least this common get no annotated hint.
	maxAnnotatedZipf = 4.6
	// functionWordZipf: a word that is also a function word and at least this common gets none either.
	functionWordZipf = 3.0
	// minContextOverlap is how many words of the sentence another sense needs to replace the primary one.
	minContextOverlap = 2
)

// annotation is what the file says about a sense. level 0 means "never hint".
type annotation struct {
	level int8
	hint  string
}

// senseKey identifies a sense in the annotation file: the first 8 bytes (16 hex digits) of
// sha1(lang|word|pos|gloss), with word, pos and gloss as stored in entries and the whitespace of the
// gloss collapsed.
func senseKey(lang, word, pos, gloss string) uint64 {
	sum := sha1.Sum([]byte(lang + "|" + word + "|" + pos + "|" + strings.Join(strings.Fields(gloss), " ")))
	return binary.BigEndian.Uint64(sum[:8])
}

// readAnnotations reads an annotation file (gzip is detected by its header). Lines without a key (the
// header) and unusable lines are skipped; a file without any annotation is an error.
func readAnnotations(ctx context.Context, src io.Reader) (map[uint64]annotation, error) {
	br := bufio.NewReader(src)
	var r io.Reader = br
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, fmt.Errorf("read gzip: %w", err)
		}
		defer gz.Close()
		r = gz
	}
	limited := &io.LimitedReader{R: r, N: maxAnnotationBytes + 1}
	lines := bufio.NewReaderSize(limited, maxAnnotationLine)
	out := map[uint64]annotation{}
	tooLong := false // inside a line that does not fit into the buffer
	for n := 0; ; {
		line, err := lines.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			tooLong = true
			continue
		}
		if err != nil && err != io.EOF {
			return nil, err
		}
		if !tooLong {
			if k, a, ok := parseAnnotation(line); ok {
				out[k] = a
			}
		}
		tooLong = false
		if n++; n%5000 == 0 {
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
		}
		if err == io.EOF {
			break
		}
	}
	if limited.N <= 0 {
		return nil, fmt.Errorf("file is larger than %d MB", maxAnnotationBytes>>20)
	}
	if len(out) == 0 {
		return nil, errors.New("no annotations")
	}
	return out, nil
}

func parseAnnotation(line []byte) (uint64, annotation, bool) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return 0, annotation{}, false
	}
	var v struct {
		Key   string          `json:"key"`
		Level json.RawMessage `json:"level"`
		Hint  string          `json:"hint"`
	}
	if json.Unmarshal(line, &v) != nil || len(v.Key) != 16 {
		return 0, annotation{}, false
	}
	key, err := strconv.ParseUint(v.Key, 16, 64)
	if err != nil {
		return 0, annotation{}, false
	}
	if string(v.Level) == "null" {
		return key, annotation{}, true
	}
	level, err := strconv.Atoi(string(v.Level))
	hint := strings.Join(strings.Fields(v.Hint), " ")
	if err != nil || level < 1 || level > len(HintLevels) || hint == "" || len(hint) > maxAnnotationHint {
		return 0, annotation{}, false
	}
	return key, annotation{int8(level), hint}, true
}

// calibratedLevel adjusts the level of an annotation with the frequency (Zipf) of the word. English
// Wiktionary splits words into far more senses than the German one and the model gave level 1 to 43 % of
// them (German 12 %), also for words every reader has seen; so common English words get at least a
// middle level.
func calibratedLevel(lang string, level int, zipf float64) int {
	if lang != "en" {
		return level
	}
	switch {
	case zipf >= 4.0:
		return max(level, 4)
	case zipf >= 3.5:
		return max(level, 3)
	case zipf >= 3.0:
		return max(level, 2)
	}
	return level
}

// annotatable reports whether a sense was a candidate when the annotations were made. It must mirror
// the selection used to create the annotation files.
func annotatable(lang, gloss string) bool {
	g := strings.TrimSpace(gloss)
	low := strings.ToLower(g)
	if low == "" || strings.HasSuffix(g, ":") || isGrammarHint(g) ||
		strings.Contains(low, "abkürzung") || strings.Contains(low, "abbreviation") {
		return false
	}
	for _, p := range badGlossPrefixes {
		if strings.HasPrefix(low, p) {
			return false
		}
	}
	if lang == "en" && (strings.Contains(low, "spelling of") || strings.Contains(low, "form of") || strings.Contains(low, "misspelling")) {
		return false
	}
	return true
}

// neverSenseTags mark senses that are never explained.
var neverSenseTags = map[string]bool{
	"vulgar": true, "slur": true, "derogatory": true, "offensive": true, "ethnic-slur": true, "misspelling": true,
}

// candidateSenses returns the indexes of the senses of an entry that may be hinted, the primary one
// first: of the first maxAnnotatedSenses annotatable senses those without a never tag, plain ones
// before obsolete, dialectal, ... ones (otherwise in stored order).
func candidateSenses(lang string, senses []SenseJSON) []int {
	var plain, rest []int
	n := 0
	for i, sn := range senses {
		if !annotatable(lang, sn.Gloss) {
			continue
		}
		if n++; n > maxAnnotatedSenses {
			break
		}
		never, bad := false, false
		for _, t := range sn.Tags {
			never = never || neverSenseTags[t]
			bad = bad || badSenseTags[t]
		}
		switch {
		case never:
		case bad:
			rest = append(rest, i)
		default:
			plain = append(plain, i)
		}
	}
	return append(plain, rest...)
}

// buildSenseHints matches the annotations to the stored senses and returns the number of rows written.
// An entry is only stored if its primary sense is annotated; otherwise the rules apply to it.
func buildSenseHints(ctx context.Context, tx *sql.Tx, lang string, ann map[uint64]annotation, zipf map[string]float32) (int, error) {
	if _, err := tx.ExecContext(ctx, `CREATE TABLE sense_hints (
		word_norm TEXT NOT NULL, ord INTEGER NOT NULL, -- order of the rows of a word, entries together, primary sense first
		entry_id INTEGER NOT NULL, sense INTEGER NOT NULL, -- index into entries.senses_json
		word TEXT NOT NULL, pos TEXT NOT NULL,
		level INTEGER, hint TEXT NOT NULL, -- level NULL: never hint
		PRIMARY KEY (word_norm, ord)) WITHOUT ROWID`); err != nil {
		return 0, err
	}
	type row struct {
		wn        string
		ord       int
		id        int64
		sense     int
		word, pos string
		level     sql.NullInt64
		hint      string
	}
	var out []row
	ord := map[string]int{}
	folder := cases.Fold()
	rows, err := tx.QueryContext(ctx, `SELECT id, word, word_norm, pos, senses_json FROM entries ORDER BY id`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for n := 0; rows.Next(); n++ {
		if n%5000 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
		}
		var id int64
		var word, wn, pos, js string
		if err := rows.Scan(&id, &word, &wn, &pos, &js); err != nil {
			return 0, err
		}
		var senses []SenseJSON
		if isNamePos(pos) || json.Unmarshal([]byte(js), &senses) != nil {
			continue
		}
		z := float64(max(zipf[wn], zipf[fold(folder, wn)])) // like zipfOf; unknown words are 0
		for i, si := range candidateSenses(lang, senses) {
			a, ok := ann[senseKey(lang, word, pos, senses[si].Gloss)]
			if !ok {
				if i == 0 {
					break // the primary sense is not annotated
				}
				continue
			}
			r := row{wn: wn, ord: ord[wn], id: id, sense: si, word: word, pos: pos}
			if a.level != 0 && Normalize(a.hint) != wn {
				r.level = sql.NullInt64{Int64: int64(calibratedLevel(lang, int(a.level), z)), Valid: true}
				r.hint = a.hint
			}
			ord[wn]++
			out = append(out, r)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	rows.Close()
	ins, err := tx.PrepareContext(ctx, `INSERT INTO sense_hints (word_norm, ord, entry_id, sense, word, pos, level, hint) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer ins.Close()
	for i, r := range out {
		if i%20000 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
		}
		if _, err := ins.ExecContext(ctx, r.wn, r.ord, r.id, r.sense, r.word, r.pos, r.level, r.hint); err != nil {
			return 0, err
		}
	}
	return len(out), nil
}

// ---- reading ----

// senseHint is a row of sense_hints.
type senseHint struct {
	entry     int64
	sense     int
	word, pos string
	level     int // 0: never hint (and hint is "")
	hint      string
}

// loadSenseHints adds the rows of the words to into. No other query runs while the rows are open.
func (s *Store) loadSenseHints(ctx context.Context, keys []string, into map[string][]senseHint) error {
	return s.hints.sense.query(ctx, keys, func(rows *sql.Rows) error {
		var wn string
		var h senseHint
		var level sql.NullInt64
		if err := rows.Scan(&wn, &h.entry, &h.sense, &h.word, &h.pos, &level, &h.hint); err != nil {
			return err
		}
		h.level = int(level.Int64)
		into[wn] = append(into[wn], h)
		return nil
	})
}

// annotatedEntry picks the entry that decides for a reading: the senses (primary first) of the first
// entry whose part of speech fits the tag, or of the first entry at all if there is no tag or the
// dictionary has no entry of the word that fits (poses). annotated is false if the rules have to decide.
// For English a lower-case token never means a capitalised headword ("fritz" is not "Fritz"): if there
// are only those, the reading is annotated but has no senses.
func (s *Store) annotatedEntry(rows []senseHint, poses []string, tag string, lower bool) (senses []senseHint, annotated bool) {
	if len(rows) == 0 {
		return nil, false
	}
	keep := func(ok func(senseHint) bool) []senseHint {
		var out []senseHint
		for _, r := range rows {
			if ok(r) {
				out = append(out, r)
			}
		}
		return out
	}
	if lower && s.lang == "en" {
		rows = keep(func(r senseHint) bool { return !capitalised(r.word) })
		if len(rows) == 0 {
			return nil, true
		}
	}
	if tag != "" && posFits(tag, poses) {
		rows = keep(func(r senseHint) bool { return posFits(tag, []string{r.pos}) })
		if len(rows) == 0 {
			return nil, false
		}
	}
	n := 1
	for n < len(rows) && rows[n].entry == rows[0].entry {
		n++
	}
	return rows[:n], true
}

// isFunctionWord reports whether one of the parts of speech is that of a function word.
func isFunctionWord(poses []string) bool {
	for _, tag := range []string{postag.ADP, postag.PRON, postag.DET, postag.CCONJ, postag.SCONJ, postag.NUM, postag.INTJ} {
		if posFits(tag, poses) {
			return true
		}
	}
	return false
}

// wordEase is how hard the word of a token is by all annotated senses it could have: those of the word n
// and of all lemmas it is a form of. A word is only as hard as its easiest sense: level is the highest
// one, never is set if a sense is never hinted. Both are zero without annotations.
func (s *Store) wordEase(n string, lemmas []string, sh map[string][]senseHint, lower bool) (level int, never bool) {
	for _, w := range append([]string{n}, lemmas...) {
		for _, r := range sh[w] {
			if lower && s.lang == "en" && capitalised(r.word) {
				continue
			}
			level = max(level, r.level)
			never = never || r.level == 0
		}
	}
	return level, never
}

func capitalised(w string) bool {
	c, _ := utf8.DecodeRuneInString(w)
	return unicode.IsUpper(c)
}

// startsUpper reports whether the first letter of the token is upper case.
func startsUpper(w string) bool {
	for _, r := range w {
		if unicode.IsLetter(r) {
			return unicode.IsUpper(r)
		}
	}
	return false
}

// startsLower reports whether the first letter of the token is lower case.
func startsLower(w string) bool {
	for _, r := range w {
		if unicode.IsLetter(r) {
			return unicode.IsLower(r)
		}
	}
	return false
}

// decision is what hintTokens found for a word with a tag, whatever its sentence.
type decision struct {
	hint string // shown if the sentence does not say otherwise
	// Set if another sense of the entry, with another hint, may be meant in some sentence (senses[0] is
	// the primary one).
	senses []senseHint
	lemma  string // the reading
}

// annotatedDecision decides for a winning reading that is annotated and whose word is hard enough for
// the reader (see wordEase). rs are all readings, best first.
func (s *Store) annotatedDecision(rs []reading, senses []senseHint, n, tag string, lower bool,
	sh map[string][]senseHint, poses map[string][]string) decision {
	best := rs[0]
	if tag == postag.PROPN {
		// Names in novels must not be explained. The German tagger calls nouns names more often, so
		// there only words that are also a name are left out.
		if s.lang == "en" || slices.ContainsFunc(poses[n], isNamePos) || slices.ContainsFunc(poses[best.lemma], isNamePos) {
			return decision{}
		}
	}
	if len(senses) == 0 {
		return decision{}
	}
	primary := senses[0]
	for _, r := range rs[1:] {
		if best.z-r.z > ambiguityMargin {
			continue
		}
		other := r.hint
		if o, ok := s.annotatedEntry(sh[r.lemma], poses[r.lemma], tag, lower); ok {
			other = ""
			if len(o) > 0 {
				other = o[0].hint
			}
		}
		if other != primary.hint {
			return decision{}
		}
	}
	d := decision{hint: primary.hint, lemma: best.lemma}
	if slices.ContainsFunc(senses[1:], func(a senseHint) bool { return a.hint != primary.hint }) {
		d.senses = senses
	}
	return d
}

// contextChooser picks among the senses of an entry by the sentence, with caches for one request.
type contextChooser struct {
	s       *Store
	stmt    *sql.Stmt
	lemmas  map[string][]string
	entries map[int64][]SenseJSON
	keys    map[[2]int64]map[string]bool // content words of a sense
}

func (s *Store) newContextChooser() *contextChooser {
	return &contextChooser{s: s, stmt: s.hints.senses, lemmas: map[string][]string{},
		entries: map[int64][]SenseJSON{}, keys: map[[2]int64]map[string]bool{}}
}

func (c *contextChooser) senseSet(ctx context.Context, h senseHint) (map[string]bool, error) {
	k := [2]int64{h.entry, int64(h.sense)}
	if set, ok := c.keys[k]; ok {
		return set, nil
	}
	senses, ok := c.entries[h.entry]
	if !ok {
		var js string
		if err := c.stmt.QueryRowContext(ctx, h.entry).Scan(&js); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(js), &senses); err != nil {
			return nil, err
		}
		c.entries[h.entry] = senses
	}
	set := map[string]bool{}
	if h.sense < len(senses) {
		set = c.s.senseKeys(ctx, senses[h.sense].Gloss, senses[h.sense].Example, c.lemmas)
	}
	c.keys[k] = set
	return set, nil
}

// hint returns the hint of token i of the sentence toks[lo:hi]: that of the sense the sentence points
// to. It only chooses the text; whether there is a hint was decided before.
func (c *contextChooser) hint(ctx context.Context, d decision, toks []HintToken, lo, hi, i int, n string) (string, error) {
	// The word itself is not part of its context; every other word counts once.
	seen := map[string]bool{}
	for _, w := range []string{n, d.lemma, Normalize(d.senses[0].word)} {
		for _, k := range c.s.lemmaKeys(ctx, w, c.lemmas) {
			seen[k] = true
		}
	}
	var sent [][]string
	for j := lo; j < hi; j++ {
		if j == i || len(toks[j].Word) > 100 {
			continue
		}
		keys := c.s.sentenceKeys(ctx, toks[j].Word, toks[j].Tag, c.lemmas)
		if keys == nil || anyIn(keys, seen) {
			continue
		}
		for _, k := range keys {
			seen[k] = true
		}
		sent = append(sent, keys)
	}
	chosen := d.senses[0]
	if len(sent) >= minContextOverlap {
		best := 0
		for j, h := range d.senses {
			set, err := c.senseSet(ctx, h)
			if err != nil {
				return "", err
			}
			switch score := overlap(sent, set); {
			case j == 0:
				best = score
			case score >= minContextOverlap && score > best:
				best, chosen = score, h
			}
		}
	}
	return chosen.hint, nil
}
