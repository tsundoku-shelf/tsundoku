package dictionary

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"„Gehen“":      "gehen",
		"«Hund»":       "hund",
		"‚Schiff‘,":    "schiff",
		"don’t":        "don't",
		"Dampf­schiff": "dampfschiff",
		"Donau.":       "donau",
		"(Äpfel)":      "äpfel",
		"Äpfel":       "äpfel",
		"—":            "",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func importFixture(t *testing.T, lang string, gz bool) (*Store, Stats) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", lang+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if gz {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		w.Write(data)
		w.Close()
		data = b.Bytes()
	}
	dest := filepath.Join(t.TempDir(), "dict", lang+".db")
	st, err := Import(context.Background(), bytes.NewReader(data), lang, dest, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest + ".tmp"); err == nil {
		t.Error("temp file left behind")
	}
	s, err := OpenStore(lang, dest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, st
}

func TestImportGerman(t *testing.T) {
	for _, gz := range []bool{false, true} {
		_, st := importFixture(t, "de", gz)
		// gehen, Dampfschiff, Donau, Schiff, Dampf, Hund, Obdach, Zuckmayer, Quatschkopf, Qux, Ross; "ging" is only a form; other languages, phrases and junk are skipped.
		if st.Entries != 16 {
			t.Errorf("gz=%v entries = %d, want 16", gz, st.Entries)
		}
		if st.Forms < 8 {
			t.Errorf("gz=%v forms = %d", gz, st.Forms)
		}
	}
}

func TestImportEnglishIgnoresOtherLanguages(t *testing.T) {
	s, st := importFixture(t, "en", false)
	if st.Entries != 5 {
		t.Errorf("entries = %d, want 5", st.Entries)
	}
	r, err := s.Lookup(context.Background(), "gehen", "")
	if err != nil || r.Found {
		t.Errorf("German word found in the English dictionary: %+v %v", r, err)
	}
}

func TestImportEmptyFails(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "x.db")
	_, err := Import(context.Background(), bytes.NewReader([]byte(`{"word":"a","lang_code":"fr"}`+"\n")), "de", dest, "t", nil)
	if err == nil {
		t.Fatal("want error")
	}
	if _, err := os.Stat(dest); err == nil {
		t.Error("dest written")
	}
}

func TestLookupGerman(t *testing.T) {
	s, _ := importFixture(t, "de", false)
	ctx := context.Background()

	r, _ := s.Lookup(ctx, "„gehen“", "")
	if !r.Found || r.Word != "gehen" || r.FormOf != nil || r.Entries[0].Pos != "verb" {
		t.Fatalf("gehen: %+v", r)
	}
	// The obsolete sense is dropped, the others keep their examples.
	if n := len(r.Entries[0].Senses); n != 2 || r.Entries[0].Senses[0].Example == "" || r.Entries[0].Senses[1].Gloss != "in Ordnung sein" {
		t.Errorf("senses: %+v", r.Entries[0].Senses)
	}
	if r.Attribution == nil || r.Attribution.License != "CC BY-SA 4.0" || r.Attribution.URL != "https://de.wiktionary.org/wiki/gehen" {
		t.Errorf("attribution: %+v", r.Attribution)
	}

	for _, form := range []string{"ging", "Gegangen", "geht"} {
		r, _ = s.Lookup(ctx, form, "")
		if !r.Found || r.Word != "gehen" || r.FormOf == nil || r.FormOf.Lemma != "gehen" {
			t.Errorf("%s: %+v", form, r)
		}
	}
	r, _ = s.Lookup(ctx, "ging", "")
	if len(r.FormOf.Tags) == 0 {
		t.Errorf("tags missing: %+v", r.FormOf)
	}
	// Plural with the article stripped from the stored form.
	r, _ = s.Lookup(ctx, "Dampfschiffe", "")
	if !r.Found || r.Word != "Dampfschiff" || r.FormOf == nil {
		t.Errorf("Dampfschiffe: %+v", r)
	}
	r, _ = s.Lookup(ctx, "hunde", "")
	if !r.Found || r.Word != "Hund" {
		t.Errorf("hunde: %+v", r)
	}

	r, _ = s.Lookup(ctx, "Zzzzqx", "")
	if r.Found || len(r.Entries) != 0 || r.Attribution != nil {
		t.Errorf("unknown: %+v", r)
	}
	r, _ = s.Lookup(ctx, "„“", "")
	if r.Found {
		t.Errorf("empty: %+v", r)
	}
}

