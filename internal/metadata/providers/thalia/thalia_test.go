package thalia_test

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/thalia"
)

// The fixtures reproduce the structure of thalia.de as captured in a desktop browser on 2026-12-04
// (search.html, detail.html; see docs/metadata.md): result items with dl-product and the "Band 1" badge,
// the schema.org Book and the details table (rows twice). Trimmed; the description is assembled from the
// captured sentence fragments, everything else of the text is invented.
//
// search-manga.html and detail-aot.html follow the structure read live on 2026-12-23 (badge spans,
// artikeldetails classes, series link), with real titles, categories and badges. Product numbers, image
// hashes, authors, translator and ISBN in them are made up.

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type server struct {
	*httptest.Server
	mu     sync.Mutex
	reqs   []string
	detail string
	search string // fixture of /suche for everything but the ISBN of the shown edition
	page   []byte // if set, served instead of the search and product fixtures
}

func newServer(t *testing.T) *server {
	s := &server{detail: "detail.html", search: "search.html"}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL.RequestURI())
		detail, search, page := s.detail, s.search, s.page
		s.mu.Unlock()
		if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		switch {
		case page != nil:
			_, _ = w.Write(page)
		case r.URL.Path == "/suche":
			switch r.URL.Query().Get("sq") {
			case "9783551559227": // the shown edition
				_, _ = w.Write(fixture(t, "search.html"))
			case "9783551551672": // an old edition: Thalia finds nothing
				_, _ = w.Write(fixture(t, "search-empty.html"))
			default:
				_, _ = w.Write(fixture(t, search))
			}
		case r.URL.Path == "/shop/home/artikeldetails/A1074644331":
			_, _ = w.Write(fixture(t, detail))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server) *thalia.Provider { return thalia.New(metadatatest.Client("thalia"), s.URL) }

func TestInfo(t *testing.T) {
	i := thalia.Info()
	if !i.Scraper || i.DefaultEnabled || i.RequiresCredentials || !i.Supports(metadata.MediaBook) || !i.Supports(metadata.MediaManga) ||
		!i.Supports(metadata.MediaComic) || !i.Capabilities.BookSearch || !i.Capabilities.ISBNLookup || i.Capabilities.SeriesSearch || i.Rate.PerSecond > 0.34 || i.Rate.Burst != 1 {
		t.Fatalf("%+v", i)
	}
}

func TestSearchByTitle(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "Harry Potter und der Stein der Weisen", Authors: []string{"J. K. Rowling"}})
	if err != nil {
		t.Fatal(err)
	}
	// The audio book and the toy are skipped; the e-book and the book without series stay.
	if len(got) != 3 {
		t.Fatalf("%d: %+v", len(got), got)
	}
	c := got[0]
	if c.ExternalID != "A1074644331" || c.Title != "Harry Potter und der Stein der Weisen" || c.Series != "Harry Potter" ||
		c.SeriesIndex == nil || *c.SeriesIndex != 1 || !slices.Equal(c.Authors, []string{"J. K. Rowling"}) || len(c.ISBNs) != 0 ||
		!strings.HasPrefix(c.CoverURL, "https://images.thalia.media/-/BF2000-2000/84558f3fdf664d908480a8c1dc15558e/") ||
		c.URL != s.URL+"/shop/home/artikeldetails/A1074644331" {
		t.Errorf("%+v", c)
	}
	if got[1].ExternalID != "A1000000002" || got[1].Series != "Harry Potter" || *got[1].SeriesIndex != 2 {
		t.Errorf("%+v", got[1])
	}
	if got[2].Title != "Das Geheimnis der Zauberer" || got[2].Series != "" || got[2].SeriesIndex != nil {
		t.Errorf("%+v", got[2])
	}
	if len(s.reqs) != 1 || !strings.Contains(s.reqs[0], "sq=Harry+Potter+und+der+Stein+der+Weisen+J.+K.+Rowling") {
		t.Errorf("%v", s.reqs)
	}
}

