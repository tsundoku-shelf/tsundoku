package dictionary

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	_ "modernc.org/sqlite" // pure-Go SQLite driver
)

const (
	maxSenses     = 8
	maxExampleLen = 220
	maxGlossLen   = 400
)

// Stats is what an import produced.
type Stats struct {
	Entries int64
	Forms   int64
	Skipped int64 // records of the language that could not be used
	Trans   int64 // translation rows (words of the other languages, see translate.go)
}

// Progress is reported every few thousand records.
type Progress struct{ Entries, Forms int64 }

// rec is the part of a Wiktextract record we read. Unknown fields are ignored.
type rec struct {
	Word     string `json:"word"`
	Pos      string `json:"pos"`
	LangCode string `json:"lang_code"`
	Senses   []struct {
		Glosses  []string `json:"glosses"`
		Tags     []string `json:"tags"`
		Examples []struct {
			Text string `json:"text"`
		} `json:"examples"`
		FormOf []struct {
			Word string `json:"word"`
		} `json:"form_of"`
		Synonyms []struct {
			Word string `json:"word"`
		} `json:"synonyms"`
		Translations []recTranslation `json:"translations"`
	} `json:"senses"`
	Forms []struct {
		Form string   `json:"form"`
		Tags []string `json:"tags"`
	} `json:"forms"`
	Synonyms []struct {
		Word string `json:"word"`
	} `json:"synonyms"`
	Translations []recTranslation `json:"translations"`

	// Word formation (see wordformation.go).
	EtymologyTemplates []recTemplate `json:"etymology_templates"`
	EtymologyText      string        `json:"etymology_text"`
	EtymologyTexts     []string      `json:"etymology_texts"`
}

// recTranslation is an item of translations[] of an entry or sense.
type recTranslation struct {
	LangCode string `json:"lang_code"`
	Code     string `json:"code"`
	Word     string `json:"word"`
}

func (t recTranslation) lang() string {
	if t.LangCode != "" {
		return t.LangCode
	}
	return t.Code
}

// SenseJSON is one sense as stored in entries.senses_json.
type SenseJSON struct {
	Gloss   string   `json:"g"`
	Example string   `json:"x,omitempty"`
	Tags    []string `json:"t,omitempty"`
}

const schema = `
CREATE TABLE entries (id INTEGER PRIMARY KEY, word TEXT NOT NULL, word_norm TEXT NOT NULL, pos TEXT NOT NULL, senses_json TEXT NOT NULL);
CREATE TABLE forms_raw (form_norm TEXT NOT NULL, lemma_norm TEXT NOT NULL, tags TEXT NOT NULL);
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE hint_src (entry_id INTEGER PRIMARY KEY, gloss TEXT NOT NULL, syns TEXT NOT NULL);
CREATE TABLE parts (word_norm TEXT NOT NULL, part_norm TEXT NOT NULL, kind TEXT NOT NULL, grp INTEGER NOT NULL);
CREATE TABLE trans (src_lang TEXT NOT NULL, tgt_lang TEXT NOT NULL, word_norm TEXT NOT NULL, pos TEXT NOT NULL, glosses_json TEXT NOT NULL);
`

const finish = `
CREATE TABLE forms (form_norm TEXT NOT NULL, lemma_norm TEXT NOT NULL, tags TEXT NOT NULL, PRIMARY KEY (form_norm, lemma_norm)) WITHOUT ROWID;
INSERT INTO forms SELECT form_norm, lemma_norm, MIN(tags) FROM forms_raw GROUP BY form_norm, lemma_norm;
DROP TABLE forms_raw;
CREATE INDEX entries_word_norm ON entries (word_norm);
CREATE INDEX forms_lemma ON forms (lemma_norm);
CREATE INDEX parts_word ON parts (word_norm);
CREATE INDEX trans_word ON trans (src_lang, tgt_lang, word_norm);
`

// Import streams a Wiktextract JSONL dump (gzip is detected by its header) record by record and
// writes the records of the language into a new SQLite file at dest. The file is built under a
// temporary name and renamed when complete, so dest is never half written.
func Import(ctx context.Context, src io.Reader, lang, dest, source string, progress func(Progress)) (Stats, error) {
	return importDump(ctx, src, lang, dest, source, progress, nil)
}

