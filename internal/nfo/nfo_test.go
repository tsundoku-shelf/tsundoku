package nfo

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSeriesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	in := &Series{
		Title:            "Yotsuba&!",
		Kind:             "manga",
		Status:           "ongoing",
		Year:             2003,
		ReadingDirection: "rtl",
		Authors:          []string{"Kiyohiko Azuma"},
		Genres:           []string{"Comedy", "Slice of Life"},
		IDs:              []ProviderID{{Type: "anilist", Value: "30104"}},
		Locked:           []string{"summary"},
	}
	if err := WriteSeries(dir, in); err != nil {
		t.Fatal(err)
	}
	out, err := ReadSeries(dir)
	if err != nil {
		t.Fatal(err)
	}
	out.XMLName = in.XMLName
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip mismatch:\n in: %+v\nout: %+v", in, out)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, SeriesFile))
	if !strings.Contains(string(raw), `<uniqueid type="anilist">30104</uniqueid>`) {
		t.Errorf("unexpected XML:\n%s", raw)
	}
}

func TestReadMissing(t *testing.T) {
	a, err := ReadAuthor(t.TempDir())
	if a != nil || err != nil {
		t.Fatalf("got %v, %v; want nil, nil", a, err)
	}
}
