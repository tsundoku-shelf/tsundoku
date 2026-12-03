package library

import "testing"

func TestParsePath(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		kind Kind
		rel  string
		want pathInfo
	}{
		{KindBook, "Terry Pratchett/Discworld/01 - The Colour of Magic.epub", pathInfo{
			Author: "Terry Pratchett", AuthorDir: "Terry Pratchett", Series: "Discworld",
			SeriesDir: "Terry Pratchett/Discworld", Title: "The Colour of Magic", Number: f(1)}},
		{KindBook, "Terry Pratchett/Good Omens (1990).epub", pathInfo{
			Author: "Terry Pratchett", AuthorDir: "Terry Pratchett", Title: "Good Omens", Year: 1990}},
		{KindBook, "1984.epub", pathInfo{Title: "1984"}},
		{KindBook, "Isaac Asimov/2001 - Foundation.epub", pathInfo{ // no series folder: number stays in title
			Author: "Isaac Asimov", AuthorDir: "Isaac Asimov", Title: "2001 - Foundation"}},
		{KindManga, "Yotsuba&!/Yotsuba&! v01.cbz", pathInfo{
			Series: "Yotsuba&!", SeriesDir: "Yotsuba&!", Title: "Yotsuba&! v01", Number: f(1)}},
		{KindManga, "One Piece/One Piece - Band 105 [Carlsen].cbz", pathInfo{
			Series: "One Piece", SeriesDir: "One Piece", Title: "One Piece - Band 105", Number: f(105)}},
		{KindManga, "Berserk Vol. 3.cb7", pathInfo{Series: "Berserk", Title: "Berserk Vol. 3", Number: f(3)}},
		{KindManga, "Akira 2.cbr", pathInfo{Series: "Akira", Title: "Akira 2", Number: f(2)}},
		{KindManga, "One Piece (2001)/One Piece - 009 - Tränen.cbz", pathInfo{
			Series: "One Piece", SeriesYear: 2001, SeriesDir: "One Piece (2001)", Title: "Tränen", Number: f(9)}},
		{KindManga, "One Piece (2001)/One Piece - 010 - O.K. Let's stand up!.cbz", pathInfo{
			Series: "One Piece", SeriesYear: 2001, SeriesDir: "One Piece (2001)", Title: "O.K. Let's stand up!", Number: f(10)}},
		{KindManga, "One Piece (2001)/One Piece - 011 - Der schlimmste Typ im Osten.cbz", pathInfo{
			Series: "One Piece", SeriesYear: 2001, SeriesDir: "One Piece (2001)", Title: "Der schlimmste Typ im Osten", Number: f(11)}},
		{KindManga, "Akira 02 - Kay.cbz", pathInfo{Series: "Akira", Title: "Kay", Number: f(2)}},
		{KindManga, "Akira #3 - Kay.cbz", pathInfo{Series: "Akira", Title: "Kay", Number: f(3)}},
		{KindComic, "Image/Saga (2012)/Saga #001 (2012).cbz", pathInfo{
			Publisher: "Image", Series: "Saga", SeriesYear: 2012, SeriesDir: "Image/Saga (2012)",
			Title: "Saga #001 (2012)", Number: f(1), Year: 2012}},
		{KindComic, "Batman (2016)/Batman 050 (2018) (digital).cbz", pathInfo{
			Series: "Batman", SeriesYear: 2016, SeriesDir: "Batman (2016)",
			Title: "Batman 050 (2018) (digital)", Number: f(50)}},
	} {
		got := parsePath(tc.kind, tc.rel)
		if !samePathInfo(got, tc.want) {
			t.Errorf("%s %q:\n got %+v (number %v)\nwant %+v (number %v)", tc.kind, tc.rel, got, num(got.Number), tc.want, num(tc.want.Number))
		}
	}
}

