package dictionary

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"sync"
	"unicode/utf8"
)

// Translations: "the translation of a word of language L into language T".
//
// No extra data provider is needed. The Wiktionary of T describes words of every language in T, so
// the dump that is installed as dictionary T also holds the entries of the other supported
// languages with glosses in T: the German dump has English words with German glosses (en to de),
// the English dump has German words with English glosses (de to en). The importer keeps them in
// trans(src_lang, tgt_lang, word_norm, pos, glosses_json). The translations[] lists of the entries
// of the dictionary's own language ("go" in the English dump lists "gehen" for de) are a second
// source, stored the same way in that dictionary. trans_hints holds one short hint per word.

const (
	maxTransGlosses = 5  // glosses kept per entry
	maxTransGloss   = 80 // bytes of one gloss
	maxTransWords   = 6  // words taken from translations[]
	maxTransRows    = 8  // rows read per word
	maxTransGroups  = 4  // groups (parts of speech) in a result
)

// TransGroup is the translation of a word for one part of speech.
type TransGroup struct {
	Pos     string   `json:"pos"`
	Glosses []string `json:"glosses"`
}

func transWord(word, pos, src string) string {
	w := strings.TrimSpace(word)
	// Wiktionary lists English verbs as "to go".
	if src == "en" && pos == "verb" {
		if r, ok := strings.CutPrefix(w, "to "); ok {
			w = r
		}
	}
	n := Normalize(w)
	if n == "" || strings.ContainsAny(n, " \t") || !utf8.ValidString(n) {
		return ""
	}
	return n
}

func insertTrans(ins execer, src, tgt, norm, pos string, glosses []string) int64 {
	if len(glosses) == 0 {
		return 0
	}
	b, err := json.Marshal(glosses)
	if err != nil {
		return 0
	}
	if _, err := ins.Exec(src, tgt, norm, pos, string(b)); err != nil {
		return 0
	}
	return 1
}

// convertForeign stores a record of another language (src) whose glosses are in the language tgt of
// the dictionary being built.
func convertForeign(rc *rec, src, tgt string, ins execer) int64 {
	if rc.Pos == "" || isNamePos(rc.Pos) {
		return 0
	}
	norm := transWord(rc.Word, rc.Pos, src)
	if norm == "" {
		return 0
	}
	var glosses []string
	seen := map[string]bool{}
	for _, s := range rc.Senses {
		if len(s.FormOf) > 0 || len(s.Glosses) == 0 || hasAnyTag(s.Tags, badSenseTags) {
			continue
		}
		g := strings.TrimSpace(s.Glosses[len(s.Glosses)-1])
		low := strings.ToLower(g)
		bad := g == ""
		for _, p := range badGlossPrefixes {
			if strings.HasPrefix(low, p) {
				bad = true
			}
		}
		if bad || seen[low] {
			continue
		}
		seen[low] = true
		glosses = append(glosses, truncate(g, maxTransGloss))
		if len(glosses) == maxTransGlosses {
			break
		}
	}
	return insertTrans(ins, src, tgt, norm, rc.Pos, glosses)
}

// convertTranslations stores the translations[] of an entry of the dictionary's own language into the
// other languages of the table.
func convertTranslations(rc *rec, own string, targets map[string]bool, ins execer) int64 {
	if rc.Pos == "" || isNamePos(rc.Pos) {
		return 0
	}
	norm := transWord(rc.Word, rc.Pos, own)
	if norm == "" {
		return 0
	}
	words := map[string][]string{}
	add := func(list []recTranslation) {
		for _, t := range list {
			code := t.lang()
			w := strings.TrimSpace(t.Word)
			if !targets[code] || w == "" || len(w) > 40 || !utf8.ValidString(w) {
				continue
			}
			dup := false
			for _, x := range words[code] {
				dup = dup || x == w
			}
			if !dup && len(words[code]) < maxTransWords {
				words[code] = append(words[code], w)
			}
		}
	}
	add(rc.Translations)
	for _, s := range rc.Senses {
		add(s.Translations)
	}
	var n int64
	for _, code := range otherCodes(targets) {
		if len(words[code]) > 0 {
			n += insertTrans(ins, own, code, norm, rc.Pos, []string{strings.Join(words[code], ", ")})
		}
	}
	return n
}

func hasAnyTag(tags []string, set map[string]bool) bool {
	for _, t := range tags {
		if set[t] {
			return true
		}
	}
	return false
}

