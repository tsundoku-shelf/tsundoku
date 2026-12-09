package dictionary

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestImportTranslations(t *testing.T) {
	ctx := context.Background()
	// German dump: English entries with German glosses (en to de).
	de, st := importFixture(t, "de", false)
	if st.Trans != 2 || !de.HasTranslations() {
		t.Fatalf("stats %+v", st)
	}
	g, err := de.Translations(ctx, "en", "de", "go")
	want := []TransGroup{{Pos: "verb", Glosses: []string{"gehen, fahren", "funktionieren (Maschine)"}}}
	if err != nil || !reflect.DeepEqual(g, want) {
		t.Errorf("go: %+v %v", g, err)
	}
	if g, _ := de.Translations(ctx, "en", "de", "walk"); len(g) != 1 || g[0].Glosses[0] != "zu Fuß gehen, wandern, spazieren" {
		t.Errorf("\"to walk\" is stored as walk: %+v", g)
	}
	if g, _ := de.Translations(ctx, "en", "de", "went"); len(g) != 0 {
		t.Errorf("inflected forms are not translated: %+v", g)
	}
	if g, _ := de.Translations(ctx, "en", "de", "ice"); len(g) != 0 {
		t.Errorf("phrases are skipped: %+v", g)
	}
	// The German entries themselves are not translations.
	if g, _ := de.Translations(ctx, "de", "en", "gehen"); len(g) != 0 {
		t.Errorf("%+v", g)
	}

	// English dump: German entries with English glosses (de to en) and translations[] of English ones.
	en, _ := importFixture(t, "en", false)
	g, _ = en.Translations(ctx, "de", "en", "gehen")
	want = []TransGroup{{Pos: "verb", Glosses: []string{"to go, walk (move on foot)", "to work, function"}}}
	if !reflect.DeepEqual(g, want) {
		t.Errorf("gehen: %+v", g)
	}
	if g, _ := en.Translations(ctx, "de", "en", "ging"); len(g) != 0 {
		t.Errorf("ging: %+v", g)
	}
	g, _ = en.Translations(ctx, "en", "de", "city")
	want = []TransGroup{{Pos: "noun", Glosses: []string{"Stadt, Großstadt"}}}
	if !reflect.DeepEqual(g, want) {
		t.Errorf("city (translations[]): %+v", g)
	}
	if g, _ := en.Translations(ctx, "en", "fr", "city"); len(g) != 0 {
		t.Errorf("only supported languages: %+v", g)
	}
	if !en.HasTranslations() {
		t.Error("HasTranslations")
	}
}

func TestTransHint(t *testing.T) {
	for in, want := range map[string]string{
		"gehen, fahren":                                "gehen, fahren",
		"gehen, fahren, laufen":                        "gehen, fahren",
		"to go, walk (move on foot)":                   "to go, walk",
		"(intransitiv) gehen":                          "gehen",
		"zu Fuß gehen, wandern, spazieren":             "zu Fuß gehen, wandern",
		"eine sehr lange Beschreibung ohne Ende, kurz": "",
		"Plural von Stadt":                             "",
		"Stadt; Großstadt":                             "Stadt",
		"":                                             "",
	} {
		if got := transHint(in, "xyz"); got != want {
			t.Errorf("transHint(%q) = %q, want %q", in, got, want)
		}
	}
	if transHint("Hand", "hand") != "" {
		t.Error("same word")
	}
}

func bothInstalled(t *testing.T, only ...string) *Service {
	t.Helper()
	de, _ := filepath.Abs("testdata/de.jsonl")
	en, _ := filepath.Abs("testdata/en.jsonl")
	svc := New(t.Context(), t.TempDir(), map[string]string{"de": "file://" + de, "en": "file://" + en})
	f := freqFixture(t)
	svc.SetFrequencyURLs(map[string]string{"de": f, "en": f})
	t.Cleanup(svc.Close)
	for _, l := range only {
		if err := svc.Install(l); err != nil {
			t.Fatal(err)
		}
		waitState(t, svc, l, StateInstalled)
	}
	return svc
}

