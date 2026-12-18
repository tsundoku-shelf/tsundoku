package dictionary

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	maxEntries = 4 // part-of-speech groups shown per lookup
)

// Sense is one meaning of an entry.
type Sense struct {
	Gloss   string   `json:"gloss"`
	Example string   `json:"example,omitempty"`
	Tags    []string `json:"tags,omitempty"`
}

// Entry is one headword with one part of speech.
type Entry struct {
	Word   string  `json:"word"`
	Pos    string  `json:"pos"`
	Senses []Sense `json:"senses"`
	URL    string  `json:"url"`
	// Other is set when the sentence made another reading of the word the likely one: this entry is a
	// less likely reading (the card shows it below, with its headword).
	Other bool `json:"other,omitempty"`
}

// FormOf says that the word looked up is an inflected form of another word.
type FormOf struct {
	Form  string   `json:"form"`
	Lemma string   `json:"lemma"`
	Tags  []string `json:"tags,omitempty"`
}

// Compound says that a German word was not found as such, but its last part was.
type Compound struct {
	Parts []string `json:"parts"` // for "Donaudampfschiff": donau, dampf, schiff
	Head  string   `json:"head"`  // the part that is shown: Dampfschiff
}

// Result is the answer to a lookup. Found is false (and Entries empty) for an unknown word.
type Result struct {
	Lang        string       `json:"lang"`
	Query       string       `json:"query"`
	Found       bool         `json:"found"`
	Word        string       `json:"word,omitempty"` // headword to show
	Entries     []Entry      `json:"entries"`
	FormOf      *FormOf      `json:"form_of,omitempty"`
	Compound    *Compound    `json:"compound,omitempty"`
	Attribution *Attribution `json:"attribution,omitempty"`

	// Set when a target language was asked for (Service.LookupTarget): the translation of the word
	// into it, with the attribution of the Wiktionary it comes from.
	Target                 string       `json:"target,omitempty"`
	Translations           []TransGroup `json:"translations,omitempty"`
	TranslationAttribution *Attribution `json:"translation_attribution,omitempty"`
}

// Store is a read-only dictionary file.
type Store struct {
	lang     string
	db       *sql.DB
	byWord   *sql.Stmt
	hasWord  *sql.Stmt
	formsOf  *sql.Stmt
	hints    *hintStmts  // nil if installed before word hints existed
	trans    *transStmts // nil if installed before translations existed
	hasParts bool        // parts table (word formation) exists
	eff      effStmts    // single-word queries and cache of the effective difficulty (effective.go)
	hintSem  chan struct{}
}

// OpenStore opens the dictionary file of a language read-only.
func OpenStore(lang, path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)&_pragma=cache_size(-16000)&_pragma=mmap_size(536870912)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	s := &Store{lang: lang, db: db, hintSem: make(chan struct{}, maxConcurrentHints)}
	prep := func(q string) *sql.Stmt {
		if err != nil {
			return nil
		}
		var st *sql.Stmt
		st, err = db.Prepare(q)
		return st
	}
	s.byWord = prep(`SELECT word, pos, senses_json FROM entries WHERE word_norm = ? ORDER BY id LIMIT 12`)
	s.hasWord = prep(`SELECT 1 FROM entries WHERE word_norm = ? LIMIT 1`)
	s.formsOf = prep(`SELECT lemma_norm, tags FROM forms WHERE form_norm = ? LIMIT 8`)
	if err != nil {
		db.Close()
		return nil, err
	}
	s.prepareHints()
	s.prepareTrans()
	var one int
	s.hasParts = db.QueryRow(`SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'parts'`).Scan(&one) == nil
	s.prepareEffective()
	return s, nil
}

