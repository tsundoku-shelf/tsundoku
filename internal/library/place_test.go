package library

import "testing"

func TestPlaceFollowsTheScanLayout(t *testing.T) {
	n := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		kind Kind
		v    Volume
		want string
	}{
		{KindBook, Volume{Title: "Dune", Author: "Frank Herbert"}, "Frank Herbert/Dune.epub"},
		{KindBook, Volume{Title: "Dune", Author: "Frank Herbert", Year: 1965}, "Frank Herbert/Dune (1965).epub"},
		{KindBook, Volume{Title: "Dune Messiah", Author: "Frank Herbert", Series: "Dune", Number: n(2)}, "Frank Herbert/Dune/02 - Dune Messiah.epub"},
		{KindBook, Volume{Title: "Who?", Author: "A/B"}, "A ∕ B/Who？.epub"},
		{KindBook, Volume{Title: "Loose"}, "Loose.epub"},
		{KindManga, Volume{Title: "Berserk", Series: "Berserk", Number: n(3)}, "Berserk/Berserk v03.epub"},
		// No series, no number.
		{KindManga, Volume{Title: "One-Shot", Number: n(3)}, "One-Shot/One-Shot.epub"},
		{KindBook, Volume{Title: "Loose", Author: "A B", Number: n(2), Year: 1999}, "A B/Loose (1999).epub"},
		{KindComic, Volume{Title: "Maus", Number: n(1), Year: 1991}, "Maus (1991)/Maus (1991).epub"},
		{KindManga, Volume{Title: "x", Series: "Berserk", Number: n(1.5)}, "Berserk/Berserk v01.5.epub"},
		{KindComic, Volume{Title: "Saga", Series: "Saga", Number: n(7), Year: 2012}, "Saga (2012)/Saga #007 (2012).epub"},
	} {
		if got := Place(c.kind, c.v).Path(".epub"); got != c.want {
			t.Errorf("%v %+v: %q, want %q", c.kind, c.v, got, c.want)
		}
		// What is named here is read back the same way by the scanner.
		pi := parsePath(c.kind, Place(c.kind, c.v).Path(".epub"))
		if c.v.Number != nil && c.v.Series != "" && (pi.Number == nil || *pi.Number != *c.v.Number) {
			t.Errorf("%q reads back as volume %v", c.want, pi.Number)
		}
	}
}

func TestSafeName(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a/b", "a ∕ b"}, {`a\b`, "a⧵b"}, {"a:b", "a꞉b"}, {"a*b", "a﹡b"}, {"a?b", "a？b"},
		{`a"b`, "a″b"}, {"a<b", "a＜b"}, {"a>b", "a＞b"}, {"a|b", "aǀb"},
		{"AC/DC", "AC ∕ DC"}, {"a / b", "a ∕ b"}, {"Title: Sub", "Title꞉ Sub"}, {"Trailing:", "Trailing"},
		{"Trailing :", "Trailing"}, {"x/", "x ∕"},
		{"a\x00b\tc\u007f", "abc"},
		{"  a   b. . ", "a b"},
		{"CON", "CON_"}, {"con", "con_"}, {"PRN", "PRN_"}, {"AUX", "AUX_"}, {"NUL", "NUL_"},
		{"con.cbz", "con_.cbz"}, {"nul.txt", "nul_.txt"}, {"Com1", "Com1_"}, {"COM9", "COM9_"},
		{"LPT1", "LPT1_"}, {"LPT9", "LPT9_"}, {"lpt5.epub", "lpt5_.epub"},
		{"CONAN", "CONAN"}, {"console", "console"}, {"COM0", "COM0"}, {"COM10", "COM10"}, {"Con Air", "Con Air"},
		{"Fate/Grand Order: X", "Fate ∕ Grand Order꞉ X"},
		{"..", ""},
	} {
		if got := SafeName(c.in); got != c.want {
			t.Errorf("SafeName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := safeName("ああああ", 2); got != "ああ" {
		t.Errorf("limit: %q", got)
	}
}

func TestNameKeyIgnoresLookalikes(t *testing.T) {
	for _, c := range [][2]string{
		{"a|b: c?", "aǀb꞉ c？"}, {"a|b: c?", "a｜b： c？"}, {"AC/DC", "AC ∕ DC"}, {"AC/DC", "AC／DC"},
		{`a\b*"c"`, "a⧵b﹡″c″"},
	} {
		if nameKey(c[0]) != nameKey(c[1]) {
			t.Errorf("nameKey(%q)=%q != nameKey(%q)=%q", c[0], nameKey(c[0]), c[1], nameKey(c[1]))
		}
	}
}

func TestIsOneShot(t *testing.T) {
	for _, c := range []struct {
		books        int
		status       string
		total        int
		stem, series string
		want         bool
	}{
		{1, "ended", 0, "x", "Y", true},
		{1, "cancelled", 5, "x", "Y", true},
		{1, "ongoing", 1, "Y", "Y", false},
		{1, "hiatus", 0, "Y", "Y", false},
		{1, "", 1, "x", "Y", true},
		{1, "", 0, "Y", "y", true},
		{1, "", 0, "Y 01", "Y", false},
		{1, "", 3, "Y", "Y", false},
		{2, "ended", 1, "Y", "Y", false},
		{0, "ended", 1, "Y", "Y", false},
	} {
		if got := IsOneShot(c.books, c.status, c.total, c.stem, c.series); got != c.want {
			t.Errorf("IsOneShot%+v = %v, want %v", c, got, c.want)
		}
	}
}