func TestSearchByISBN(t *testing.T) {
	s := newServer(t)
	// The ISBN of the edition Thalia shows: verified on the product page, so the ID carries it.
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{ISBN: "9783551559227", Title: "x"})
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].ExternalID != "A1074644331:9783551559227" || !slices.Equal(got[0].ISBNs, []string{"9783551559227"}) {
		t.Errorf("%+v", got[0])
	}
	// An old edition: no hit, and without a title nothing else to search.
	s2 := newServer(t)
	if got, err := provider(s2).SearchBook(context.Background(), metadata.Query{ISBN: "9783551551672"}); err != nil || got != nil {
		t.Errorf("%v %v", got, err)
	}
	// With a title the title is searched, and those candidates have no ISBN (it would be another edition's).
	got, err = provider(s2).SearchBook(context.Background(), metadata.Query{ISBN: "9783551551672", Title: "Harry Potter und der Stein der Weisen"})
	if err != nil || len(got) != 3 || len(got[0].ISBNs) != 0 {
		t.Errorf("%+v %v", got, err)
	}
}

func TestGetBookDoesNotTouchTheEdition(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "A1074644331")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Harry Potter und der Stein der Weisen" || b.SeriesName != "Harry Potter" || b.SeriesIndex == nil || *b.SeriesIndex != 1 ||
		b.OriginalTitle != "Harry Potter and the Philosopher's Stone" || b.Language != "de" ||
		!slices.Equal(b.CoverURLs, []string{"https://images.thalia.media/-/BF2000-2000/84558f3fdf664d908480a8c1dc15558e/harry-potter-und-der-stein-der-weisen-harry-potter-1-gebundene-ausgabe-j-k-rowling.jpeg"}) {
		t.Errorf("%+v", b)
	}
	if b.ISBN != "" || b.ReleaseDate != "" || b.Year != 0 || b.Publisher != "" || b.PageCount != 0 {
		t.Errorf("edition fields must stay empty: %+v", b)
	}
	want := []metadata.Person{{Name: "J. K. Rowling", Role: "author"}, {Name: "Klaus Fritz", Role: "translator"}, {Name: "George Caltsoudas", Role: "illustrator"}}
	if !slices.Equal(b.Authors, want) {
		t.Errorf("%+v", b.Authors)
	}
	if b.SummaryKind != metadata.SummaryBlurb || !strings.HasPrefix(b.Summary, "Detailreiche und prachtvoll veredelte Neugestaltung aller sieben Bände Bis zu seinem") ||
		!strings.Contains(b.Summary, "Bände") {
		t.Errorf("summary %q", b.Summary)
	}
	if len(b.Links) != 1 || b.Links[0].Name != "Thalia" {
		t.Errorf("%+v", b.Links)
	}
	// What reaches the merge: the marketing is cleaned off the blurb.
	f := b.Fields()
	if f.SummaryKind != metadata.SummaryBlurb || f.Summary !=
		"Bis zu seinem elften Geburtstag glaubt Harry Potter, er sei ein ganz normaler Junge. Doch dann kommt ein Brief aus Hogwarts, und Harrys Leben verändert sich für immer." {
		t.Errorf("cleaned summary %q", f.Summary)
	}
}

func TestGetBookWithVerifiedISBN(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "A1074644331:9783551559227")
	if err != nil {
		t.Fatal(err)
	}
	if b.ISBN != "9783551559227" || b.ReleaseDate != "2025-09-01" || b.Year != 2025 || b.Publisher != "Carlsen" || b.PageCount != 336 || b.ExternalID != "A1074644331:9783551559227" {
		t.Errorf("%+v", b)
	}
	// A different ISBN in the ID (the page changed to another edition): the edition fields stay empty.
	b, err = provider(s).GetBook(context.Background(), "A1074644331:9783551551672")
	if err != nil || b.ISBN != "" || b.ReleaseDate != "" {
		t.Errorf("%+v %v", b, err)
	}
}

