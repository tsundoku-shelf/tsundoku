package postag

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func tagOf(t *testing.T, lang string, toks ...string) []string {
	t.Helper()
	tg, err := Load(lang)
	if err != nil {
		t.Fatal(err)
	}
	return tg.Tag(toks)
}

func TestGermanWeiss(t *testing.T) {
	cases := []struct {
		toks []string
		idx  int
		want string
	}{
		{strings.Fields("Oh , ich weiß , was man sich über mich erzählt ."), 3, VERB},
		{strings.Fields("Das weiße Haus ."), 1, ADJ},
		{strings.Fields("Die Wand ist weiß ."), 3, ADJ},
		{strings.Fields("Ich weiß nicht , was ich tun soll ."), 1, VERB},
	}
	for _, c := range cases {
		got := tagOf(t, "de", c.toks...)
		if got[c.idx] != c.want {
			t.Errorf("%v: %s is %s, want %s (all: %v)", c.toks, c.toks[c.idx], got[c.idx], c.want, got)
		}
	}
}

func TestEnglishSaw(t *testing.T) {
	got := tagOf(t, "en", strings.Fields("I can see the saw .")...)
	if got[5-1] != NOUN {
		t.Errorf("saw (noun): %v", got)
	}
	got = tagOf(t, "en", strings.Fields("They saw it .")...)
	if got[1] != VERB {
		t.Errorf("saw (verb): %v", got)
	}
}

func TestPunctuationAndEmpty(t *testing.T) {
	tg, _ := Load("de")
	if len(tg.Tag(nil)) != 0 {
		t.Error("empty")
	}
	if got := tg.Tag([]string{"„", "Ja", "“", "!"}); got[0] != PUNCT || got[2] != PUNCT || got[3] != PUNCT {
		t.Errorf("%v", got)
	}
}

func TestNoModel(t *testing.T) {
	if _, err := Load("xx"); err != ErrNoModel {
		t.Errorf("err %v", err)
	}
}

func TestModelRoundTrip(t *testing.T) {
	tg, err := Load("en")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := tg.Write(&buf); err != nil {
		t.Fatal(err)
	}
	tg2, err := Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	toks := strings.Fields("The quick brown fox jumps over the lazy dog .")
	a, b := tg.Tag(toks), tg2.Tag(toks)
	if strings.Join(a, " ") != strings.Join(b, " ") {
		t.Errorf("%v != %v", a, b)
	}
}

func TestReadConllu(t *testing.T) {
	const src = "# text = Er geht zum Haus.\n1\tEr\ter\tPRON\t_\t_\t0\t_\t_\t_\n2\tgeht\tgehen\tVERB\t_\t_\t0\t_\t_\t_\n3-4\tzum\t_\t_\t_\t_\t_\t_\t_\t_\n3\tzu\tzu\tADP\t_\t_\t0\t_\t_\t_\n4\tdem\tder\tDET\t_\t_\t0\t_\t_\t_\n4.1\tx\tx\tX\t_\t_\t_\t_\t_\t_\n5\tHaus\tHaus\tNOUN\t_\t_\t0\t_\t_\t_\n6\t.\t.\tPUNCT\t_\t_\t0\t_\t_\t_\n\n"
	s, err := ReadConllu(strings.NewReader(src))
	if err != nil || len(s) != 1 {
		t.Fatalf("%v %v", s, err)
	}
	if got := strings.Join(s[0].Words, " ") + "|" + strings.Join(s[0].Tags, " "); got != "Er geht zum Haus .|PRON VERB ADP NOUN PUNCT" {
		t.Error(got)
	}
}

func TestSpeed(t *testing.T) {
	tg, err := Load("de")
	if err != nil {
		t.Fatal(err)
	}
	sent := strings.Fields("Oh , ich weiß , was man sich über mich erzählt . Die Wand ist weiß , das Haus ist alt .")
	n := 0
	start := time.Now()
	for time.Since(start) < 200*time.Millisecond {
		tg.Tag(sent)
		n += len(sent)
	}
	rate := float64(n) / time.Since(start).Seconds()
	t.Logf("%.0f tokens/s", rate)
	if rate < 50000 {
		t.Errorf("too slow: %.0f tokens/s", rate)
	}
}
