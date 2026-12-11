package goodreads_test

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
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/goodreads"
)

// The fixtures reproduce the structure of the pages as captured in a desktop browser on 2026-12-02
// (see docs/metadata.md): trimmed, with invented text. They are not complete pages.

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
	detail string // fixture served for /book/show/60407403
}

func newServer(t *testing.T) *server {
	s := &server{detail: "book.html"}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL.RequestURI())
		s.mu.Unlock()
		if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		switch {
		case r.URL.Path == "/book/auto_complete":
			w.Header().Set("Content-Type", "application/json")
			if strings.Contains(r.URL.Query().Get("q"), "Harry Potter Series") {
				_, _ = w.Write(fixture(t, "autocomplete-series.json"))
				return
			}
			if strings.Contains(r.URL.Query().Get("q"), "bösen") {
				_, _ = w.Write([]byte("[]")) // the long German title finds nothing
				return
			}
			_, _ = w.Write(fixture(t, "autocomplete.json"))
		case r.URL.Path == "/book/show/3":
			_, _ = w.Write(fixture(t, "book-hp2.html"))
		case r.URL.Path == "/series/45175-harry-potter" || r.URL.Path == "/series/45175":
			_, _ = w.Write(fixture(t, "series.html"))
		case r.URL.Path == "/series/7-big":
			if r.URL.Query().Get("page") == "2" {
				_, _ = w.Write(fixture(t, "series-page2.html"))
			} else {
				_, _ = w.Write(fixture(t, "series-page1.html"))
			}
		case r.URL.Path == "/series/8-consent":
			_, _ = w.Write(fixture(t, "series-consent.html"))
		case r.URL.Path == "/series/9-gone":
			http.NotFound(w, r)
		case r.URL.Path == "/book/isbn/9783551551672":
			http.Redirect(w, r, "/book/show/60407403-harry-potter-und-der-stein-der-weisen", http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/book/isbn/"):
			http.NotFound(w, r)
		case strings.HasPrefix(r.URL.Path, "/book/show/60407403"):
			_, _ = w.Write(fixture(t, s.detail))
		case r.URL.Path == "/book/show/6693":
			_, _ = w.Write(fixture(t, "book-ldjson.html"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server) *goodreads.Provider {
	return goodreads.New(metadatatest.Client("goodreads"), s.URL)
}

func TestInfo(t *testing.T) {
	i := goodreads.Info()
	if !i.Scraper || i.DefaultEnabled || i.RequiresCredentials || !i.Supports(metadata.MediaBook) || i.Supports(metadata.MediaManga) ||
		!i.Capabilities.ISBNLookup || !i.Capabilities.SeriesCountInDetails || !i.Capabilities.SeriesSearch || !i.Capabilities.BookSearch || i.Rate.PerSecond > 0.34 {
		t.Fatalf("%+v", i)
	}
}

func TestSearchByTitle(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "Fantastic Mr Fox", Authors: []string{"Roald Dahl"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d candidates (the entry without a valid ID is dropped): %+v", len(got), got)
	}
	c := got[0]
	if c.ExternalID != "6693" || c.Title != "Fantastic Mr. Fox" || !slices.Equal(c.Authors, []string{"Roald Dahl"}) ||
		c.CoverURL != "https://i.gr-assets.com/images/S/compressed.photo.goodreads.com/books/1390097292i/6693.jpg" ||
		c.Summary != "Nobody outfoxes Fantastic Mr. Fox!\n\nSomeone's been stealing from the farmers." ||
		c.URL != s.URL+"/book/show/6693" {
		t.Errorf("%+v", c)
	}
	if got[1].Title != "Harry Potter and the Sorcerer's Stone" {
		t.Errorf("series suffix kept: %q", got[1].Title)
	}
	if !strings.Contains(s.reqs[0], "q=Fantastic+Mr+Fox+Roald+Dahl") {
		t.Errorf("%v", s.reqs)
	}
}

func TestSearchLongTitleRetriesWithFirstWords(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "Alcatraz gegen die bösen Bibliothekare", Authors: []string{"Brandon Sanderson"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || len(s.reqs) != 2 {
		t.Fatalf("%d candidates, requests %v", len(got), s.reqs)
	}
	if !strings.Contains(s.reqs[0], "q=Alcatraz+gegen+die+b%C3%B6sen+Bibliothekare+Brandon+Sanderson") || !strings.Contains(s.reqs[1], "q=Alcatraz+gegen+Brandon+Sanderson") {
		t.Errorf("%v", s.reqs)
	}
}

func TestSearchByISBNFollowsRedirect(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{ISBN: "9783551551672"})
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	c := got[0]
	if c.ExternalID != "60407403" || c.Title != "Harry Potter und der Stein der Weisen" || c.Year != 1998 ||
		!slices.Equal(c.ISBNs, []string{"9783551551672"}) || !slices.Equal(c.Authors, []string{"J.K. Rowling"}) {
		t.Errorf("%+v", c)
	}
	if got, err := provider(s).SearchBook(context.Background(), metadata.Query{ISBN: "9780306406157"}); err != nil || got != nil {
		t.Errorf("unknown ISBN: %v %v", got, err)
	}
}

func TestGetBookApollo(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "60407403")
	if err != nil {
		t.Fatal(err)
	}
	if b.ExternalID != "60407403" || b.Title != "Harry Potter und der Stein der Weisen" {
		t.Errorf("title: %+v", b.Common)
	}
	if b.Summary != "Bis zu seinem elften Geburtstag glaubt Harry Potter, er sei ein ganz normaler Junge.\n\nDoch dann ändert sich alles & er erfährt die Wahrheit." {
		t.Errorf("summary %q", b.Summary)
	}
	want := []metadata.Person{{Name: "J.K. Rowling", Role: "author"}, {Name: "Klaus Fritz", Role: "translator"}, {Name: "Mary GrandPré", Role: "artist"}}
	if !slices.Equal(b.Authors, want) {
		t.Errorf("authors %+v", b.Authors)
	}
	if b.SeriesName != "Harry Potter" || b.SeriesIndex == nil || *b.SeriesIndex != 1 {
		t.Errorf("series %q %v", b.SeriesName, b.SeriesIndex)
	}
	if len(b.Genres) != 10 || b.Genres[0] != "Fantasy" || b.Genres[3] != "Childrens" {
		t.Errorf("genres %v", b.Genres)
	}
	if !slices.Equal(b.CoverURLs, []string{"https://m.media-amazon.com/images/S/compressed.photo.goodreads.com/books/1600000000i/60407403.jpg"}) {
		t.Errorf("cover %v", b.CoverURLs)
	}
	if b.Publisher != "Carlsen" || b.PageCount != 336 || b.ISBN != "9783551551672" || b.Language != "de" ||
		b.ReleaseDate != "1998-07-21" || b.Year != 1998 || b.OriginalTitle != "Harry Potter and the Philosopher's Stone" {
		t.Errorf("details %+v %d %s", b.Common, b.PageCount, b.ISBN)
	}
	if len(b.Links) != 1 || !strings.HasPrefix(b.Links[0].URL, "https://www.goodreads.com/book/show/60407403") {
		t.Errorf("links %v", b.Links)
	}
}

func TestGetBookFallsBackToLDJSON(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "6693")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Fantastic Mr. Fox" || b.PageCount != 96 || b.Language != "en" || b.ISBN != "9780140328721" ||
		len(b.Authors) != 1 || b.Authors[0].Name != "Roald Dahl" || len(b.CoverURLs) != 1 {
		t.Errorf("%+v", b)
	}
}

func TestMissingBookDataIsBlocked(t *testing.T) {
	// A page that contains the markers but not the wanted book is a changed layout, not an empty book.
	s := newServer(t)
	if _, err := provider(s).GetBook(context.Background(), "60407404"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("unknown book: %v", err)
	}
	s.detail = "consent.html"
	_, err := provider(s).GetBook(context.Background(), "60407403")
	var rl *metadata.RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter < time.Hour || !metadata.IsTemporary(err) || !strings.Contains(err.Error(), "Goodreads") {
		t.Errorf("sign-in page: %v", err)
	}
}

func TestSearchHTMLIsBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html><body>Are you a robot?</body></html>"))
	}))
	defer srv.Close()
	_, err := goodreads.New(metadatatest.Client("goodreads"), srv.URL).SearchBook(context.Background(), metadata.Query{Title: "x"})
	if err == nil || !metadata.IsTemporary(err) {
		t.Errorf("%v", err)
	}
}

func TestInvalidID(t *testing.T) {
	s := newServer(t)
	if _, err := provider(s).GetBook(context.Background(), "../x"); !errors.Is(err, metadata.ErrNotFound) {
		t.Error(err)
	}
	if len(s.reqs) != 0 {
		t.Errorf("%v", s.reqs)
	}
}
