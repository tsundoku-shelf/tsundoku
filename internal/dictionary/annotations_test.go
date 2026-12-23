package dictionary

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSenseKey(t *testing.T) {
	// hashlib.sha1("de|Flüstern|noun|sehr leises Sprechen…".encode()).hexdigest()[:16]
	if got := fmt.Sprintf("%016x", senseKey("de", "Flüstern", "noun", "  sehr leises \n Sprechen…")); got != "6e87dfc06f40041c" {
		t.Errorf("key %s", got)
	}
}

func TestReadAnnotations(t *testing.T) {
	in := strings.Join([]string{
		`{"format":1,"model":"x"}`,
		`{"key":"0000000000000001","word":"a","pos":"noun","level":1,"hint":"whisper","extra":true}`,
		`{"key":"0000000000000002","level":null}`,
		`{"key":"0000000000000003","level":6,"hint":"x"}`,
		`{"key":"0000000000000004","level":0,"hint":"x"}`,
		`{"key":"0000000000000005","level":2,"hint":"` + strings.Repeat("x", 61) + `"}`,
		`{"key":"0000000000000006","level":2,"hint":"` + strings.Repeat("x", maxAnnotationLine) + `"}`,
		`{"key":"0000000000000007","level":2}`,
		`{"key":"0000000000000008","hint":"no level"}`,
		`{"key":"zz","level":2,"hint":"x"}`,
		`not json`,
		`{"key":"0000000000000009","level":5,"hint":"last line without newline"}`,
	}, "\n")
	want := map[uint64]annotation{1: {1, "whisper"}, 2: {}, 9: {5, "last line without newline"}}
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write([]byte(in))
	w.Close()
	for name, data := range map[string][]byte{"plain": []byte(in), "gzip": gz.Bytes()} {
		got, err := readAnnotations(context.Background(), bytes.NewReader(data))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	for name, data := range map[string][]byte{"header only": []byte(`{"format":1}`), "html": []byte("<html>no</html>"), "truncated": gz.Bytes()[:gz.Len()-10]} {
		if _, err := readAnnotations(context.Background(), bytes.NewReader(data)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// tsense is a sense of a test entry; ann is "" (not annotated), "never" or "<level> <hint>".
type tsense struct {
	gloss, tag, ann string
}

type tentry struct {
	word, pos string
	senses    []tsense
	forms     []string
}

// annotatedService writes a dump and the matching annotation file and installs them.
func annotatedService(t *testing.T, lang string, entries []tentry) *Service {
	t.Helper()
	var dump, ann bytes.Buffer
	ann.WriteString(`{"format":1}` + "\n")
	for _, e := range entries {
		var senses, forms []map[string]any
		for _, s := range e.senses {
			m := map[string]any{"glosses": []string{s.gloss}}
			if s.tag != "" {
				m["tags"] = []string{s.tag}
			}
			senses = append(senses, m)
			if s.ann == "" {
				continue
			}
			a := map[string]any{"key": fmt.Sprintf("%016x", senseKey(lang, e.word, e.pos, s.gloss)), "level": nil}
			if s.ann != "never" {
				level, hint, _ := strings.Cut(s.ann, " ")
				a["level"], a["hint"] = json.Number(level), hint
			}
			b, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			ann.Write(append(b, '\n'))
		}
		for _, f := range e.forms {
			forms = append(forms, map[string]any{"form": f})
		}
		b, _ := json.Marshal(map[string]any{"word": e.word, "pos": e.pos, "lang_code": lang, "senses": senses, "forms": forms})
		dump.Write(append(b, '\n'))
	}
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return "file://" + p
	}
	svc := New(t.Context(), dir, map[string]string{lang: write("dump.jsonl", dump.Bytes())})
	svc.SetFrequencyURLs(map[string]string{lang: freqFixture(t)})
	svc.SetAnnotationURLs(map[string]string{lang: write("hints.jsonl", ann.Bytes())})
	t.Cleanup(svc.Close)
	if err := svc.Install(lang); err != nil {
		t.Fatal(err)
	}
	waitState(t, svc, lang, StateInstalled)
	return svc
}

func annotatedStore(t *testing.T, lang string, entries []tentry) *Store {
	t.Helper()
	st, err := annotatedService(t, lang, entries).store(lang)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func checkHint(t *testing.T, s *Store, word, tag string, level int, want string) {
	t.Helper()
	got, err := s.hintTokens(context.Background(), []HintToken{{word, tag}}, nil, level)
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != want {
		t.Errorf("%s/%s at level %d: %q, want %q", word, tag, level, got[0], want)
	}
}

var germanAnnotated = []tentry{
	{word: "Hund", pos: "noun", senses: []tsense{{"Haustier, das bellt", "", "1 Haustier"}}},
	{word: "Obdach", pos: "noun", senses: []tsense{{"Unterkunft für die Nacht", "", "1 Bleibe"}}},
	{word: "Wicht", pos: "noun", senses: []tsense{{"kleiner Kerl", "", "never"}}},
	{word: "Quatschkopf", pos: "noun", senses: []tsense{{"alberner Mensch", "", ""}}},
	{word: "Retter", pos: "noun", senses: []tsense{{"jemand, der jemanden oder etwas rettet", "", ""}, {"Helfer in der Not", "", "1 Helfer"}}},
	{word: "Zicke", pos: "noun", senses: []tsense{{"zänkische Frau", "vulgar", "1 Biest"}, {"junges Tier der Ziege", "dated", "1 Zicklein"}, {"weibliche Ziege", "", "3 Geiß"}}},
	{word: "Klepper", pos: "noun", senses: []tsense{{"altes Pferd", "dated", "1 Gaul"}}},
	{word: "Kate", pos: "noun", senses: []tsense{{"kleines Haus", "", "1 Kate"}}},
	{word: "Reif", pos: "noun", senses: []tsense{{"gefrorener Tau", "", "1 Frost"}}},
	{word: "Reif", pos: "adj", senses: []tsense{{"fertig zur Ernte", "", "1 erntefertig"}}},
	{word: "Fuchs", pos: "noun", senses: []tsense{{"rotes Raubtier", "", "1 Raubtier"}}},
	{word: "Fuchs", pos: "name", senses: []tsense{{"deutscher Familienname", "", ""}}},
	{word: "Flug", pos: "noun", senses: []tsense{{"Reise durch die Luft", "", "1 Luftreise"}}, forms: []string{"flog"}},
	{word: "flog", pos: "noun", senses: []tsense{{"ein erfundenes Ding", "", "1 Ding aus Luft"}}},
	{word: "Bank", pos: "noun", senses: []tsense{
		{"Sitzgelegenheit für mehrere Personen", "", "1 Sitz"},
		{"Institut, das Geld verwaltet und Kredite vergibt", "", "1 Geldhaus"}}},
	{word: "Schloss", pos: "noun", senses: []tsense{
		{"Vorrichtung an einer Tür", "", "5 Verschluss"},
		{"Gebäude, in dem ein König mit seinem Gefolge wohnt", "", "1 Palast"}}},
}

func TestAnnotatedHints(t *testing.T) {
	s := annotatedStore(t, "de", germanAnnotated)
	// The annotation wins: shown although Obdach is above the limit of level 1, and "never" hides a rare word.
	checkHint(t, s, "Obdach", "", 1, "Bleibe")
	checkHint(t, s, "Wicht", "", 5, "")
	// Hund is too common for any annotated hint (Zipf 4.86).
	checkHint(t, s, "Hund", "", 5, "")
	// Without annotation, and with an unannotated primary sense, the rules apply.
	checkHint(t, s, "Quatschkopf", "", 5, "alberner Mensch")
	checkHint(t, s, "Retter", "", 5, "wer jemanden oder etwas rettet")
	// Vulgar senses are skipped, plain ones come before dated ones, which are still used alone.
	checkHint(t, s, "Zicke", "", 2, "")
	checkHint(t, s, "Zicke", "", 3, "Geiß")
	checkHint(t, s, "Klepper", "", 1, "Gaul")
	// A hint that is the word itself says nothing.
	checkHint(t, s, "Kate", "", 5, "")
	// The part of speech picks the entry; without one that fits the first.
	checkHint(t, s, "Reif", "NOUN", 1, "Frost")
	checkHint(t, s, "Reif", "ADJ", 1, "erntefertig")
	checkHint(t, s, "Reif", "VERB", 1, "Frost")
	checkHint(t, s, "Reif", "", 1, "Frost")
	// German PROPN: nothing for words that are also names, otherwise a noun.
	checkHint(t, s, "Fuchs", "PROPN", 5, "")
	checkHint(t, s, "Fuchs", "NOUN", 5, "Raubtier")
	checkHint(t, s, "Obdach", "PROPN", 5, "Bleibe")
	// Two readings of equal frequency with different hints.
	checkHint(t, s, "flog", "", 5, "")
	// Without a sentence only the primary sense counts.
	h, err := s.Hints(context.Background(), []string{"Bank", "Schloss"}, 2)
	if err != nil || !reflect.DeepEqual(h, map[string]string{"Bank": "Sitz"}) {
		t.Errorf("words: %v %v", h, err)
	}
}

func TestAnnotatedSenseByContext(t *testing.T) {
	s := annotatedStore(t, "de", germanAnnotated)
	ctx := context.Background()
	for _, c := range []struct {
		sentence, word string
		level          int
		want           string
	}{
		{"Er trug das Geld und die Kredite zur Bank .", "Bank", 2, "Geldhaus"},
		{"Er trug das Geld zur Bank .", "Bank", 2, "Sitz"}, // one word is not enough
		{"Das Geld , das Geld , das Geld der Bank .", "Bank", 2, "Sitz"},
		// The word is as easy as its easiest sense (level 5); the sentence only picks the text.
		{"Der König und sein Gefolge sahen das Schloss .", "Schloss", 4, ""},
		{"Der König und sein Gefolge sahen das Schloss .", "Schloss", 5, "Palast"},
		{"Er öffnete das Schloss .", "Schloss", 5, "Verschluss"},
	} {
		sent := strings.Fields(c.sentence)
		// The neighbouring sentences are no context.
		hs, err := s.HintsInContext(ctx, [][]string{{"Geld", "Kredite", "König", "Gefolge"}, sent, {"Fluss", "Sand"}}, c.level)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, h := range hs {
			if h.Sentence == 1 && sent[h.Token] == c.word {
				got = h.Hint
			}
		}
		if got != c.want {
			t.Errorf("level %d %q: %q, want %q", c.level, c.sentence, got, c.want)
		}
	}
}

func TestAnnotatedHintsDoNotDeadlock(t *testing.T) {
	s := annotatedStore(t, "de", germanAnnotated)
	sent := [][]string{strings.Fields("Er trug das Geld und die Kredite zur Bank beim Schloss .")}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				if _, err := s.HintsInContext(ctx, sent, 5); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// setZipf changes the frequency of words in an installed dictionary.
func setZipf(t *testing.T, svc *Service, lang string, zipf map[string]float64) *Store {
	t.Helper()
	svc.dropStore(lang)
	db, err := sql.Open("sqlite", svc.dbPath(lang))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for w, z := range zipf {
		if _, err := db.Exec(`INSERT OR REPLACE INTO freq (word_norm, zipf) VALUES (?, ?)`, w, z); err != nil {
			t.Fatal(err)
		}
	}
	st, err := svc.store(lang)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// A common headword without any hint beats a rare lemma; old dictionaries behave as before.
func TestAnnotatedHeadwordReading(t *testing.T) {
	svc := annotatedService(t, "de", []tentry{
		{word: "Lied", pos: "noun", senses: []tsense{{"veraltet für Gesang", "", ""}}},
		{word: "leiden", pos: "verb", senses: []tsense{{"Schmerz ertragen", "", "1 dulden"}}, forms: []string{"lied"}},
		{word: "meiden", pos: "verb", senses: []tsense{{"Abstand halten", "", ""}}, forms: []string{"mied"}},
		{word: "Mied", pos: "noun", senses: []tsense{{"veraltet für Lohn", "", ""}}},
	})
	zipf := map[string]float64{"lied": 3.0, "leiden": 2.0, "mied": 3.0, "meiden": 2.0}
	s := setZipf(t, svc, "de", zipf)
	checkHint(t, s, "lied", "", 5, "")
	checkHint(t, s, "mied", "", 5, "")

	// Without sense_hints the headword without a hint is no reading: the lemma's rule hint, as before.
	svc.dropStore("de")
	db, err := sql.Open("sqlite", svc.dbPath("de"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`DROP TABLE sense_hints`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	s, err = svc.store("de")
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"", "VERB", "NOUN"} {
		checkHint(t, s, "lied", tag, 5, "Schmerz ertragen")
		checkHint(t, s, "mied", tag, 5, "Abstand halten")
	}
}

func TestAnnotatedWordGuards(t *testing.T) {
	svc := annotatedService(t, "de", []tentry{
		// Common surface word and common lemma.
		{word: "Herbst", pos: "noun", senses: []tsense{{"Weinlese", "", "1 Ernte"}}},
		{word: "herbsten", pos: "verb", senses: []tsense{{"Wein lesen", "", "1 lesen"}}, forms: []string{"herbste"}},
		// The easiest sense of all readings counts.
		{word: "Kiefer", pos: "noun", senses: []tsense{{"Nadelbaum", "", "1 Föhre"}}},
		{word: "Kiefer", pos: "verb", senses: []tsense{{"Holz schlagen", "", "3 holzen"}}},
		{word: "Ballen", pos: "noun", senses: []tsense{{"Bündel Ware", "", "1 Bündel"}, {"Teil der Hand", "", "never"}}},
		{word: "Flor", pos: "noun", senses: []tsense{{"dünnes Gewebe", "", "1 Gaze"}}},
		{word: "floren", pos: "verb", senses: []tsense{{"gut gedeihen", "", "never"}}, forms: []string{"flor"}},
		// A noun that is also a preposition.
		{word: "Samt", pos: "noun", senses: []tsense{{"weicher Stoff", "", "1 Velours"}}},
		{word: "samt", pos: "prep", senses: []tsense{{"zusammen mit", "", ""}}},
	})
	s := setZipf(t, svc, "de", map[string]float64{"herbst": 4.6, "herbste": 2.0, "herbsten": 4.6, "samt": 3.0, "flor": 2.0})
	checkHint(t, s, "Herbst", "NOUN", 5, "")
	checkHint(t, s, "herbste", "VERB", 5, "")
	checkHint(t, s, "Kiefer", "NOUN", 2, "")
	checkHint(t, s, "Kiefer", "NOUN", 3, "Föhre")
	checkHint(t, s, "Ballen", "NOUN", 5, "")
	checkHint(t, s, "Flor", "NOUN", 5, "") // a lemma of the word says never
	checkHint(t, s, "Samt", "NOUN", 5, "")
	s = setZipf(t, svc, "de", map[string]float64{"herbst": 4.5, "samt": 2.9})
	checkHint(t, s, "Herbst", "NOUN", 5, "Ernte")
	checkHint(t, s, "Samt", "NOUN", 5, "Velours")
}

func TestCalibratedLevel(t *testing.T) {
	for _, c := range []struct {
		lang  string
		level int
		zipf  float64
		want  int
	}{
		{"en", 1, 4.0, 4}, {"en", 5, 4.0, 5}, {"en", 1, 3.9, 3}, {"en", 1, 3.5, 3}, {"en", 1, 3.4, 2},
		{"en", 1, 3.0, 2}, {"en", 1, 2.9, 1}, {"en", 1, 0, 1}, {"de", 1, 4.5, 1},
	} {
		if got := calibratedLevel(c.lang, c.level, c.zipf); got != c.want {
			t.Errorf("calibratedLevel(%s, %d, %.1f) = %d, want %d", c.lang, c.level, c.zipf, got, c.want)
		}
	}
}

func TestAnnotatedHintsEnglish(t *testing.T) {
	s := annotatedStore(t, "en", []tentry{
		{word: "sally", pos: "noun", senses: []tsense{{"a kind of willow", "", "1 willow"}}},
		{word: "Sally", pos: "name", senses: []tsense{{"a female given name", "", ""}}},
		{word: "Fritz", pos: "noun", senses: []tsense{{"a German soldier", "", "1 German soldier"}}},
		{word: "May", pos: "noun", senses: []tsense{{"the fifth month", "", "1 month"}}},
		{word: "may", pos: "noun", senses: []tsense{{"the hawthorn in bloom", "", "1 hawthorn"}}},
		{word: "gloaming", pos: "noun", senses: []tsense{{"an alternative spelling of dusk", "", "1 wrong"}, {"the time after sunset", "", "1 dusk"}}},
	})
	// A capitalised word that is also a name is not explained, whatever its tag.
	checkHint(t, s, "sally", "NOUN", 1, "willow")
	checkHint(t, s, "Sally", "NOUN", 5, "")
	checkHint(t, s, "Sally", "", 5, "")
	checkHint(t, s, "Fritz", "NOUN", 1, "German soldier")
	checkHint(t, s, "fritz", "NOUN", 1, "")
	checkHint(t, s, "may", "NOUN", 1, "hawthorn")
	checkHint(t, s, "May", "NOUN", 1, "month")
	checkHint(t, s, "Fritz", "PROPN", 5, "")
	checkHint(t, s, "gloaming", "PROPN", 5, "")
	checkHint(t, s, "gloaming", "NOUN", 1, "dusk") // the first sense was never annotatable
}

func TestAnnotationsOldDictionary(t *testing.T) {
	svc := annotatedService(t, "de", germanAnnotated)
	svc.dropStore("de")
	db, err := sql.Open("sqlite", svc.dbPath("de"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`DROP TABLE sense_hints; UPDATE meta SET value = '4' WHERE key = 'hints'`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	s, err := svc.store("de")
	if err != nil {
		t.Fatal(err)
	}
	if s.hints == nil || s.hints.sense != nil {
		t.Fatal("want rule hints only")
	}
	checkHint(t, s, "Hund", "", 5, "")
	checkHint(t, s, "Quatschkopf", "", 5, "alberner Mensch")
	if r := svc.updateReason("de"); r != "hints_outdated" {
		t.Errorf("update reason %q", r)
	}
}

func TestInstallFailsWithoutAnnotations(t *testing.T) {
	missing := "file://" + filepath.Join(t.TempDir(), "missing.gz")
	// A first installation fails, before the dump is asked for.
	svc := fixtureService(t, "file://"+filepath.Join(t.TempDir(), "no-dump"))
	svc.SetAnnotationURLs(map[string]string{"de": missing})
	if err := svc.Install("de"); err != nil {
		t.Fatal(err)
	}
	if st := waitState(t, svc, "de", StateFailed); !strings.HasPrefix(st.Error, "word hint annotations: ") {
		t.Errorf("error %q", st.Error)
	}
	// A failed reinstall keeps the old dictionary.
	svc = installedFixture(t)
	before, _ := svc.Status("de")
	svc.SetAnnotationURLs(map[string]string{"de": missing})
	j, err := svc.start("de", false)
	if err != nil {
		t.Fatal(err)
	}
	<-j.done
	if j.err == nil || !strings.HasPrefix(j.err.Error(), "word hint annotations: ") {
		t.Errorf("error %v", j.err)
	}
	st, _ := svc.Status("de")
	if st.State != StateInstalled || !st.Usable || !st.InstalledAt.Equal(*before.InstalledAt) {
		t.Errorf("status %+v", st)
	}
	if r, err := svc.Lookup(t.Context(), "de", "gehen", ""); err != nil || !r.Found {
		t.Errorf("%+v %v", r, err)
	}
}