func TestLookupTarget(t *testing.T) {
	ctx := context.Background()
	svc := bothInstalled(t, "de", "en")
	if st, _ := svc.Status("de"); !st.Translations {
		t.Errorf("status %+v", st)
	}
	// Inflected form: the lemma of the English dictionary is translated.
	r, err := svc.LookupTarget(ctx, "en", "de", "went", "")
	if err != nil || !r.Found || r.FormOf == nil || r.Target != "de" || len(r.Translations) != 1 ||
		r.Translations[0].Glosses[0] != "gehen, fahren" || r.TranslationAttribution == nil ||
		r.TranslationAttribution.URL != "https://de.wiktionary.org/wiki/go" {
		t.Fatalf("%+v %v", r, err)
	}
	// Second source: the translations[] of the English entry, when the German dump has none.
	r, _ = svc.LookupTarget(ctx, "en", "de", "city", "")
	if len(r.Translations) != 1 || r.Translations[0].Glosses[0] != "Stadt, Großstadt" {
		t.Errorf("city: %+v", r.Translations)
	}
	// German to English comes from the English dump.
	r, _ = svc.LookupTarget(ctx, "de", "en", "ging", "")
	if !r.Found || len(r.Translations) != 1 || r.Translations[0].Glosses[0] != "to go, walk (move on foot)" ||
		r.TranslationAttribution.URL != "https://en.wiktionary.org/wiki/gehen" {
		t.Errorf("ging: %+v", r)
	}
	// Unknown word: found is false, no translations.
	r, err = svc.LookupTarget(ctx, "en", "de", "zzzzz", "")
	if err != nil || r.Found || len(r.Translations) != 0 {
		t.Errorf("%+v %v", r, err)
	}
	// Without a target it is a plain lookup.
	if r, _ := svc.LookupTarget(ctx, "en", "", "go", ""); r.Target != "" || r.Translations != nil {
		t.Errorf("%+v", r)
	}
	if _, err := svc.LookupTarget(ctx, "en", "en", "go", ""); !errors.Is(err, ErrSameLanguage) {
		t.Errorf("err %v", err)
	}
	if _, err := svc.LookupTarget(ctx, "en", "xx", "go", ""); !errors.Is(err, ErrUnsupported) {
		t.Errorf("err %v", err)
	}
}

func TestLookupTargetOnlyTargetInstalled(t *testing.T) {
	ctx := context.Background()
	svc := bothInstalled(t, "de")
	// The English dictionary is not installed: just the translation (the word is found by suffix rules).
	r, err := svc.LookupTarget(ctx, "en", "de", "walked", "")
	if err != nil || r.Found || len(r.Entries) != 0 || len(r.Translations) != 1 || r.Translations[0].Glosses[0] != "zu Fuß gehen, wandern, spazieren" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := svc.LookupTarget(ctx, "de", "en", "gehen", ""); !errors.Is(err, ErrTargetNotInstalled) {
		t.Errorf("err %v", err)
	}
	if _, err := svc.Lookup(ctx, "en", "go", ""); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("err %v", err)
	}
	if _, err := svc.TranslationHints(ctx, "en", "de", []string{"city"}, 2); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("hints without the book language: %v", err)
	}
}

func TestTranslationHints(t *testing.T) {
	ctx := context.Background()
	svc := bothInstalled(t, "de", "en")
	// English words are not in the (German) test frequency list, so they count as unknown: hinted
	// when they have a hint and at least four letters.
	h, err := svc.TranslationHints(ctx, "en", "de", []string{"city", "go", "went", "Walk."}, 2)
	if err != nil {
		t.Fatal(err)
	}
	// "went" is a form of "go" (2 letters: its rarity is unknown, but "went" has four).
	want := map[string]string{"city": "Stadt, Großstadt", "went": "gehen, fahren"}
	for k, v := range want {
		if h[k] != v {
			t.Errorf("%s = %q, want %q (%v)", k, h[k], v, h)
		}
	}
	if _, ok := h["go"]; ok {
		t.Errorf("go: %v", h)
	}
	// German to English.
	h, err = svc.TranslationHints(ctx, "de", "en", []string{"Obdach", "Haus", "Quatschkopf"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 0 {
		t.Errorf("Obdach has no English gloss in the fixture: %v", h)
	}
	if _, err := svc.TranslationHints(ctx, "de", "de", nil, 2); !errors.Is(err, ErrSameLanguage) {
		t.Errorf("err %v", err)
	}
	only := bothInstalled(t, "en")
	if _, err := only.TranslationHints(ctx, "en", "de", []string{"city"}, 2); !errors.Is(err, ErrTargetNotInstalled) {
		t.Errorf("err %v", err)
	}
}