func num(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func samePathInfo(a, b pathInfo) bool {
	if num(a.Number) != num(b.Number) {
		return false
	}
	a.Number, b.Number = nil, nil
	a.NumberExplicit, b.NumberExplicit = false, false
	return a == b
}

func TestSortNames(t *testing.T) {
	if got := sortName("Terry Pratchett"); got != "Pratchett, Terry" {
		t.Errorf("sortName = %q", got)
	}
	if got := sortName("Pratchett, Terry"); got != "Pratchett, Terry" {
		t.Errorf("sortName = %q", got)
	}
	if got := sortTitle("The Expanse"); got != "Expanse, The" {
		t.Errorf("sortTitle = %q", got)
	}
}

func TestParsePathNumberExplicit(t *testing.T) {
	for _, tc := range []struct {
		kind     Kind
		rel      string
		explicit bool
		number   float64
		title    string
	}{
		{KindManga, "One Piece (2001)/One Piece - 042 - Die Piraten vs. CP 9.cbz", true, 42, "Die Piraten vs. CP 9"},
		{KindManga, "One Piece (2001)/One Piece - 064 - 100.000 vs. 10.cbz", true, 64, "100.000 vs. 10"},
		{KindManga, "Berserk/Berserk v03.cbz", true, 3, "Berserk v03"},
		{KindManga, "Akira/Akira 2.cbz", false, 2, "Akira 2"},
	} {
		got := parsePath(tc.kind, tc.rel)
		if got.Number == nil || *got.Number != tc.number || got.NumberExplicit != tc.explicit || got.Title != tc.title {
			t.Errorf("%q: got %+v (number %v), want number %v explicit %v title %q", tc.rel, got, num(got.Number), tc.number, tc.explicit, tc.title)
		}
	}
}

func TestAuthorName(t *testing.T) {
	for _, c := range []struct {
		author, hint, order, want string
	}{
		// Natural flips "Last, First" and leaves everything else alone.
		{"Tolkien, J. R. R.", "", "", "J. R. R. Tolkien"},
		{"Tolkien, J. R. R.", "", AuthorNatural, "J. R. R. Tolkien"},
		{"J. R. R. Tolkien", "Tolkien, J. R. R.", AuthorNatural, "J. R. R. Tolkien"},
		{"Frank Herbert", "", AuthorNatural, "Frank Herbert"},
		{"Voltaire", "", AuthorNatural, "Voltaire"},
		{"King, Jr.", "", AuthorNatural, "King, Jr."},
		{"Martin Luther King, Jr.", "", AuthorNatural, "Martin Luther King, Jr."},
		{"Doe, John, Jr.", "", AuthorNatural, "Doe, John, Jr."},
		{"Doe,", "", AuthorNatural, "Doe,"},
		{"  Tolkien ,  J. R. R. ", "", AuthorNatural, "J. R. R. Tolkien"},
		{"", "", AuthorNatural, ""},
		// Sorted derives, never double-flips, prefers the stored sort name.
		{"Frank Herbert", "", AuthorSorted, "Herbert, Frank"},
		{"J. R. R. Tolkien", "", AuthorSorted, "Tolkien, J. R. R."},
		{"Tolkien, J. R. R.", "", AuthorSorted, "Tolkien, J. R. R."},
		{"Tolkien, J. R. R.", "Tolkien, John", AuthorSorted, "Tolkien, John"},
		{"Terry Pratchett", "Pratchett, Terry", AuthorSorted, "Pratchett, Terry"},
		{"Terry Pratchett", "Terry Pratchett", AuthorSorted, "Pratchett, Terry"}, // not a sort form
		{"Voltaire", "Voltaire", AuthorSorted, "Voltaire"},
		{"Voltaire", "", AuthorSorted, "Voltaire"},
		{"Robert Downey Jr.", "", AuthorSorted, "Downey Jr., Robert"},
		{"Jr. Smith", "", AuthorSorted, "Smith, Jr."},
		{"Doe, John, Jr.", "", AuthorSorted, "Doe, John, Jr."},
	} {
		if got := AuthorName(c.author, c.hint, c.order); got != c.want {
			t.Errorf("AuthorName(%q, %q, %q) = %q, want %q", c.author, c.hint, c.order, got, c.want)
		}
	}
	if !ValidAuthorOrder("") || !ValidAuthorOrder("sorted") || ValidAuthorOrder("x") {
		t.Error("ValidAuthorOrder")
	}
}
