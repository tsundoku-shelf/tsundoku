package metadata

import "testing"

func idx(f float64) *float64 { return &f }

func TestPickLocalized(t *testing.T) {
	cands := []Candidate{
		{Title: "Berserk, Vol. 3", Language: "en", Series: "Berserk", SeriesIndex: idx(3)},
		{Title: "Berserk 4", Language: "de", Series: "Berserk", SeriesIndex: idx(4)},           // wrong number
		{Title: "Berserk Box Set 1-3", Language: "de", Series: "Berserk", SeriesIndex: idx(3)}, // junk
		{Title: "Naruto 3", Language: "de", Series: "Naruto", SeriesIndex: idx(3)},             // other series
		{Title: "Berserk 3: Schwarzer Ritter", Language: "de", Series: "Berserk", SeriesIndex: idx(3)},
	}
	c, ok := pickLocalized(cands, 3, "de", "Berserk")
	if !ok || c.Title != "Berserk 3: Schwarzer Ritter" {
		t.Fatalf("got %+v %v", c, ok)
	}
	if _, ok := pickLocalized(cands[:4], 3, "de", "Berserk"); ok {
		t.Error("only wrong candidates, but one was picked")
	}
	if _, ok := pickLocalized(cands, 7, "de", "Berserk"); ok {
		t.Error("no candidate has volume 7")
	}
}

func TestPickLocalizedByISBNGroup(t *testing.T) {
	cands := []Candidate{
		{Title: "Berserk 2", Series: "Berserk", SeriesIndex: idx(2), ISBNs: []string{"9781506711980"}}, // English group
		{Title: "Berserk 2", Series: "Berserk", SeriesIndex: idx(2), ISBNs: []string{"9783551762153"}}, // German group
		{Title: "Berserk 2", Series: "Berserk", SeriesIndex: idx(2)},                                   // unknown language
	}
	c, ok := pickLocalized(cands, 2, "de", "Berserk")
	if !ok || c.ISBNs[0] != "9783551762153" {
		t.Errorf("got %+v %v", c, ok)
	}
}

func TestNeedsLocalization(t *testing.T) {
	for _, tc := range []struct {
		provider, title, vl, lang string
		want                      bool
	}{
		{"anilist", "The Black Swordsman", "", "de", true},
		{"anilist", "The Black Swordsman", "en", "de", true},
		{"hardcover", "Der schwarze Ritter", "de", "de", false},
		{"dnb", "Der schwarze Ritter", "", "de", false},
		{"dnb", "", "", "de", true},
		{"anilist", "Anything", "", "", false},
	} {
		if got := needsLocalization(tc.provider, tc.title, tc.vl, tc.lang); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}

func TestCleanVolumesLanguageAndJunk(t *testing.T) {
	got := CleanVolumes([]VolumeMetadata{
		{Number: 1, Title: "Berserk Box Set", Language: "de"},
		{Number: 1, Title: "Berserk 1", Language: "en"},
		{Number: 1, Title: "Berserk 1 (de)", Language: "de"},
		{Number: 2, Title: "Berserk 2", Language: "en"},
		{Number: 1, Title: "Berserk 1 again", Language: "de"},
	}, "de")
	if len(got) != 1 || got[0].Title != "Berserk 1 (de)" {
		t.Errorf("got %+v", got)
	}
}
