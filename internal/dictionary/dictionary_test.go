package dictionary

import (
	"bytes"
	"compress/gzip"
	"context"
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
		// gehen, Dampfschiff, Donau, Schiff, Dampf, Hund; "ging" is only a form; other languages, phrases and junk are skipped.
		if st.Entries != 6 {
			t.Errorf("gz=%v entries = %d, want 6", gz, st.Entries)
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
	t.Cleanup(svc.Close)
	return svc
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
	if st.Entries != 6 || st.SizeBytes == 0 || st.InstalledAt == nil || st.Source != srv.URL {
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
	if st, _ := svc2.Status("de"); st.State != StateInstalled || st.Entries != 6 {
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
