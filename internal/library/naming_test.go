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