// Close releases the file.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) entries(ctx context.Context, norm string) ([]Entry, error) {
	rows, err := s.byWord.QueryContext(ctx, norm)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		var js string
		if err := rows.Scan(&e.Word, &e.Pos, &js); err != nil {
			return nil, err
		}
		var raw []SenseJSON
		if json.Unmarshal([]byte(js), &raw) != nil {
			continue
		}
		for _, r := range raw {
			e.Senses = append(e.Senses, Sense{Gloss: r.Gloss, Example: r.Example, Tags: r.Tags})
		}
		e.URL = PageURL(s.lang, e.Word)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) has(ctx context.Context, norm string) bool {
	var one int
	if s.hasWord.QueryRowContext(ctx, norm).Scan(&one) == nil {
		return true
	}
	lemmas, _ := s.lemmas(ctx, norm)
	return len(lemmas) > 0
}

type lemmaTags struct {
	lemma string
	tags  []string
}

func (s *Store) lemmas(ctx context.Context, norm string) ([]lemmaTags, error) {
	rows, err := s.formsOf.QueryContext(ctx, norm)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []lemmaTags
	for rows.Next() {
		var l, t string
		if err := rows.Scan(&l, &t); err != nil {
			return nil, err
		}
		lt := lemmaTags{lemma: l}
		if t != "" {
			lt.tags = strings.Split(t, ",")
		}
		out = append(out, lt)
	}
	return out, rows.Err()
}

// viaForms finds the entries of the lemmas a form belongs to.
func (s *Store) viaForms(ctx context.Context, form, display string) (*Result, error) {
	lemmas, err := s.lemmas(ctx, form)
	if err != nil || len(lemmas) == 0 {
		return nil, err
	}
	var res Result
	for _, l := range lemmas {
		if len(res.Entries) >= maxEntries {
			break
		}
		es, err := s.entries(ctx, l.lemma)
		if err != nil {
			return nil, err
		}
		if len(es) == 0 {
			continue
		}
		if res.FormOf == nil {
			res.FormOf = &FormOf{Form: display, Lemma: es[0].Word, Tags: l.tags}
		}
		if es[0].Word != res.FormOf.Lemma && strings.ToLower(es[0].Word) != strings.ToLower(res.FormOf.Lemma) {
			continue // keep the entries of the first lemma only; the others only add noise
		}
		res.Entries = append(res.Entries, es...)
	}
	if len(res.Entries) == 0 {
		return nil, nil
	}
	return &res, nil
}

// Lookup finds a word. sentence is the sentence it stands in, if known (see LookupAt).
func (s *Store) Lookup(ctx context.Context, raw, sentence string) (*Result, error) {
	return s.LookupAt(ctx, raw, sentence, -1)
}

// LookupAt finds a word in its sentence. offset is the position of the word in the sentence in
// characters (Unicode code points), or -1 if unknown (the first occurrence counts then). The sentence is
// tagged with the part-of-speech tagger, and the readings of the word (its own entries and the entries
// of the lemmas it is a form of) that fit the tag come first. Then the senses are ranked by their
// overlap with the sentence (see rankSenses).
func (s *Store) LookupAt(ctx context.Context, raw, sentence string, offset int) (*Result, error) {
	display := queryDisplay(raw)
	norm := Normalize(raw)
	res := &Result{Lang: s.lang, Query: display, Entries: []Entry{}}
	if norm == "" {
		return res, nil
	}
	found, err := s.find(ctx, norm, display)
	if err != nil {
		return nil, err
	}
	if found == nil {
		switch s.lang {
		case "en":
			found, err = s.englishFallback(ctx, norm, display)
		case "de":
			found, err = s.germanCompound(ctx, norm, display)
		}
		if err != nil {
			return nil, err
		}
	}
	if found == nil {
		return res, nil
	}
	if ts := s.tagSentence(sentence); ts != nil {
		s.applySentence(ctx, found, norm, display, ts, offset)
	} else {
		sortEntries(found.Entries, display)
	}
	if len(found.Entries) > maxEntries {
		found.Entries = found.Entries[:maxEntries]
	}
	found.Lang, found.Query, found.Found = s.lang, display, true
	found.Word = found.Entries[0].Word
	a := attribution(s.lang, found.Word)
	found.Attribution = &a
	return found, nil
}