// transHint makes the short hint of a translation from a gloss: "gehen, fahren (sich bewegen)"
// becomes "gehen, fahren". It takes the first one or two comma separated items that fit.
func transHint(gloss, wordNorm string) string {
	g := strings.TrimSpace(gloss)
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
	if i := strings.IndexAny(g, ";([:"); i >= 0 {
		g = g[:i]
	}
	var items []string
	for _, it := range strings.Split(g, ",") {
		it = strings.Trim(strings.TrimSpace(it), ".!?\"'„“«» ")
		if it == "" {
			continue
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return ""
	}
	h := items[0]
	if len(h) > maxHintLen || utf8.RuneCountInString(h) < 2 || len(strings.Fields(h)) > maxHintWords {
		return ""
	}
	if len(items) > 1 {
		if two := h + ", " + items[1]; len(two) <= maxHintLen && len(strings.Fields(two)) <= maxHintWords {
			h = two
		}
	}
	low := strings.ToLower(h)
	for _, p := range badGlossPrefixes {
		if strings.HasPrefix(low, p) {
			return ""
		}
	}
	if Normalize(h) == wordNorm {
		return ""
	}
	return h
}

// buildTransHints fills trans_hints from trans: the first usable gloss of the first rows of a word.
func buildTransHints(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE trans_hints (src_lang TEXT NOT NULL, tgt_lang TEXT NOT NULL, word_norm TEXT NOT NULL, hint TEXT NOT NULL, PRIMARY KEY (src_lang, tgt_lang, word_norm)) WITHOUT ROWID`); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT src_lang, tgt_lang, word_norm, glosses_json FROM trans ORDER BY rowid`)
	if err != nil {
		return err
	}
	type key struct{ src, tgt, w string }
	done := map[key]bool{}
	type item struct {
		k key
		h string
	}
	var out []item
	for rows.Next() {
		var src, tgt, w, js string
		if err := rows.Scan(&src, &tgt, &w, &js); err != nil {
			rows.Close()
			return err
		}
		k := key{src, tgt, w}
		if done[k] {
			continue
		}
		var glosses []string
		if json.Unmarshal([]byte(js), &glosses) != nil {
			continue
		}
		for _, g := range glosses {
			if h := transHint(g, w); h != "" {
				done[k] = true
				out = append(out, item{k, h})
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ins, err := tx.PrepareContext(ctx, `INSERT INTO trans_hints (src_lang, tgt_lang, word_norm, hint) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	for i, it := range out {
		if i%20000 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if _, err := ins.ExecContext(ctx, it.k.src, it.k.tgt, it.k.w, it.h); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---- reading ----

type transStmts struct {
	rows *sql.Stmt
	mu   sync.Mutex
	hint map[string]*inStmt // by "src>tgt"
}

func (s *Store) prepareTrans() {
	var n int
	if s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('trans', 'trans_hints')`).Scan(&n) != nil || n != 2 {
		return
	}
	st, err := s.db.Prepare(`SELECT pos, glosses_json FROM trans WHERE src_lang = ? AND tgt_lang = ? AND word_norm = ? ORDER BY rowid LIMIT ` + "8")
	if err != nil {
		return
	}
	s.trans = &transStmts{rows: st, hint: map[string]*inStmt{}}
}

// HasTranslations reports whether the dictionary was installed with translations.
func (s *Store) HasTranslations() bool { return s.trans != nil }

// Translations returns what the dictionary knows about the translation of the word (normalised) of
// language src into language tgt.
func (s *Store) Translations(ctx context.Context, src, tgt, norm string) ([]TransGroup, error) {
	if s.trans == nil {
		return nil, nil
	}
	rows, err := s.trans.rows.QueryContext(ctx, src, tgt, norm)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TransGroup
	seen := map[string]bool{}
	for rows.Next() {
		var pos, js string
		if err := rows.Scan(&pos, &js); err != nil {
			return nil, err
		}
		var glosses []string
		if json.Unmarshal([]byte(js), &glosses) != nil {
			continue
		}
		var keep []string
		for _, g := range glosses {
			if k := strings.ToLower(g); !seen[k] {
				seen[k] = true
				keep = append(keep, g)
			}
		}
		if len(keep) > 0 && len(out) < maxTransGroups {
			out = append(out, TransGroup{Pos: pos, Glosses: keep})
		}
	}
	return out, rows.Err()
}

// transHints returns the statement that reads the hints of translations from src into tgt (nil if
// the dictionary has none).
func (s *Store) transHints(src, tgt string) *inStmt {
	t := s.trans
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	k := src + ">" + tgt
	if st, ok := t.hint[k]; ok {
		return st
	}
	// src and tgt are language codes of Languages, never user input.
	st, _ := prepareIn(s.db, `SELECT word_norm, hint FROM trans_hints WHERE src_lang = '`+src+`' AND tgt_lang = '`+tgt+`' AND word_norm IN (?)`)
	t.hint[k] = st
	return st
}