func TestLookupGermanCompound(t *testing.T) {
	s, _ := importFixture(t, "de", false)
	ctx := context.Background()
	r, _ := s.Lookup(ctx, "Donaudampfschiff", "")
	if !r.Found || r.Word != "Dampfschiff" || r.Compound == nil || r.Compound.Head != "Dampfschiff" {
		t.Fatalf("%+v", r)
	}
	want := []string{"donau", "dampf", "schiff"}
	if len(r.Compound.Parts) != 3 {
		t.Fatalf("parts: %v", r.Compound.Parts)
	}
	for i, p := range want {
		if r.Compound.Parts[i] != p {
			t.Errorf("parts: %v, want %v", r.Compound.Parts, want)
		}
	}
	// Fugen-s: Hundes... "Donausschiff" style: head + s + known tail.
	r, _ = s.Lookup(ctx, "Hundsschiff", "")
	if !r.Found || r.Compound == nil || r.Compound.Parts[0] != "hund" {
		t.Errorf("Fugen-s: %+v", r)
	}
	// A plural tail is found through the forms.
	r, _ = s.Lookup(ctx, "Donauschiffe", "")
	if !r.Found || r.Word != "Schiff" || r.Compound == nil {
		t.Errorf("plural tail: %+v", r)
	}
}

func TestLookupEnglish(t *testing.T) {
	s, _ := importFixture(t, "en", false)
	ctx := context.Background()
	for _, w := range []string{"went", "goes", "Going", "gone"} {
		r, _ := s.Lookup(ctx, w, "")
		if !r.Found || r.Word != "go" || r.FormOf == nil || r.FormOf.Lemma != "go" {
			t.Errorf("%s: %+v", w, r)
		}
	}
	r, _ := s.Lookup(ctx, "go", "")
	if len(r.Entries) != 2 || r.Entries[0].Pos != "verb" || len(r.Entries[0].Senses) != 2 {
		t.Errorf("go: %+v", r)
	}
	if r.Entries[0].Senses[0].Example != "I'm going to the shop." {
		t.Errorf("example: %q", r.Entries[0].Senses[0].Example)
	}
	for in, lemma := range map[string]string{"walked": "walk", "cities": "city", "stopping": "stop", "walks": "walk", "city’s": "city"} {
		r, _ := s.Lookup(ctx, in, "")
		if !r.Found || r.Word != lemma || r.FormOf == nil {
			t.Errorf("%s: %+v", in, r)
		}
	}
}

func fixtureService(t *testing.T, url string) *Service {
	t.Helper()
	svc := New(t.Context(), t.TempDir(), map[string]string{"de": url})
	svc.SetFrequencyURLs(map[string]string{"de": freqFixture(t)})
	svc.SetAnnotationURLs(map[string]string{"de": annFixture(t)})
	t.Cleanup(svc.Close)
	return svc
}

func freqFixture(t *testing.T) string {
	abs, err := filepath.Abs("testdata/wordfreq_de.msgpack.gz")
	if err != nil {
		t.Fatal(err)
	}
	return "file://" + abs
}

