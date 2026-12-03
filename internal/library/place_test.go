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
		{KindBook, Volume{Title: "Who?", Author: "A/B"}, "A B/Who.epub"},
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