// importDump is Import with a step that runs on the finished database before it is renamed: the
// service uses it to add the frequency list and the hints.
func importDump(ctx context.Context, src io.Reader, lang, dest, source string, progress func(Progress), post func(*sql.DB) error) (Stats, error) {
	var st Stats
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return st, err
	}
	tmp := dest + ".tmp"
	for _, ext := range []string{"", "-journal", "-wal", "-shm"} {
		os.Remove(tmp + ext)
	}
	ok := false
	defer func() {
		if !ok {
			for _, ext := range []string{"", "-journal", "-wal", "-shm"} {
				os.Remove(tmp + ext)
			}
		}
	}()

	conn, err := sql.Open("sqlite", "file:"+tmp+"?_pragma=journal_mode(OFF)&_pragma=synchronous(OFF)&_pragma=temp_store(MEMORY)")
	if err != nil {
		return st, err
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	if _, err := conn.ExecContext(ctx, schema); err != nil {
		return st, err
	}

	br := bufio.NewReaderSize(src, 1<<20)
	var r io.Reader = br
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return st, fmt.Errorf("read gzip: %w", err)
		}
		defer gz.Close()
		r = gz
	}
	lines := bufio.NewReaderSize(r, 1<<20)

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return st, err
	}
	defer func() { tx.Rollback() }()
	insEntry, err := tx.PrepareContext(ctx, `INSERT INTO entries (word, word_norm, pos, senses_json) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return st, err
	}
	insForm, err := tx.PrepareContext(ctx, `INSERT INTO forms_raw (form_norm, lemma_norm, tags) VALUES (?, ?, ?)`)
	if err != nil {
		return st, err
	}
	insHint, err := tx.PrepareContext(ctx, `INSERT INTO hint_src (entry_id, gloss, syns) VALUES (?, ?, ?)`)
	if err != nil {
		return st, err
	}

	insParts, err := tx.PrepareContext(ctx, `INSERT INTO parts (word_norm, part_norm, kind, grp) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return st, err
	}
	insTrans, err := tx.PrepareContext(ctx, `INSERT INTO trans (src_lang, tgt_lang, word_norm, pos, glosses_json) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return st, err
	}
	// The records of the other supported languages describe their words in this language: they
	// become translations into it (translate.go).
	others := map[string]bool{}
	for _, l := range Languages {
		if l.Code != lang {
			others[l.Code] = true
		}
	}

	// Cheap pre-filter: a line that does not mention a language code cannot be a record of it
	// (the English dump holds all languages, most records are skipped here without parsing).
	var needles [][]byte
	for _, code := range append([]string{lang}, otherCodes(others)...) {
		needles = append(needles, []byte(`"lang_code": "`+code+`"`), []byte(`"lang_code":"`+code+`"`))
	}
	n := 0
	for {
		line, rerr := lines.ReadBytes('\n')
		if len(line) > 0 {
			n++
			if n%2000 == 0 {
				if err := ctx.Err(); err != nil {
					return st, err
				}
				if progress != nil {
					progress(Progress{st.Entries, st.Forms})
				}
			}
			if containsAny(line, needles) {
				var rc rec
				if err := json.Unmarshal(line, &rc); err != nil {
					st.Skipped++
				} else if rc.LangCode == lang {
					e, f, used := convert(&rc, lang, insEntry, insForm, insHint, insParts)
					st.Entries += e
					st.Forms += f
					if !used {
						st.Skipped++
					}
					st.Trans += convertTranslations(&rc, lang, others, insTrans)
				} else if others[rc.LangCode] {
					st.Trans += convertForeign(&rc, rc.LangCode, lang, insTrans)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return st, fmt.Errorf("read dump: %w", rerr)
		}
	}
	if err := ctx.Err(); err != nil {
		return st, err
	}
	if st.Entries == 0 {
		return st, errors.New("the dump has no usable entries for this language")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES ('lang', ?), ('source', ?), ('trans', '1')`, lang, source); err != nil {
		return st, err
	}
	if err := tx.Commit(); err != nil {
		return st, err
	}
	if _, err := conn.ExecContext(ctx, finish); err != nil {
		return st, err
	}
	var forms int64
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM forms`).Scan(&forms); err == nil {
		st.Forms = forms
	}
	if post != nil {
		if err := post(conn); err != nil {
			return st, err
		}
	}
	if _, err := conn.ExecContext(ctx, `DROP TABLE IF EXISTS hint_src`); err != nil {
		return st, err
	}
	if _, err := conn.ExecContext(ctx, `ANALYZE`); err != nil {
		return st, err
	}
	if err := conn.Close(); err != nil {
		return st, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return st, err
	}
	ok = true
	return st, nil
}

type execer interface {
	Exec(args ...any) (sql.Result, error)
}

var skipFormTags = map[string]bool{"table-tags": true, "inflection-template": true, "class": true, "romanization": true, "no-table-tags": true}

var germanArticles = map[string]bool{"der": true, "die": true, "das": true, "des": true, "dem": true, "den": true}

// convert writes one record; it reports how many entry and form rows it added.
func convert(rc *rec, lang string, insEntry, insForm, insHint, insParts execer) (entries, forms int64, used bool) {
	word := strings.TrimSpace(rc.Word)
	if word == "" || rc.Pos == "" || len(rc.Senses) == 0 || !utf8.ValidString(word) {
		return 0, 0, false
	}
	lemmaNorm := Normalize(word)
	if lemmaNorm == "" {
		return 0, 0, false
	}
	markGrammarForms(rc)
	addForm := func(form, lemma string, tags []string) {
		fn := Normalize(form)
		if fn == "" || lemma == "" || fn == lemma || strings.ContainsAny(fn, " \t") {
			return
		}
		if _, err := insForm.Exec(fn, lemma, strings.Join(tags, ",")); err == nil {
			forms++
		}
	}

	// An entry that only says "inflected form of X" becomes forms rows, not an entry.
	formOnly, usable := true, false
	for _, s := range rc.Senses {
		if len(s.Glosses) == 0 && len(s.FormOf) == 0 {
			continue
		}
		usable = true
		if len(s.FormOf) == 0 {
			formOnly = false
		}
	}
	if !usable {
		return 0, 0, false
	}
	if formOnly {
		for _, s := range rc.Senses {
			for _, fo := range s.FormOf {
				if l := Normalize(fo.Word); l != "" {
					addForm(word, l, s.Tags)
					used = true
				}
			}
		}
		return 0, forms, used
	}

	if strings.ContainsAny(lemmaNorm, " \t") {
		return 0, 0, false // phrases cannot be looked up by tapping a single word
	}
	var senses []SenseJSON
	for _, s := range rc.Senses {
		if len(s.Glosses) == 0 {
			continue
		}
		g := strings.TrimSpace(s.Glosses[len(s.Glosses)-1])
		if g == "" {
			continue
		}
		sj := SenseJSON{Gloss: truncate(g, maxGlossLen), Tags: cleanTags(s.Tags)}
		if len(senses) < 3 && len(s.Examples) > 0 {
			sj.Example = truncate(strings.TrimSpace(s.Examples[0].Text), maxExampleLen)
		}
		senses = append(senses, sj)
	}
	// Drop obsolete and archaic senses when there are others.
	var current []SenseJSON
	for _, s := range senses {
		if !hasTag(s.Tags, "obsolete") && !hasTag(s.Tags, "archaic") {
			current = append(current, s)
		}
	}
	if len(current) > 0 {
		senses = current
	}
	if len(senses) == 0 {
		return 0, 0, false
	}
	if len(senses) > maxSenses {
		senses = senses[:maxSenses]
	}
	b, err := json.Marshal(senses)
	if err != nil {
		return 0, 0, false
	}
	res, err := insEntry.Exec(word, lemmaNorm, rc.Pos, string(b))
	if err != nil {
		return 0, 0, false
	}
	entries = 1
	if id, err := res.LastInsertId(); err == nil {
		for _, f := range formationsOf(rc, lang) {
			for _, p := range f.parts {
				if pn := Normalize(p); pn != "" && pn != lemmaNorm {
					insParts.Exec(lemmaNorm, pn, kindPart, id)
				}
			}
			for _, a := range f.affixes {
				if an := Normalize(a); an != "" {
					insParts.Exec(lemmaNorm, an, kindAffix, id)
				}
			}
		}
		gloss, syns := hintSource(rc)
		if gloss != "" || syns != "" {
			insHint.Exec(id, gloss, syns)
		}
	}
	for _, f := range rc.Forms {
		skip := false
		for _, t := range f.Tags {
			if skipFormTags[t] {
				skip = true
			}
		}
		form := strings.TrimSpace(f.Form)
		if skip || form == "" || form == "-" || form == "—" {
			continue
		}
		// German noun forms come with their article: "die Häuser".
		if fields := strings.Fields(form); len(fields) == 2 && germanArticles[strings.ToLower(fields[0])] {
			form = fields[1]
		}
		addForm(form, lemmaNorm, f.Tags)
	}
	return entries, forms, true
}

func hasTag(tags []string, t string) bool {
	for _, x := range tags {
		if x == t {
			return true
		}
	}
	return false
}

func cleanTags(tags []string) []string {
	var out []string
	for _, t := range tags {
		if t != "" && len(out) < 4 {
			out = append(out, t)
		}
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}

// hintSource collects what the hints are made from: the first plain gloss and the synonyms.
func hintSource(rc *rec) (gloss, syns string) {
	var list []string
	add := func(w string) {
		w = strings.TrimSpace(w)
		if w != "" && len(w) <= maxHintLen && len(list) < 12 {
			list = append(list, w)
		}
	}
	for _, s := range rc.Senses {
		for _, x := range s.Synonyms {
			add(x.Word)
		}
		if gloss != "" || len(s.FormOf) > 0 || len(s.Glosses) == 0 {
			continue
		}
		bad := false
		for _, t := range s.Tags {
			if badSenseTags[t] {
				bad = true
			}
		}
		// "Hilfsverb haben:" and the like are grammar notes, not meanings.
		if g := strings.TrimSpace(s.Glosses[len(s.Glosses)-1]); strings.HasSuffix(g, ":") || isGrammarHint(g) {
			bad = true
		}
		if !bad {
			gloss = truncate(strings.TrimSpace(s.Glosses[len(s.Glosses)-1]), 120)
		}
	}
	for _, x := range rc.Synonyms {
		add(x.Word)
	}
	return gloss, strings.Join(list, "\n")
}

func containsAny(line []byte, needles [][]byte) bool {
	for _, n := range needles {
		if bytes.Contains(line, n) {
			return true
		}
	}
	return false
}

func otherCodes(m map[string]bool) []string {
	var out []string
	for _, l := range Languages {
		if m[l.Code] {
			out = append(out, l.Code)
		}
	}
	return out
}

// grammarFormRe matches glosses of inflected forms that the dump does not mark as form_of ("Partizip
// Präsens des Verbs balancieren", "Genitiv Singular von Haus").
var grammarFormRe = regexp.MustCompile(`(?i)^(?:partizip|präteritum|präsens|konjunktiv|imperativ|infinitiv|komparativ|superlativ|genitiv|dativ|akkusativ|nominativ|plural|singular|\d\.?\s*person|flektierte form|gebeugte form)\b.*\b(?:von|vom|des|der|zu|zum)\s+(?:(?:Verbs?|Verben|Adjektivs?|Substantivs?|Wortes?|Nomens)\s+)?(\p{L}+)[\s.]*$`)

// markGrammarForms gives the senses that only describe an inflected form a form_of, so that the entry
// becomes a form of its lemma and is never explained by grammar words.
func markGrammarForms(rc *rec) {
	for i := range rc.Senses {
		s := &rc.Senses[i]
		if len(s.FormOf) > 0 || len(s.Glosses) == 0 {
			continue
		}
		g := strings.TrimSpace(s.Glosses[len(s.Glosses)-1])
		if m := grammarFormRe.FindStringSubmatch(g); m != nil {
			s.FormOf = append(s.FormOf, struct {
				Word string `json:"word"`
			}{m[1]})
		}
	}
}