// find tries the headword, then the inflected forms.
func (s *Store) find(ctx context.Context, norm, display string) (*Result, error) {
	es, err := s.entries(ctx, norm)
	if err != nil {
		return nil, err
	}
	if len(es) > 0 {
		return &Result{Entries: es}, nil
	}
	return s.viaForms(ctx, norm, display)
}

// sortEntries puts the entries written exactly like the query first (German nouns are capitalised).
func sortEntries(es []Entry, display string) {
	sort.SliceStable(es, func(i, j int) bool { return es[i].Word == display && es[j].Word != display })
}

func isWordRune(r rune) bool {
	return r == '\'' || r == '-' || Normalize(string(r)) != ""
}

// englishFallback strips common suffixes: "walked" -> "walk", "cities" -> "city", "stopping" -> "stop".
func (s *Store) englishFallback(ctx context.Context, norm, display string) (*Result, error) {
	for _, c := range englishStems(norm) {
		res, err := s.find(ctx, c, display)
		if err != nil {
			return nil, err
		}
		if res != nil {
			if res.FormOf == nil {
				res.FormOf = &FormOf{Form: display, Lemma: res.Entries[0].Word}
			}
			return res, nil
		}
	}
	return nil, nil
}

func englishStems(w string) []string {
	var out []string
	add := func(s string) {
		if utf8.RuneCountInString(s) >= 2 {
			out = append(out, s)
		}
	}
	cut := func(suffix string) (string, bool) { return strings.CutSuffix(w, suffix) }
	if b, ok := cut("'s"); ok {
		add(b)
	}
	if b, ok := cut("s'"); ok {
		add(b + "s")
		add(b)
	}
	if b, ok := cut("ies"); ok {
		add(b + "y")
	}
	if b, ok := cut("ied"); ok {
		add(b + "y")
	}
	for _, suf := range []string{"ing", "ed"} {
		if b, ok := cut(suf); ok {
			add(b)
			add(b + "e")
			if n := len(b); n >= 3 && b[n-1] == b[n-2] {
				add(b[:n-1])
			}
		}
	}
	if b, ok := cut("es"); ok {
		add(b)
	}
	if b, ok := cut("s"); ok {
		add(b)
	}
	for _, suf := range []string{"er", "est"} {
		if b, ok := cut(suf); ok {
			add(b)
			add(b + "e")
			if n := len(b); n >= 3 && b[n-1] == b[n-2] {
				add(b[:n-1])
			}
		}
	}
	if b, ok := cut("ily"); ok {
		add(b + "y")
	}
	if b, ok := cut("ly"); ok {
		add(b)
	}
	return out
}

var fugen = []string{"", "s", "es", "n", "en", "e", "er", "ens"}

// germanCompound looks for the longest known tail of a compound ("Donaudampfschiff" -> "Dampfschiff").
func (s *Store) germanCompound(ctx context.Context, norm, display string) (*Result, error) {
	runes := []rune(norm)
	if len(runes) < 7 {
		return nil, nil
	}
	for i := 2; i <= len(runes)-4; i++ {
		tail := string(runes[i:])
		res, err := s.find(ctx, tail, tail)
		if err != nil {
			return nil, err
		}
		if res == nil {
			continue
		}
		head := string(runes[:i])
		parts := s.splitHead(ctx, head, 0)
		res.FormOf = nil
		// The shown entry is the tail's lemma.
		lemma := res.Entries[0].Word
		parts = append(parts, s.splitHead(ctx, strings.ToLower(lemma), 1)...)
		res.Compound = &Compound{Parts: parts, Head: lemma}
		return res, nil
	}
	return nil, nil
}

// splitHead splits the front of a compound into known words, with their Fugen letters removed.
func (s *Store) splitHead(ctx context.Context, head string, depth int) []string {
	r := []rune(head)
	if depth < 3 {
		for i := 2; i <= len(r)-4; i++ {
			if tail := string(r[i:]); s.knownWithFuge(ctx, tail) != "" {
				return append(s.splitHead(ctx, string(r[:i]), depth+1), s.knownWithFuge(ctx, tail))
			}
		}
	}
	if w := s.knownWithFuge(ctx, head); w != "" {
		return []string{w}
	}
	return []string{head}
}

