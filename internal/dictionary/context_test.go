package dictionary

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// contextFixture installs testdata/de_context.jsonl and makes the words of the test rare (Zipf 2).
func contextFixture(t *testing.T) *Store {
	t.Helper()
	abs, _ := filepath.Abs("testdata/de_context.jsonl")
	svc := fixtureService(t, "file://"+abs)
	if err := svc.Install("de"); err != nil {
		t.Fatal(err)
	}
	waitState(t, svc, "de", StateInstalled)
	svc.dropStore("de")
	db, err := sql.Open("sqlite", svc.dbPath("de"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO freq (word_norm, zipf) VALUES ('weiß', 2.0), ('weiss', 2.0), ('wissen', 2.0), ('bank', 2.0)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := svc.store("de")
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestTokenizeSentence(t *testing.T) {
	toks := tokenizeSentence("Oh, ich weiß… don’t „Ja“ 3,5 Ost-West")
	var got []string
	for _, tk := range toks {
		got = append(got, tk.Text)
	}
	want := []string{"Oh", ",", "ich", "weiß", "…", "don’t", "„", "Ja", "“", "3,5", "Ost", "-", "West"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tokens %q", got)
	}
	if toks[3].Start != 8 || toks[3].End != 12 {
		t.Errorf("weiß at %d-%d", toks[3].Start, toks[3].End)
	}
}

func TestPosFits(t *testing.T) {
	cases := []struct {
		upos string
		pos  []string
		want bool
	}{
		{"VERB", []string{"verb"}, true}, {"AUX", []string{"verb"}, true}, {"ADJ", []string{"adj"}, true},
		{"ADJ", []string{"Adjektiv"}, true}, {"NOUN", []string{"noun", "verb"}, true}, {"PROPN", []string{"name"}, true},
		{"ADP", []string{"prep"}, true}, {"DET", []string{"article"}, true}, {"SCONJ", []string{"conj"}, true},
		{"VERB", []string{"adj"}, false}, {"X", []string{"noun"}, false}, {"PUNCT", []string{"noun"}, false}, {"", []string{"noun"}, false},
	}
	for _, c := range cases {
		if got := posFits(c.upos, c.pos); got != c.want {
			t.Errorf("posFits(%s, %v) = %v", c.upos, c.pos, got)
		}
	}
}

func TestHintsInContextPicksReading(t *testing.T) {
	s := contextFixture(t)
	ctx := context.Background()
	sentences := [][]string{
		strings.Fields("Oh , ich weiß , was man sich über mich erzählt ."),
		strings.Fields("Die Wand ist weiß ."),
	}
	// Without context the two readings are equally common: no hint at all.
	if h, err := s.Hints(ctx, []string{"weiß"}, 2); err != nil || len(h) != 0 {
		t.Fatalf("bag of words: %v %v", h, err)
	}
	hs, err := s.HintsInContext(ctx, sentences, 2)
	if err != nil {
		t.Fatal(err)
	}
	got := map[[2]int]string{}
	for _, h := range hs {
		got[[2]int{h.Sentence, h.Token}] = h.Hint
	}
	// The verb in the first sentence (never the colour), the adjective in the second.
	if g := got[[2]int{0, 3}]; g == "eine unbunte Farbe habend" || g != "Kenntnis von etwas haben" {
		t.Errorf("weiß (verb): %q", g)
	}
	if g := got[[2]int{1, 3}]; g != "eine unbunte Farbe habend" {
		t.Errorf("weiß (adjective): %q", g)
	}
	if hs, _ := s.HintsInContext(ctx, [][]string{{}, {",", "."}}, 2); len(hs) != 0 {
		t.Errorf("punctuation: %v", hs)
	}
}

func TestLookupRanksReadingsBySentence(t *testing.T) {
	s := contextFixture(t)
	ctx := context.Background()
	plain, _ := s.Lookup(ctx, "weiß", "")
	if len(plain.Entries) != 1 || plain.Entries[0].Pos != "adj" || plain.FormOf != nil {
		t.Fatalf("without sentence: %+v", plain)
	}
	sent := "Oh, ich weiß, was man sich über mich erzählt."
	r, err := s.LookupAt(ctx, "weiß", sent, 8)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Found || r.Word != "wissen" || r.Entries[0].Pos != "verb" || r.Entries[0].Other || r.FormOf == nil || r.FormOf.Lemma != "wissen" {
		t.Fatalf("verb sentence: %+v", r)
	}
	if len(r.Entries) != 2 || r.Entries[1].Pos != "adj" || !r.Entries[1].Other {
		t.Errorf("the adjective stays, below: %+v", r.Entries)
	}
	// Without the offset the first occurrence counts.
	if r2, _ := s.Lookup(ctx, "weiß", sent); r2.Word != "wissen" {
		t.Errorf("no offset: %+v", r2)
	}
	r, _ = s.LookupAt(ctx, "weiß", "Die Wand ist weiß.", 13)
	if r.Word != "weiß" || r.Entries[0].Pos != "adj" || r.Entries[0].Other || r.FormOf != nil || len(r.Entries) != 2 || !r.Entries[1].Other {
		t.Errorf("adjective sentence: %+v", r)
	}
	// A form that only has one reading is not touched.
	r, _ = s.LookupAt(ctx, "wusste", "Er wusste es.", 3)
	if r.Word != "wissen" || len(r.Entries) != 1 || r.Entries[0].Other {
		t.Errorf("wusste: %+v", r)
	}
}

func TestLeskSenseOrder(t *testing.T) {
	s := contextFixture(t)
	ctx := context.Background()
	first := func(sentence string, offset int) string {
		r, err := s.LookupAt(ctx, "Bank", sentence, offset)
		if err != nil || !r.Found {
			t.Fatalf("%q: %+v %v", sentence, r, err)
		}
		if len(r.Entries[0].Senses) != 2 {
			t.Fatalf("senses lost: %+v", r.Entries[0].Senses)
		}
		return r.Entries[0].Senses[0].Gloss
	}
	if g := first("Wir saßen im Park auf der Bank.", 25); g != "Sitzgelegenheit für mehrere Personen" {
		t.Errorf("park: %q", g)
	}
	if g := first("Er brachte das Geld zur Bank.", 24); g != "Geldinstitut" {
		t.Errorf("money: %q", g)
	}
	// Nothing in common with either sense: the dictionary's order.
	if g := first("Die Bank ist da.", 4); g != "Sitzgelegenheit für mehrere Personen" {
		t.Errorf("no overlap: %q", g)
	}
	// Without a sentence: the dictionary's order.
	if r, _ := s.Lookup(ctx, "Bank", ""); r.Entries[0].Senses[0].Gloss != "Sitzgelegenheit für mehrere Personen" {
		t.Errorf("plain: %+v", r.Entries[0].Senses)
	}
}
