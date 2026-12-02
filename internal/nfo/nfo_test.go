package nfo

import (
	"encoding/xml"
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

func TestUnknownElementsSurviveARoundTrip(t *testing.T) {
	dir := t.TempDir()
	src := `<?xml version="1.0" encoding="UTF-8"?>
<series>
  <title>Discworld</title>
  <rating>9.1</rating>
  <actor><name>Somebody</name><role a="b">Reader</role></actor>
  <genre>Fantasy</genre>
  <fanart>poster &amp; more</fanart>
</series>`
	if err := os.WriteFile(filepath.Join(dir, SeriesFile), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := ReadSeries(dir)
	if err != nil || s == nil {
		t.Fatal(err)
	}
	if len(s.Extra) != 3 {
		t.Fatalf("extra elements: %+v", s.Extra)
	}
	s.Summary = "Flat."
	s.Genres = append(s.Genres, "Humour")
	if err := WriteSeries(dir, s); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, SeriesFile))
	for _, want := range []string{"<rating>9.1</rating>", `<role a="b">Reader</role>`, "<name>Somebody</name>", "<fanart>poster &amp; more</fanart>",
		"<summary>Flat.</summary>", "<genre>Humour</genre>"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("lost %s:\n%s", want, raw)
		}
	}
	again, err := ReadSeries(dir)
	if err != nil || len(again.Extra) != 3 || again.Title != "Discworld" || again.Summary != "Flat." {
		t.Fatalf("second read: %v %+v", err, again)
	}
	// Writing what was read changes nothing.
	b1, _ := MarshalSeries(again)
	if string(b1) != string(raw) {
		t.Errorf("not stable:\n%s\nvs\n%s", b1, raw)
	}

	a := &Author{Name: "Terry", Extra: []Element{{XMLName: xml.Name{Local: "custom"}, Inner: "x"}}}
	if err := WriteAuthor(dir, a); err != nil {
		t.Fatal(err)
	}
	got, err := ReadAuthor(dir)
	if err != nil || len(got.Extra) != 1 || got.Extra[0].Inner != "x" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestWriteAtomicLeavesNoTempFilesAndKeepsMode(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, SeriesFile)
	if err := os.WriteFile(p, []byte("<series/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteSeries(dir, &Series{Title: "A"}); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode())
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Errorf("leftovers: %v", ents)
	}
}