// annFixture is an annotation file that matches no sense of the fixtures.
func annFixture(t *testing.T) string {
	abs, err := filepath.Abs("testdata/hints_none.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return "file://" + abs
}

func waitState(t *testing.T, svc *Service, lang, want string) Status {
	t.Helper()
	for i := 0; i < 500; i++ {
		st, _ := svc.Status(lang)
		if st.State == want {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	st, _ := svc.Status(lang)
	t.Fatalf("state %s, want %s (%+v)", st.State, want, st)
	return st
}

func TestServiceInstallLifecycle(t *testing.T) {
	data, _ := os.ReadFile("testdata/de.jsonl")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	defer srv.Close()
	svc := fixtureService(t, srv.URL)

	if st, _ := svc.Status("de"); st.State != StateNotInstalled {
		t.Fatalf("state %s", st.State)
	}
	if _, err := svc.Lookup(t.Context(), "de", "gehen", ""); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("err %v", err)
	}
	if err := svc.Install("de"); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, svc, "de", StateInstalled)
	if st.Entries != 16 || st.SizeBytes == 0 || st.InstalledAt == nil || st.Source != srv.URL {
		t.Errorf("status %+v", st)
	}
	r, err := svc.Lookup(t.Context(), "de", "ging", "Er ging.")
	if err != nil || !r.Found {
		t.Fatalf("%+v %v", r, err)
	}
	if err := svc.Install("xx"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("err %v", err)
	}
	// Survives a restart of the service.
	svc2 := New(t.Context(), filepath.Dir(filepath.Dir(svc.dbPath("de"))), nil)
	defer svc2.Close()
	if st, _ := svc2.Status("de"); st.State != StateInstalled || st.Entries != 16 {
		t.Errorf("after restart: %+v", st)
	}
	if err := svc.Delete("de"); err != nil {
		t.Fatal(err)
	}
	if st, _ := svc.Status("de"); st.State != StateNotInstalled {
		t.Errorf("after delete: %+v", st)
	}
}

func TestServiceFailureAndCancel(t *testing.T) {
	fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 500) }))
	defer fail.Close()
	svc := fixtureService(t, fail.URL)
	if err := svc.Install("de"); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, svc, "de", StateFailed)
	if st.Error == "" {
		t.Error("no error text")
	}
	svc.Delete("de")

	// A download that never ends can be cancelled; only one install runs at a time.
	block := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.Write([]byte(`{"word":"a"}` + "\n"))
		w.(http.Flusher).Flush()
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	defer close(block)
	svc = fixtureService(t, slow.URL)
	if err := svc.Install("de"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Install("de"); !errors.Is(err, ErrBusy) {
		t.Errorf("second install: %v", err)
	}
	if err := svc.Delete("de"); !errors.Is(err, ErrBusy) {
		t.Errorf("delete while installing: %v", err)
	}
	for i := 0; i < 500; i++ {
		if st, _ := svc.Status("de"); st.BytesTotal == 1000 && st.BytesRead > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st, _ := svc.Status("de"); st.State != StateInstalling || st.BytesTotal != 1000 {
		t.Errorf("status %+v", st)
	}
	if err := svc.Cancel("de"); err != nil {
		t.Fatal(err)
	}
	st = waitState(t, svc, "de", StateFailed)
	if st.Error != "cancelled" {
		t.Errorf("error %q", st.Error)
	}
	if err := svc.Cancel("de"); !errors.Is(err, ErrNotRunning) {
		t.Errorf("cancel idle: %v", err)
	}
}

func TestServiceFileSource(t *testing.T) {
	abs, _ := filepath.Abs("testdata/de.jsonl")
	svc := fixtureService(t, "file://"+abs)
	if err := svc.Install("de"); err != nil {
		t.Fatal(err)
	}
	waitState(t, svc, "de", StateInstalled)
}

func TestReadCBPack(t *testing.T) {
	f, err := os.Open("testdata/wordfreq_de.msgpack.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got := map[string]float64{}
	if err := ReadCBPack(f, func(w string, z float64) { got[w] = z }); err != nil {
		t.Fatal(err)
	}
	// Real values of wordfreq's large_de: element i is -(i-1) centibels, Zipf = cB/100 + 9.
	for w, want := range map[string]float64{"gehen": 5.65, "hund": 4.86, "dampfschiff": 2.60, "obdach": 2.94} {
		if d := got[w] - want; d > 0.001 || d < -0.001 {
			t.Errorf("%s: zipf %.3f, want %.2f", w, got[w], want)
		}
	}
	if len(got) != 17 {
		t.Errorf("%d words", len(got))
	}
	if err := ReadCBPack(bytes.NewReader([]byte("nope")), func(string, float64) {}); err == nil {
		t.Error("garbage accepted")
	}
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write([]byte{0x92, 0x81, 0xa6, 'f', 'o', 'r', 'm', 'a', 't', 0xa3, 'x', 'y', 'z', 0x90})
	w.Close()
	if err := ReadCBPack(&b, func(string, float64) {}); err == nil {
		t.Error("wrong format accepted")
	}
}

func TestHintHeuristics(t *testing.T) {
	z := map[string]float32{"unterkunft": 4.05, "obdach": 2.94, "haus": 5.4, "mensch": 5.0, "dach": 4.5, "alt": 4.5}
	if h := hintFromSynonyms([]string{"Dach über dem Kopf", "Unterkunft", "Köter"}, "obdach", z); h != "Unterkunft" {
		t.Errorf("synonym %q", h)
	}
	if h := hintFromSynonyms([]string{"Dach", "Haus"}, "obdach", z); h != "Haus" {
		t.Errorf("most common wins: %q", h)
	}
	if h := hintFromSynonyms([]string{"Unterkunft"}, "haus", z); h != "" {
		t.Errorf("not clearly more common: %q", h)
	}
	for in, want := range map[string]string{
		"(umgangssprachlich) alberner Mensch; Spaßvogel": "alberner Mensch",
		"to move on foot (especially quickly)":           "to move on foot",
		"[1] Haustier, das bellt":                        "Haustier, das bellt",
		"A large settlement.":                            "A large settlement",
		"mit Dampfkraft angetriebenes Schiff":            "mit Dampfkraft angetriebenes Schiff",
		"plural of house":                                "",
		"":                                               "",
		"(rare)":                                         "",
		"jemand, der jemanden oder etwas rettet":         "wer jemanden oder etwas rettet",
		"Person, die etwas tut; Handelnder":              "wer etwas tut",
		"etwas, das man tragen kann":                     "was man tragen kann",
		"a person who rescues":                           "a person who rescues",
		"jemand":                                         "",
		"etwas, das":                                     "",
		"jemand, der zu viele Dinge auf einmal tun will": "",    // too long for a phrase
		"Ort, an dem man vor Wetter geschützt ist":       "Ort", // "an dem" is no relative pronoun here: cut at the comma
		"Haus, wo man wohnt":                             "Haus, wo man wohnt",
	} {
		if got := hintFromGloss(in, "xyzzy", "", "de"); got != want {
			t.Errorf("hintFromGloss(%q) = %q, want %q", in, got, want)
		}
	}
}

func installedFixture(t *testing.T) *Service {
	t.Helper()
	abs, _ := filepath.Abs("testdata/de.jsonl")
	svc := fixtureService(t, "file://"+abs)
	if err := svc.Install("de"); err != nil {
		t.Fatal(err)
	}
	waitState(t, svc, "de", StateInstalled)
	return svc
}

func TestHints(t *testing.T) {
	svc := installedFixture(t)
	ctx := context.Background()
	if st, _ := svc.Status("de"); !st.Hints {
		t.Fatalf("status: %+v", st)
	}
	words := []string{"Obdach", "Dampfschiff", "Dampfschiffe", "Hund", "gehen", "ging", "Zuckmayer", "Quatschkopf", "Qux", "„Obdach“", "Zzzz", "12", "Ross"}
	hints := func(level int) map[string]string {
		h, err := svc.Hints(ctx, "de", words, level)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	// Level 1 (Zipf < 2.5): nothing but the unknown word; Obdach is 2.94, Dampfschiff 2.60.
	h := hints(1)
	if len(h) != 1 || h["Quatschkopf"] != "alberner Mensch" {
		t.Errorf("level 1: %v", h)
	}
	// Level 2 (< 3.0): Obdach (synonym, more common by a margin).
	h = hints(2)
	if h["Obdach"] != "Unterkunft" || h["„Obdach“"] != "Unterkunft" || h["Quatschkopf"] == "" {
		t.Errorf("level 2: %v", h)
	}
	// Dampf (3.8) + Schiff (4.7) is transparent: effective 3.5, so only the higher levels hint it.
	if _, ok := h["Dampfschiff"]; ok {
		t.Errorf("level 2 hints a transparent compound: %v", h)
	}
	if h4 := hints(4); h4["Dampfschiff"] != "Schiff mit Dampfantrieb" || h4["Dampfschiffe"] != "Schiff mit Dampfantrieb" {
		t.Errorf("level 4: %v", h4)
	}
	for _, no := range []string{"Hund", "gehen", "ging", "Zuckmayer", "Qux", "Zzzz", "12", "Ross"} {
		if _, ok := h[no]; ok {
			t.Errorf("%q must not be hinted: %v", no, h)
		}
	}
	// Hund is Zipf 4.86: no level reaches it.
	if _, ok := hints(5)["Hund"]; ok {
		t.Error("common word hinted")
	}
	if _, err := svc.Hints(ctx, "xx", words, 2); !errors.Is(err, ErrUnsupported) {
		t.Errorf("err %v", err)
	}
	if h, err := svc.Hints(ctx, "de", nil, 2); err != nil || len(h) != 0 {
		t.Errorf("empty: %v %v", h, err)
	}
	// More words than one batch holds.
	var many []string
	for i := 0; i < 700; i++ {
		many = append(many, "Wort"+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	many = append(many, "Obdach")
	if h, err := svc.Hints(ctx, "de", many, 2); err != nil || h["Obdach"] != "Unterkunft" {
		t.Errorf("big batch: %v %v", h, err)
	}
}

func TestWeakHints(t *testing.T) {
	for _, h := range []string{"jemand", "etwas", "someone", "something", "a person", "eine Person", "Jemand.", "ein Mensch", ""} {
		if !isWeakHint(h) {
			t.Errorf("%q not weak", h)
		}
	}
	for _, h := range []string{"wer rettet", "Unterkunft", "a person who rescues"} {
		if isWeakHint(h) {
			t.Errorf("%q weak", h)
		}
	}
	z := map[string]float32{"jemand": 5.5, "haus": 5.4}
	if h := hintFromSynonyms([]string{"jemand"}, "obdach", z); h != "" {
		t.Errorf("pronoun synonym %q", h)
	}
}

func TestHintsAmbiguousAndCasefold(t *testing.T) {
	svc := installedFixture(t)
	ctx := context.Background()
	// weiß is the adjective (colour) and a form of wissen, and "weiss" is Zipf 5.25: at no level a hint.
	words := []string{"weiß", "Weiß", "groß", "Straße", "STRASSE", "Retter", "wusste"}
	for level := 1; level <= 5; level++ {
		h, err := svc.Hints(ctx, "de", words, level)
		if err != nil {
			t.Fatal(err)
		}
		for _, no := range []string{"weiß", "Weiß", "groß", "Straße", "STRASSE", "wusste"} {
			if v, ok := h[no]; ok {
				t.Errorf("level %d: %q hinted with %q", level, no, v)
			}
		}
		want := level >= 2 // Retter is Zipf 2.8
		if got := h["Retter"]; want && got != "wer jemanden oder etwas rettet" || !want && got != "" {
			t.Errorf("level %d: Retter = %q", level, got)
		}
	}
	// The same word is only ambiguous if the readings are close: wissen (5.6) and weiß (5.25) are 0.35 apart.
	st, _ := svc.Status("de")
	if st.HintsOutdated {
		t.Error("fresh install reported as outdated")
	}
}

func TestHintsOutdatedStore(t *testing.T) {
	svc := installedFixture(t)
	store, err := svc.store("de")
	if err != nil {
		t.Fatal(err)
	}
	if store.HintsOutdated() {
		t.Error("current")
	}
	// Make a copy that looks like an old install (meta.hints = 1, a hint of "jemand").
	path := svc.dbPath("de")
	old := filepath.Join(t.TempDir(), "de.db")
	data, _ := os.ReadFile(path)
	os.WriteFile(old, data, 0o600)
	db, err := sql.Open("sqlite", old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE meta SET value = '1' WHERE key = 'hints'; UPDATE hints SET hint = 'jemand' WHERE word_norm = 'retter'`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := OpenStore("de", old)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !s.HintsOutdated() {
		t.Error("not outdated")
	}
	h, err := s.Hints(context.Background(), []string{"Retter", "weiß"}, 5)
	if err != nil || len(h) != 0 {
		t.Errorf("old hints: %v %v", h, err)
	}
}

func TestHintsNeedFrequencies(t *testing.T) {
	// A dictionary imported without the frequency step (as before word hints existed) says so.
	dest := filepath.Join(t.TempDir(), "de.db")
	data, _ := os.ReadFile("testdata/de.jsonl")
	if _, err := Import(context.Background(), bytes.NewReader(data), "de", dest, "t", nil); err != nil {
		t.Fatal(err)
	}
	s, err := OpenStore("de", dest)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.HasHints() {
		t.Error("HasHints")
	}
	if _, err := s.Hints(context.Background(), []string{"Obdach"}, 2); !errors.Is(err, ErrNoHints) {
		t.Errorf("err %v", err)
	}
}

func TestInstallFailsWithoutFrequencies(t *testing.T) {
	abs, _ := filepath.Abs("testdata/de.jsonl")
	svc := fixtureService(t, "file://"+abs)
	svc.SetFrequencyURLs(map[string]string{"de": "file://" + filepath.Join(t.TempDir(), "missing.gz")})
	if err := svc.Install("de"); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, svc, "de", StateFailed)
	if st.Error == "" {
		t.Error("no error")
	}
}

// makeOutdated sets meta.hints of an installed dictionary to an older version, as after an update of
// the server that builds hints differently.
func makeOutdated(t *testing.T, svc *Service) {
	t.Helper()
	svc.dropStore("de")
	db, err := sql.Open("sqlite", svc.dbPath("de"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE meta SET value = '1' WHERE key = 'hints'`); err != nil {
		t.Fatal(err)
	}
}

func TestAutoUpdateReinstallsOutdated(t *testing.T) {
	svc := installedFixture(t)
	if st, _ := svc.Status("de"); st.UpdateNeeded || !st.Usable {
		t.Fatalf("fresh install: %+v", st)
	}
	makeOutdated(t, svc)
	st, _ := svc.Status("de")
	if !st.UpdateNeeded || !st.HintsOutdated || !st.Usable {
		t.Fatalf("outdated: %+v", st)
	}
	svc.autoDelay, svc.autoEvery = time.Millisecond, time.Hour
	svc.StartAutoUpdate()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, _ = svc.Status("de")
		if st.State == StateInstalled && !st.UpdateNeeded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not updated: %+v", st)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st.HintsOutdated || !st.Hints || st.Entries != 16 {
		t.Errorf("after update: %+v", st)
	}
}

func TestAutoUpdateOff(t *testing.T) {
	svc := installedFixture(t)
	if !svc.AutoUpdate() {
		t.Fatal("default is on")
	}
	if err := svc.SetAutoUpdate(false); err != nil {
		t.Fatal(err)
	}
	makeOutdated(t, svc)
	svc.autoDelay, svc.autoEvery = time.Millisecond, time.Hour
	svc.StartAutoUpdate()
	time.Sleep(200 * time.Millisecond)
	if st, _ := svc.Status("de"); st.State != StateInstalled || !st.UpdateNeeded {
		t.Errorf("reinstalled although switched off: %+v", st)
	}
	// Switching it on checks right away.
	if err := svc.SetAutoUpdate(true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if st, _ := svc.Status("de"); st.State == StateInstalled && !st.UpdateNeeded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not updated after switching on")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAutoUpdateSettingPersists(t *testing.T) {
	dir := t.TempDir()
	a := New(t.Context(), dir, nil)
	if !a.AutoUpdate() {
		t.Fatal("default is on")
	}
	if err := a.SetAutoUpdate(false); err != nil {
		t.Fatal(err)
	}
	if b := New(t.Context(), dir, nil); b.AutoUpdate() {
		t.Error("setting lost")
	}
	b, _ := os.ReadFile(filepath.Join(dir, "dictionaries", "settings.json"))
	if string(b) != `{"auto_update":false}` {
		t.Errorf("file %s", b)
	}
}

func TestStatusWhileReinstalling(t *testing.T) {
	// A server that stalls keeps the job running while the old file is inspected.
	data, _ := os.ReadFile("testdata/de.jsonl")
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Write(data)
	}))
	defer srv.Close()
	svc := installedFixture(t)
	svc.urls["de"] = srv.URL
	makeOutdated(t, svc)
	if err := svc.Install("de"); err != nil {
		t.Fatal(err)
	}
	st, _ := svc.Status("de")
	if st.State != StateInstalling || st.Automatic || !st.Usable || !st.Hints || !st.HintsOutdated || !st.Translations || st.SizeBytes == 0 || st.InstalledAt == nil {
		t.Errorf("while installing: %+v", st)
	}
	if _, err := svc.Lookup(t.Context(), "de", "ging", "Er ging."); err != nil {
		t.Errorf("lookup during reinstall: %v", err)
	}
	// The meta keeps the old values, as seen after a server stop.
	if m := svc.readMeta("de"); m.State != StateInstalling || m.Entries != 16 || m.InstalledAt == nil {
		t.Errorf("meta %+v", m)
	}
	if err := svc.Cancel("de"); err != nil {
		t.Fatal(err)
	}
	close(release)
	st = waitState(t, svc, "de", StateInstalled)
	if !st.Usable || st.Entries != 16 {
		t.Errorf("after cancel: %+v", st)
	}
	// A cancelled automatic update is not started again by a check.
	svc.skip["de"] = true
	svc.checkUpdates()
	if st, _ := svc.Status("de"); st.State != StateInstalled {
		t.Errorf("skipped language was reinstalled: %+v", st)
	}
}
