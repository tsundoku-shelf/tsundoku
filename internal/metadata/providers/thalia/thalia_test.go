package thalia_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/thalia"
)

// The fixtures reproduce the structure of thalia.de as captured in a desktop browser on 2026-12-04
// (see docs/metadata.md): result items with dl-product and the "Band 1" badge, the schema.org Book
// and the details table (rows twice). Trimmed; the description is assembled from the captured sentence
// fragments, everything else of the text is invented.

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
}

func newServer(t *testing.T) *server {
	s := &server{detail: "detail.html", search: "search.html"}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL.RequestURI())
		detail, search := s.detail, s.search
		s.mu.Unlock()
		if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		switch {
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
	if !i.Scraper || i.DefaultEnabled || i.RequiresCredentials || !i.Supports(metadata.MediaBook) || i.Supports(metadata.MediaManga) ||
		!i.Capabilities.BookSearch || i.Capabilities.SeriesSearch || i.Rate.PerSecond > 0.34 || i.Rate.Burst != 1 {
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
		!strings.HasPrefix(c.CoverURL, "https://images.thalia.media/03/-/84558f3fdf664d908480a8c1dc15558e/") ||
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
