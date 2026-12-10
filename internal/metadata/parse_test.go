package metadata_test

import (
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestNormalizeDate(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "1997": "1997", "1997-06": "1997-06", "1997-06-26": "1997-06-26", "2019-05-14T10:00:00Z": "2019-05-14",
		"June 26, 1997": "1997-06-26", "Jun 26, 1997": "1997-06-26", "26 June 1997": "1997-06-26", "June 1997": "1997-06",
		"26. Juni 1997": "1997-06-26", "26.06.1997": "1997-06-26", "[2019]": "2019", "©2019": "2019", "c2019": "2019",
		"[ca. 1850]": "1850", "2019-13": "2019", "no date": "", "p1999": "1999", "12345": "",
	} {
		if got := metadata.NormalizeDate(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestParseSeriesStatement(t *testing.T) {
	f := func(n float64) *float64 { return &n }
	for _, c := range []struct {
		in   string
		name string
		idx  *float64
	}{
		{"Harry Potter ; 1", "Harry Potter", f(1)},
		{"The Expanse, Book 3", "The Expanse", f(3)},
		{"Discworld (4)", "Discworld", f(4)},
		{"Die Känguru-Chroniken Band 2", "Die Känguru-Chroniken", f(2)},
		{"Series #12.5", "Series", f(12.5)},
		{"Fahrenheit 451", "Fahrenheit 451", nil},
		{"Perry Rhodan ;", "Perry Rhodan", nil},
		{"", "", nil},
	} {
		name, idx := metadata.ParseSeriesStatement(c.in)
		if name != c.name || (idx == nil) != (c.idx == nil) || (idx != nil && *idx != *c.idx) {
			t.Errorf("%q: got %q %v, want %q %v", c.in, name, idx, c.name, c.idx)
		}
	}
	if v := metadata.ParseVolume("Bd. 3"); v == nil || *v != 3 {
		t.Error("ParseVolume")
	}
	if metadata.ParseVolume("Sonderband") != nil {
		t.Error("ParseVolume without number")
	}
}

func TestInvertName(t *testing.T) {
	for in, want := range map[string]string{"Tolkien, J. R. R.": "J. R. R. Tolkien", "J. R. R. Tolkien": "J. R. R. Tolkien",
		"King, Stephen": "Stephen King", "Davis, Sammy, Jr.": "Davis, Sammy, Jr.", "Smith, Jr.": "Smith, Jr.", "Madonna": "Madonna",
		"Müller,": "Müller", " ": ""} {
		if got := metadata.InvertName(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// Numbers of providers and of file names meet in the same float64, so "v01" and "#001" match
// "1" and "001", and "1.5" stays 1.5.
func TestParseNumber(t *testing.T) {
	for in, want := range map[string]float64{"1": 1, "01": 1, "001": 1, " 12 ": 12, "#7": 7, "1.5": 1.5, "0": 0, "100.25": 100.25} {
		if got, ok := metadata.ParseNumber(in); !ok || got != want {
			t.Errorf("%q: %v %v, want %v", in, got, ok, want)
		}
		if v := metadata.ParseVolume("v" + in); in[0] != '#' && (v == nil || *v != want) {
			t.Errorf("file name v%s is not %v", in, want)
		}
	}
	for _, in := range []string{"", "1AU", "Annual 1", "½", "-1", "1/2", "abc", "1.2.3", "1,5"} {
		if got, ok := metadata.ParseNumber(in); ok {
			t.Errorf("%q: %v must not be a number", in, got)
		}
	}
}