func TestBlockedPages(t *testing.T) {
	s := newServer(t)
	s.detail, s.search = "blocked.html", "blocked.html"
	p := provider(s)
	var rl *metadata.RateLimitedError
	_, err := p.GetBook(context.Background(), "A1074644331")
	if !errors.As(err, &rl) || rl.RetryAfter < time.Hour || !metadata.IsTemporary(err) || !strings.Contains(err.Error(), "Thalia") {
		t.Errorf("product page: %v", err)
	}
	if _, err := p.SearchBook(context.Background(), metadata.Query{Title: "x"}); !errors.As(err, &rl) {
		t.Errorf("search page: %v", err)
	}
}

func TestForbiddenPausesTheProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", http.StatusForbidden) }))
	defer srv.Close()
	_, err := thalia.New(metadatatest.Client("thalia"), srv.URL).SearchBook(context.Background(), metadata.Query{Title: "x"})
	if err == nil || !metadata.IsTemporary(err) {
		t.Errorf("%v", err)
	}
}

func TestInvalidID(t *testing.T) {
	s := newServer(t)
	for _, id := range []string{"", "../x", "A12:abc", "123"} {
		if _, err := provider(s).GetBook(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if _, err := provider(s).GetBook(context.Background(), "A999"); !errors.Is(err, metadata.ErrNotFound) {
		t.Error("404")
	}
	if len(s.reqs) != 1 {
		t.Errorf("%v", s.reqs)
	}
	if _, err := provider(s).SearchSeries(context.Background(), metadata.Query{}); !errors.Is(err, metadata.ErrUnsupported) {
		t.Error(err)
	}
}

type row struct {
	title, series    string
	index            float64 // 0: none
	format, language string
}

func rowOf(c metadata.Candidate) row {
	r := row{c.Title, c.Series, 0, c.Format, c.Language}
	if c.SeriesIndex != nil {
		r.index = *c.SeriesIndex
	}
	return r
}

const (
	catManga   = "Buch (dtsch)/Bücher/Bücher-Reihen/Manga/One Piece"
	catNovel   = "Buch (dtsch)/Bücher/Romane & Erzählungen/Nach Ländern & Kontinenten/Asien"
	catComic   = "Buch (dtsch)/Bücher/Cartoons & Comics/Superhelden"
	catEnglish = "Buch (ling)/Bücher/Fremdsprachige Bücher/Englische Bücher/Comics & Mangas"
)

// searchOne searches a result page with one item in the markup of the site.
func searchOne(t *testing.T, media metadata.MediaType, name, category string, badges ...string) metadata.Candidate {
	t.Helper()
	spans := ""
	for _, b := range badges {
		spans += `<span class="tm-badges__badge">` + b + `</span>`
	}
	s := newServer(t)
	s.page = []byte(`<html><body><ul><li class="tm-produktliste__eintrag" data-productpage="1">` +
		`<a href="/shop/home/artikeldetails/A1"><dl-product name="` + html.EscapeString(name) + `" category="` + html.EscapeString(category) + `" product-id="A1"></dl-product>` +
		`<picture><img src="https://images.thalia.media/03/-/abc/x.jpeg"><div class="tm-badges">` + spans + `</div></picture>` +
		`<div class="tm-artikeldetails"><strong class="tm-artikeldetails__titel">x</strong><p class="tm-artikeldetails__formatbezeichnung"><span>Buch (Taschenbuch)</span></p></div></a></li></ul></body></html>`)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{MediaType: media, Title: "x"})
	if err != nil || len(got) != 1 {
		t.Fatalf("%s: %d %v", name, len(got), err)
	}
	return got[0]
}

func TestSearchMangaAndComics(t *testing.T) {
	s := newServer(t)
	s.search = "search-manga.html"
	// The category and the badges are enough, so a book library reads these the same way.
	for _, media := range []metadata.MediaType{metadata.MediaManga, metadata.MediaComic, metadata.MediaBook} {
		got, err := provider(s).SearchBook(context.Background(), metadata.Query{MediaType: media, Title: "One Piece"})
		if err != nil || len(got) != 10 {
			t.Fatalf("%s: %d %v", media, len(got), err)
		}
		want := []row{
			{"One Piece 113", "One Piece", 113, "Manga", "de"},
			{"One Piece 03", "One Piece", 3, "Manga", "de"},
			{"One Piece Sammelschuber 1: East Blue (inklusive Band 1–12)", "", 0, "Manga", "de"},
			{"One Piece – Sanjis leckere Piratenrezepte", "", 0, "Manga", "de"},
			{"Attack on Titan 5", "Attack on Titan", 5, "", "de"},
			{"Attack on Titan - No Regrets 2", "Attack on Titan - No Regrets", 2, "", "de"},
			{"Attack on Titan, Bände 26-30 im Sammelschuber mit Extra", "", 0, "Manga", "de"},
			{"Absolute Batman", "Absolute Batman", 2, "Comic", "de"},
			{"Batman. Year One. Deluxe Edition", "Batman. Year One. Deluxe Edition", 1, "Comic", "en"},
			{"Absolute Batman Vol. 1: The Zoo", "Absolute Batman", 1, "Comic", "en"},
		}
		for i, c := range got {
			if r := rowOf(c); r != want[i] {
				t.Errorf("%s: %+v, want %+v", media, r, want[i])
			}
		}
		if got[0].CoverURL != "https://images.thalia.media/-/BF2000-2000/00000000000000000000000000000001/one-piece-113.jpeg" ||
			!slices.Equal(got[0].Authors, []string{"Eiichiro Oda"}) || got[3].Authors != nil {
			t.Errorf("%+v %+v", got[0], got[3])
		}
	}
}

func TestSearchBadges(t *testing.T) {
	for _, badges := range [][]string{{"Band 1", "- 18%"}, {"- 18%", "Band 1"}} {
		if c := searchOne(t, metadata.MediaComic, "Batman", catComic, badges...); c.SeriesIndex == nil || *c.SeriesIndex != 1 {
			t.Errorf("%v: %+v", badges, c)
		}
	}
	if c := searchOne(t, metadata.MediaComic, "Batman", catComic, "- 24%", "71043"); c.Series != "" || c.SeriesIndex != nil {
		t.Errorf("%+v", c)
	}
}

func TestSearchCategories(t *testing.T) {
	for _, tc := range []struct{ category, format, language string }{
		{catEnglish, "Comic", "en"},
		{catEnglish + "/Mangas", "Comic", "en"},
		{"Buch (dtsch)/Bücher/Manga/Nach Verlagen/Carlsen Verlag", "Manga", "de"},
		{catComic, "Comic", "de"},
		{catNovel, "", "de"},
		{"Buch (ling)/Bücher/Fremdsprachige Bücher/Französische Bücher/Romane", "", "fr"},
		{"Buch (ling)/Bücher/Fremdsprachige Bücher/Spanische Bücher/Romane", "", "es"},
		{"Buch (ling)/Bücher/Fremdsprachige Bücher/Italienische Bücher/Romane", "", "it"},
		{"Buch (ling)/Bücher/Fremdsprachige Bücher", "", ""},
		{"eBook/Comics/Manga", "Manga", ""},
	} {
		if c := searchOne(t, metadata.MediaBook, "Titel", tc.category); c.Format != tc.format || c.Language != tc.language {
			t.Errorf("%s: %q %q", tc.category, c.Format, c.Language)
		}
	}
}

func TestSearchVolumeNumbers(t *testing.T) {
	for _, tc := range []struct {
		media          metadata.MediaType
		name, category string
		badge          string
		series         string
		index          float64
	}{
		// The number equals the badge: a volume everywhere.
		{metadata.MediaBook, "Attack on Titan 5", catNovel, "Band 5", "Attack on Titan", 5},
		{metadata.MediaBook, "Fahrenheit 451", catNovel, "", "", 0},
		{metadata.MediaBook, "Fahrenheit 451", catNovel, "Band 2", "", 0},
		// In a manga library every result is read as a volume, also one the shop files elsewhere.
		{metadata.MediaManga, "Fahrenheit 451", catNovel, "", "Fahrenheit", 451},
		// The title wins over the badge.
		{metadata.MediaBook, "One Piece - Mangas Bd. 71", catManga, "Band 70", "One Piece", 71},
		{metadata.MediaBook, "Attack on Titan Band 6", "eBook/Comics/Manga", "", "Attack on Titan", 6},
		// A marked number in the middle, for manga and comics only.
		{metadata.MediaBook, "Absolute Batman Vol. 1: The Zoo", catEnglish, "", "Absolute Batman", 1},
		{metadata.MediaComic, "Saga Bd. 2 - Krieg", catNovel, "", "Saga", 2},
		{metadata.MediaBook, "Saga Bd. 2 - Krieg", catNovel, "", "", 0},
		{metadata.MediaComic, "Saga 2: Krieg", catComic, "", "", 0},
	} {
		c := searchOne(t, tc.media, tc.name, tc.category, tc.badge)
		// The shop's filler is dropped from a title; nothing else changes it.
		title := strings.Replace(tc.name, " - Mangas", "", 1)
		if r := rowOf(c); r.series != tc.series || r.index != tc.index || r.title != title {
			t.Errorf("%s %s: %+v", tc.media, tc.name, r)
		}
	}
}

func TestSearchBoxSets(t *testing.T) {
	for _, name := range []string{
		"One Piece Sammelschuber 2", "One Piece Schuber 3", "Batman Omnibus 1", "Attack on Titan Box 2", "Naruto Boxset 1",
		"Naruto Box-Set 1", "One Piece Band 1–12", "Attack on Titan, Bände 26-30", "Attack on Titan Vol. 16-18",
		"Saga Band 1 - 3", "Harry Potter Boxset (Harry Potter 1)",
	} {
		for _, media := range []metadata.MediaType{metadata.MediaBook, metadata.MediaManga} {
			if c := searchOne(t, media, name, catManga, "Band 1"); c.Series != "" || c.SeriesIndex != nil {
				t.Errorf("%s: %+v", name, c)
			}
		}
	}
	// Not a box set: a composer, a number after the dash of a subtitle, a title that ends in "Box".
	for _, name := range []string{"Schubert 1", "Saga Vol. 1 - 100 Tage", "Bird Box (Malorie 1)"} {
		if c := searchOne(t, metadata.MediaComic, name, catComic, "Band 1"); c.Series == "" || c.SeriesIndex == nil {
			t.Errorf("%s: %+v", name, c)
		}
	}
}

// A box set must not score higher for a volume than it did when its badge made it that volume.
func TestBoxSetScore(t *testing.T) {
	for _, tc := range []struct {
		name   string
		badge  float64
		volume float64
	}{
		{"One Piece Sammelschuber 1: East Blue (inklusive Band 1–12)", 1, 1},
		{"Attack on Titan, Bände 26-30 im Sammelschuber mit Extra", 26, 26},
	} {
		c := searchOne(t, metadata.MediaManga, tc.name, catManga, "Band "+strconv.Itoa(int(tc.badge)))
		old := c
		old.Series, old.SeriesIndex = tc.name, &tc.badge
		series, _, _ := strings.Cut(tc.name, " Sammelschuber")
		series, _, _ = strings.Cut(series, ",")
		q := metadata.Query{MediaType: metadata.MediaManga, Title: series, SeriesTitle: series, VolumeNumber: &tc.volume}
		if got, before := metadata.Score(q, c), metadata.Score(q, old); got > before {
			t.Errorf("%s: %v > %v", tc.name, got, before)
		}
	}
}

func TestGetBookSeriesLink(t *testing.T) {
	get := func(name string) *metadata.BookMetadata {
		t.Helper()
		s := newServer(t)
		s.page = []byte(strings.ReplaceAll(string(fixture(t, "detail-aot.html")), "Attack on Titan 5", name))
		b, err := provider(s).GetBook(context.Background(), "A1033742651")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, tc := range []struct {
		name, series string
		index        float64
	}{
		{"Attack on Titan 5", "Attack on Titan", 5},
		{"Attack on Titan Bd. 5", "Attack on Titan", 5},
		{"Attack on Titan Vol. 5: The Wall", "Attack on Titan", 5},
		{"Attack on Titan - No Regrets 2", "Attack on Titan - No Regrets", 2},
		{"Attack on Titan", "Attack on Titan", 0},
		{"Levi 2", "Attack on Titan", 0},
		{"Attack on Titan, Bände 26-30 im Sammelschuber", "", 0},
		{"Attack on Titan Box 2", "", 0},
		{"Attack on Titan 5 (Titan Saga 3)", "Titan Saga", 3},
	} {
		b := get(tc.name)
		index := 0.0
		if b.SeriesIndex != nil {
			index = *b.SeriesIndex
		}
		if b.SeriesName != tc.series || index != tc.index {
			t.Errorf("%s: %q %v", tc.name, b.SeriesName, index)
		}
	}
	if b := get("Attack on Titan 5"); b.Title != "Attack on Titan 5" || b.OriginalTitle != "Shingeki no Kyojin" || b.Language != "de" || b.ISBN != "" {
		t.Errorf("%+v", b)
	}
}

func TestSearchVolumeTerm(t *testing.T) {
	n := 71.0
	for _, tc := range []struct {
		q    metadata.Query
		want string
	}{
		{metadata.Query{MediaType: metadata.MediaManga, Title: "One Piece", SeriesTitle: "One Piece", VolumeNumber: &n, Authors: []string{"Oda"}}, "One Piece 71"},
		{metadata.Query{MediaType: metadata.MediaComic, Title: "Band 71", SeriesTitle: "Batman", VolumeNumber: &n, Authors: []string{"Snyder"}}, "Batman 71"},
		{metadata.Query{MediaType: metadata.MediaBook, Title: "Discworld", SeriesTitle: "Discworld", VolumeNumber: &n, Authors: []string{"Pratchett"}}, "Discworld 71 Pratchett"},
		{metadata.Query{MediaType: metadata.MediaBook, Title: "Mort", SeriesTitle: "Discworld", VolumeNumber: &n, Authors: []string{"Pratchett"}}, "Mort Pratchett"},
	} {
		s := newServer(t)
		if _, err := provider(s).SearchBook(context.Background(), tc.q); err != nil {
			t.Fatal(err)
		}
		if len(s.reqs) != 1 || s.reqs[0] != "/suche?sq="+url.QueryEscape(tc.want) {
			t.Errorf("%q: %v", tc.want, s.reqs)
		}
	}
}

// A manga library searches series through the book search (see the registry).
func TestMangaSeriesFromBooks(t *testing.T) {
	s := newServer(t)
	s.search = "search-manga.html"
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{MediaType: metadata.MediaManga, Title: "One Piece"})
	if err != nil {
		t.Fatal(err)
	}
	series := metadata.SeriesFromBooks(thalia.ID, got)
	if len(series) == 0 || series[0].Title != "One Piece" || series[0].ExternalID != "series:One Piece|book:A2000000002" || series[0].FromBook {
		t.Fatalf("%+v", series)
	}
}
