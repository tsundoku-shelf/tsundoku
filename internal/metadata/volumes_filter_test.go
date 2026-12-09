package metadata

import (
	"slices"
	"testing"
)

func TestSeriesVolumesFiltersJunk(t *testing.T) {
	sm := &SeriesMetadata{Volumes: []VolumeMetadata{
		{Number: 1, Title: "Harry Potter Boxed Set, Books 1-5"},
		{Number: 1, Title: "Harry Potter Collection #1-6"},
		{Number: 1, Title: "Harry Potter Audio Collection"},
		{Number: 1, Title: "Harry Potter y la piedra filosofal audiolibro"},
		{Number: 1, Title: "Harry Potter (Full-Cast Edition)"},
		{Number: 1, Title: "Harry Potter 2 Books Bundle Collection"},
		{Number: 1, Title: "Harry Potter and the Philosopher's Stone"},
		{Number: 1, Title: "Harry Potter and the Sorcerer's Stone"},
		{Number: 0.5, Title: "The Collector"},
		{Number: 2, Title: "Harry Potter and the Chamber of Secrets"},
		{Number: 2, Title: "Harry Potter / Chamber"},
	}}
	count, vols := seriesVolumes(sm, "")
	var got []string
	for _, v := range vols {
		got = append(got, v.Title)
	}
	want := []string{"The Collector", "Harry Potter and the Philosopher's Stone", "Harry Potter and the Chamber of Secrets"}
	if !slices.Equal(got, want) || count != 2 {
		t.Errorf("got %q count %d", got, count)
	}
}

func TestSeriesVolumesLanguage(t *testing.T) {
	sm := &SeriesMetadata{Volumes: []VolumeMetadata{
		{Number: 1, Title: "Harry Potter and the Philosopher's Stone", Language: "en"},
		{Number: 1, Title: "Harry Potter und der Stein der Weisen", Language: "de"},
		{Number: 2, Title: "Harry Potter and the Chamber of Secrets", Language: "en"},
	}}
	_, vols := seriesVolumes(sm, "de")
	// Only the German volume is in the language; the English volume 2 is dropped with the rest.
	if len(vols) != 1 || vols[0].Title != "Harry Potter und der Stein der Weisen" {
		t.Errorf("de: %+v", vols)
	}
	// Never empty the list because of the language.
	if _, vols = seriesVolumes(sm, "fr"); len(vols) != 2 || vols[0].Title != "Harry Potter and the Philosopher's Stone" {
		t.Errorf("fr: %+v", vols)
	}
	sm.Volumes[0].Language, sm.Volumes[2].Language = "", ""
	if _, vols = seriesVolumes(sm, "de"); len(vols) != 2 || vols[0].Title != "Harry Potter und der Stein der Weisen" {
		t.Errorf("unknown: %+v", vols)
	}
}
