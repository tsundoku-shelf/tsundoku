package dictionary

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// easyStore builds a dictionary of the given headwords (word -> optional tag) with frequencies and
// a hint for every word.
func easyStore(t *testing.T, lang string, words map[string]string, zipf map[string]float64) *Store {
	t.Helper()
	var jl bytes.Buffer
	for w, tag := range words {
		tags := ""
		if tag != "" {
			tags = fmt.Sprintf(`, "tags": [%q]`, tag)
		}
		fmt.Fprintf(&jl, `{"word": %q, "lang_code": %q, "pos": "noun", "senses": [{"glosses": ["some meaning of it"]%s}]}`+"\n", w, lang, tags)
	}
	dest := filepath.Join(t.TempDir(), lang+".db")
	if _, err := Import(context.Background(), &jl, lang, dest, "t", nil); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dest)
	if err != nil {
		t.Fatal(err)
	}
	mustExec := func(q string, args ...any) {
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`CREATE TABLE freq (word_norm TEXT PRIMARY KEY, zipf REAL NOT NULL) WITHOUT ROWID; CREATE TABLE hints (word_norm TEXT PRIMARY KEY, hint TEXT NOT NULL) WITHOUT ROWID`)
	mustExec(`INSERT OR REPLACE INTO meta (key, value) VALUES ('hints', '3')`)
	for w := range words {
		mustExec(`INSERT INTO hints VALUES (?, 'a hint')`, w)
	}
	for w, z := range zipf {
		mustExec(`INSERT INTO freq VALUES (?, ?)`, w, z)
	}
	db.Close()
	s, err := OpenStore(lang, dest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestEffectiveDifficulty(t *testing.T) {
	en := easyStore(t, "en", map[string]string{
		"rain": "", "coat": "", "raincoat": "", "happy": "", "unhappiness": "", "bajillion": "", "bookshelf": "",
		"shelf": "", "book": "", "quirk": "", "quirkness": "", "headstrong": "figurative", "head": "", "strong": "",
	}, map[string]float64{
		"rain": 4.5, "coat": 4.4, "raincoat": 2.9, "happy": 5.0, "unhappiness": 2.2, "bookshelf": 2.7, "shelf": 4.3, "book": 5.5,
		"bajillion": 1.5, "quirk": 2.5, "quirkness": 1.8, "headstrong": 2.4, "head": 5.5, "strong": 5.2,
	})
	de := easyStore(t, "de", map[string]string{
		"regen": "", "mantel": "", "regenmantel": "", "freund": "", "freundlichkeit": "", "odem": "", "kleinod": "",
		"klein": "", "freundlich": "", "regenschirm": "", "schirm": "",
	}, map[string]float64{
		"regen": 4.6, "mantel": 4.2, "regenmantel": 2.8, "freund": 5.0, "freundlich": 4.6, "freundlichkeit": 2.9, "odem": 2.6,
		"kleinod": 2.4, "klein": 5.4, "regenschirm": 2.7, "schirm": 3.5,
	})
	ctx := context.Background()
	for _, c := range []struct {
		s    *Store
		word string
		want bool // hinted at level 2 (threshold 3.0)
	}{
		{en, "raincoat", false}, {en, "bookshelf", false}, {en, "unhappiness", false},
		{en, "bajillion", true}, {en, "quirkness", true}, // quirk (2.5) is not common
		{en, "headstrong", true}, // only figurative: not transparent
		{de, "Regenmantel", false}, {de, "Freundlichkeit", false},
		{de, "Odem", true}, {de, "Kleinod", true}, // od is no part
		{de, "Regenschirm", true}, // schirm (3.5) is not common enough
	} {
		h, err := c.s.Hints(ctx, []string{c.word}, 2)
		if err != nil {
			t.Fatal(err)
		}
		if _, got := h[c.word]; got != c.want {
			t.Errorf("%s: hinted %v, want %v (easyZipf %.2f)", c.word, got, c.want, c.s.easyZipf(ctx, strings.ToLower(c.word)))
		}
	}
	if z := en.easyZipf(ctx, "raincoat"); z < 3.89 || z > 3.91 {
		t.Errorf("raincoat effective zipf %v, want 3.9", z)
	}
}
