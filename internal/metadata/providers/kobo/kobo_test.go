package kobo_test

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
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/kobo"
)

// The fixtures reproduce the structure of the kobo.com/de/de pages captured in a desktop browser on
// 2026-12-02 (see docs/metadata.md): the data-testid attributes, trimmed, with the sample texts of
// the capture. The English page is written after the same markup; its date format is a guess.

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
	langs  []string
	detail string
}

func newServer(t *testing.T) *server {
	s := &server{detail: "book-de.html"}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL.RequestURI())
		s.langs = append(s.langs, r.Header.Get("Accept-Language"))
		s.mu.Unlock()
		if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		switch {
		case r.URL.Path == "/de/de/search":
			_, _ = w.Write(fixture(t, "search-de.html"))
		case r.URL.Path == "/de/de/ebook/harry-potter-und-der-stein-der-weisen-1":
			_, _ = w.Write(fixture(t, s.detail))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server) *kobo.Provider {
	return kobo.New(metadatatest.Client("kobo"), s.URL+"/de/de", "de/de")
}

func TestInfo(t *testing.T) {
	i := kobo.Info()
	f := i.SettingFields
	if !i.Scraper || i.DefaultEnabled || i.Capabilities.ISBNLookup || len(f) != 1 || f[0].Name != "store" || f[0].Default != "us/en" || !f[0].Valid("de/de") || f[0].Valid("xx/yy") || i.Rate.PerSecond > 0.34 {
		t.Fatalf("%+v", i)
	}
}

func TestSearch(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "Harry Potter und der Stein der Weisen", Authors: []string{"J.K. Rowling"}, ISBN: "9783551551672"})
	if err != nil {
		t.Fatal(err)
	}
	// Duplicates and the audiobook link are left out; study guides stay for the matcher to score down.
	if len(got) != 3 {
		t.Fatalf("%d candidates: %+v", len(got), got)
	}
	c := got[0]
	if c.ExternalID != "harry-potter-und-der-stein-der-weisen-1" || c.Title != "Harry Potter und der Stein der Weisen" ||
		c.URL != s.URL+"/de/de/ebook/harry-potter-und-der-stein-der-weisen-1" || len(c.ISBNs) != 0 {
		t.Errorf("%+v", c)
	}
	if got[1].ExternalID != "harry-potter-und-der-stein-der-weisen-lekturehilfe" {
		t.Errorf("%+v", got[1])
	}
	if !strings.HasPrefix(s.reqs[0], "/de/de/search?query=Harry+Potter+und+der+Stein+der+Weisen+J.K.+Rowling") || !strings.HasPrefix(s.langs[0], "de-DE") {
		t.Errorf("%v %v", s.reqs, s.langs)
	}
	if got, err := provider(s).SearchBook(context.Background(), metadata.Query{ISBN: "9783551551672"}); err != nil || got != nil {
		t.Errorf("ISBN only: %v %v", got, err)
	}
}

func TestGetBookGerman(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "harry-potter-und-der-stein-der-weisen-1")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Harry Potter und der Stein der Weisen" || b.SeriesName != "Harry Potter" || b.SeriesIndex == nil || *b.SeriesIndex != 1 {
		t.Errorf("title/series %q %q %v", b.Title, b.SeriesName, b.SeriesIndex)
	}
	want := []metadata.Person{{Name: "J.K. Rowling", Role: "author"}, {Name: "Klaus Fritz", Role: "author"}}
	if !slices.Equal(b.Authors, want) {
		t.Errorf("authors %+v", b.Authors)
	}
	if b.Summary != "Bis zu seinem elften Geburtstag glaubt Harry Potter, er sei ein ganz normaler Junge.\n\nDoch dann ändert sich alles." {
		t.Errorf("summary %q", b.Summary)
	}
	if !slices.Equal(b.CoverURLs, []string{"https://cdn.kobo.com/book-images/077a592f-3081-4662-91a8-e7483c64dda8/1650/2200/100/False/harry-potter-und-der-stein-der-weisen-1.jpg"}) {
		t.Errorf("cover %v", b.CoverURLs)
	}
	if !slices.Equal(b.Genres, []string{"Fantasy", "Kinder- & Jugendbücher"}) {
		t.Errorf("genres %v", b.Genres)
	}
	if b.PageCount != 335 || b.Language != "de" || b.Publisher != "Pottermore Publishing" || b.ReleaseDate != "2015-12-08" || b.Year != 2015 {
		t.Errorf("details %+v pages=%d", b.Common, b.PageCount)
	}
	if b.ISBN != "" {
		t.Errorf("the e-book ISBN %q must not become the book's", b.ISBN)
	}
}

func TestGetBookEnglish(t *testing.T) {
	s := newServer(t)
	s.detail = "book-en.html"
	b, err := provider(s).GetBook(context.Background(), "harry-potter-und-der-stein-der-weisen-1")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Harry Potter and the Philosopher's Stone" || b.SeriesName != "Harry Potter" || b.SeriesIndex == nil || *b.SeriesIndex != 1 ||
		b.PageCount != 309 || b.Language != "en" || b.ReleaseDate != "2015-12-08" || b.Publisher != "Pottermore Publishing" ||
		len(b.Authors) != 1 || b.ISBN != "" || len(b.Genres) != 1 {
		t.Errorf("%+v pages=%d", b.Common, b.PageCount)
	}
}

func TestBlockedPage(t *testing.T) {
	s := newServer(t)
	s.detail = "blocked.html"
	_, err := provider(s).GetBook(context.Background(), "harry-potter-und-der-stein-der-weisen-1")
	var rl *metadata.RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter < time.Hour || !metadata.IsTemporary(err) || !strings.Contains(err.Error(), "Kobo") {
		t.Errorf("%v", err)
	}
	// Forbidden pauses the provider instead of failing again and again.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	_, err = kobo.New(metadatatest.Client("kobo"), srv.URL, "us/en").GetBook(context.Background(), "x-y")
	if !errors.As(err, &rl) {
		t.Errorf("403: %v", err)
	}
}

func TestNotFound(t *testing.T) {
	s := newServer(t)
	if _, err := provider(s).GetBook(context.Background(), "missing-book"); !errors.Is(err, metadata.ErrNotFound) {
		t.Error(err)
	}
	if _, err := provider(s).GetBook(context.Background(), "../x"); !errors.Is(err, metadata.ErrNotFound) {
		t.Error(err)
	}
}
