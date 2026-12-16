package metadata_test

import (
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestGenericVolumeLabel(t *testing.T) {
	for _, c := range []struct {
		title, series string
		want          float64
		ok            bool
	}{
		{"Band 1", "", 1, true}, {"Bd. 12", "", 12, true}, {"Vol. 3", "", 3, true}, {"Volume 4", "", 4, true},
		{"Tome 5", "", 5, true}, {"#6", "", 6, true}, {"第7巻", "", 7, true}, {"8", "", 8, true}, {"band 2.5", "", 2.5, true},
		{"Noragami 1", "Noragami", 1, true}, {"Noragami Band 2", "Noragami", 2, true},
		{"Noragami 1", "", 0, false}, {"Stray Gods", "Noragami", 0, false}, {"Noragami", "Noragami", 0, false}, {"", "", 0, false},
	} {
		n, ok := metadata.GenericVolumeLabel(c.title, c.series)
		if ok != c.ok || (ok && *n != c.want) {
			t.Errorf("GenericVolumeLabel(%q, %q) = %v, %v; want %v, %v", c.title, c.series, n, ok, c.want, c.ok)
		}
	}
}

func TestTitleVolume(t *testing.T) {
	for title, want := range map[string]float64{
		"Noragami #27: Vol. 27": 27, "Noragami Vol. 3": 3, "Volume 4": 4, "Band 5": 5, "Bd. 6": 6, "Tome 7": 7,
		"Noragami 第8巻": 8, "One Piece 12": 12,
	} {
		if n := metadata.TitleVolume(title); n == nil || *n != want {
			t.Errorf("TitleVolume(%q) = %v; want %v", title, n, want)
		}
	}
	for _, title := range []string{"Noragami", "Stray Gods: Ein Anfang", "Fahrenheit 2024"} {
		if n := metadata.TitleVolume(title); n != nil {
			t.Errorf("TitleVolume(%q) = %v; want nil", title, *n)
		}
	}
}

func TestGenericQueryTitlePrefersRightVolume(t *testing.T) {
	q := metadata.Query{MediaType: metadata.MediaManga, Title: "Band 1", SeriesTitle: "Noragami", VolumeNumber: fp2(1)}
	v27 := metadata.Candidate{Provider: "comicvine", ExternalID: "27", Title: "Noragami #27: Vol. 27"}
	v1 := metadata.Candidate{Provider: "comicvine", ExternalID: "1", Title: "Noragami #1: Vol. 1"}
	th := metadata.DefaultThresholds
	th.Low = 0
	d := metadata.Decide(q, []metadata.Candidate{v27, v1}, th)
	byID := map[string]metadata.Candidate{}
	for _, c := range d.Candidates {
		byID[c.ExternalID] = c
	}
	if got := verdict(byID["27"], metadata.SignalVolumeNumber); got != metadata.VerdictMismatch {
		t.Errorf("Vol. 27 volume verdict = %q; want mismatch", got)
	}
	if got := verdict(byID["1"], metadata.SignalVolumeNumber); got != metadata.VerdictMatch {
		t.Errorf("Vol. 1 volume verdict = %q; want match", got)
	}
	if verdict(byID["1"], metadata.SignalTitle) != metadata.VerdictMatch {
		t.Errorf("a generic query title must not drag the title down: %+v", byID["1"].Reasons)
	}
	if s1, s27 := metadata.Score(q, v1), metadata.Score(q, v27); s1 < 0.8 || s27 > s1*0.7 {
		t.Errorf("scores Vol. 1 = %.2f, Vol. 27 = %.2f; want Vol. 1 high, Vol. 27 far below", s1, s27)
	}
}

func TestCandidateSeries(t *testing.T) {
	for _, c := range []struct{ title, series, want string }{
		{"Biser Strip #41: Asterix", "", "Biser Strip"}, {"Noragami #27: Vol. 27", "", "Noragami"},
		{"One Piece 12", "", "One Piece"}, {"Asterix - Band 3", "", "Asterix"}, {"Stray Gods", "", ""},
		{"#5", "", ""}, {"Anything #1", "Real Series", "Real Series"},
	} {
		if got := metadata.CandidateSeries(metadata.Candidate{Title: c.title, Series: c.series}); got != c.want {
			t.Errorf("CandidateSeries(%q, %q) = %q, want %q", c.title, c.series, got, c.want)
		}
	}
}