// knownWithFuge returns w, or w without a Fugen ending, if that is a dictionary word ("" otherwise).
func (s *Store) knownWithFuge(ctx context.Context, w string) string {
	for _, f := range fugen {
		b, ok := strings.CutSuffix(w, f)
		if f != "" && !ok {
			continue
		}
		if utf8.RuneCountInString(b) >= 3 && s.has(ctx, b) {
			return b
		}
	}
	return ""
}

// queryDisplay is the word as shown: without the punctuation around it.
func queryDisplay(raw string) string {
	return strings.TrimFunc(strings.TrimSpace(raw), func(r rune) bool { return !isWordRune(r) })
}

// applySentence orders the readings by the part of speech the word has in its sentence and the senses
// by overlap with it. Readings that do not fit stay, after the ones that do.
func (s *Store) applySentence(ctx context.Context, res *Result, norm, display string, ts *taggedSentence, offset int) {
	split := len(res.Entries)
	tag := ""
	if i := ts.indexOf(norm, offset); i >= 0 && ts.tags != nil {
		tag = ts.tags[i]
	}
	merged := false
	if tag != "" && len(uposToPos[tag]) > 0 && res.Compound == nil {
		merged, split = s.mergeReadings(ctx, res, norm, display, tag)
	}
	if !merged {
		sortEntries(res.Entries, display)
		split = len(res.Entries)
	}
	s.rankSenses(ctx, res.Entries, split, ts, norm)
}

// mergeReadings collects the entries of the word and of the lemmas it is a form of and puts the ones
// whose part of speech fits tag first. It changes res only if some entry fits; split is the number of
// entries that fit.
func (s *Store) mergeReadings(ctx context.Context, res *Result, norm, display, tag string) (merged bool, split int) {
	head, err := s.entries(ctx, norm)
	if err != nil {
		return false, 0
	}
	lemmas, err := s.lemmas(ctx, norm)
	if err != nil || len(head)+len(lemmas) == 0 {
		return false, 0
	}
	type cand struct {
		e     Entry
		lemma *lemmaTags
	}
	var cands []cand
	for _, e := range head {
		cands = append(cands, cand{e: e})
	}
	seen := map[string]bool{norm: true}
	for i := range lemmas {
		l := lemmas[i]
		if seen[l.lemma] || len(seen) > maxEntries {
			continue
		}
		seen[l.lemma] = true
		es, err := s.entries(ctx, l.lemma)
		if err != nil {
			return false, 0
		}
		for _, e := range es {
			cands = append(cands, cand{e: e, lemma: &lemmas[i]})
		}
	}
	var fit, rest []cand
	for _, c := range cands {
		if posFits(tag, []string{c.e.Pos}) {
			fit = append(fit, c)
		} else {
			rest = append(rest, c)
		}
	}
	if len(fit) == 0 {
		return false, 0
	}
	// Written like the query first within a group (German nouns are capitalised).
	sortCands := func(cs []cand) {
		sort.SliceStable(cs, func(i, j int) bool {
			return cs[i].lemma == nil && cs[j].lemma != nil || (cs[i].lemma == nil) == (cs[j].lemma == nil) && cs[i].e.Word == display && cs[j].e.Word != display
		})
	}
	sortCands(fit)
	sortCands(rest)
	res.Entries = res.Entries[:0:0]
	for _, c := range fit {
		res.Entries = append(res.Entries, c.e)
	}
	for _, c := range rest {
		c.e.Other = true
		res.Entries = append(res.Entries, c.e)
	}
	if first := fit[0]; first.lemma != nil {
		res.FormOf = &FormOf{Form: display, Lemma: first.e.Word, Tags: first.lemma.tags}
	} else {
		res.FormOf = nil
	}
	return true, len(fit)
}
