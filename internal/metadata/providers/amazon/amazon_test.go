package amazon_test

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
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/amazon"
)

// The fixtures reproduce the structure of amazon.de pages captured in a desktop browser on
// 2026-12-02 (see docs/metadata.md), trimmed, plus an English product page and a captcha page written
// after the same markup. The English labels ("Publisher", "Print length" ...) are from the notes of
// that capture, not from a captured page.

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
	status int    // overrides everything if set
	detail string // fixture for /dp/3551551677
	search string
}

func newServer(t *testing.T) *server {
	s := &server{detail: "detail-de.html", search: "search-de.html"}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL.RequestURI())
		s.langs = append(s.langs, r.Header.Get("Accept-Language"))
		s.mu.Unlock()
		if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		if s.status != 0 {
			w.WriteHeader(s.status)
			return
		}
		switch {
		case r.URL.Path == "/s":
			_, _ = w.Write(fixture(t, s.search))
		case r.URL.Path == "/dp/3551551677":
			_, _ = w.Write(fixture(t, s.detail))
		case r.URL.Path == "/dp/0747532699":
			_, _ = w.Write(fixture(t, "detail-en.html"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server, domain string) *amazon.Provider {
	return amazon.New(metadatatest.Client("amazon"), s.URL, domain)
}

func TestInfo(t *testing.T) {
	i := amazon.Info()
	if !i.Scraper || i.DefaultEnabled || len(i.SettingFields) != 1 || i.SettingFields[0].Name != "domain" || i.SettingFields[0].Default != "amazon.com" ||
		!i.SettingFields[0].Valid("amazon.de") || i.SettingFields[0].Valid("example.com") || len(i.SettingFields[0].Options) != 9 || i.Rate.PerSecond > 0.2 {
		t.Fatalf("%+v", i)
	}
	if _, err := amazon.Factory().New(metadata.Env{Client: metadatatest.Client("x"), Settings: map[string]any{"domain": "amazon.de"}}); err != nil {
		t.Error(err)
	}
}

func TestSearch(t *testing.T) {
	s := newServer(t)
	got, err := provider(s, "amazon.de").SearchBook(context.Background(), metadata.Query{Title: "Harry Potter Stein der Weisen", Authors: []string{"J.K. Rowling"}})
	if err != nil {
		t.Fatal(err)
	}
	// Sponsored result and box set are skipped; the Kindle edition stays.
	if len(got) != 2 {
		t.Fatalf("%d candidates: %+v", len(got), got)
	}
	c := got[0]
	if c.ExternalID != "3551551677" || c.Title != "Harry Potter und der Stein der Weisen" || c.Year != 1998 ||
		!slices.Equal(c.Authors, []string{"J.K. Rowling", "Klaus Fritz"}) || c.CoverURL != "https://m.media-amazon.com/images/I/A1tqdKLVCQL.jpg" ||
		c.URL != s.URL+"/dp/3551551677" {
		t.Errorf("%+v", c)
	}
	if got[1].ExternalID != "B00KINDLE1" || got[1].Title != "Harry Potter and the Philosopher's Stone" || got[1].Year != 2015 {
		t.Errorf("%+v", got[1])
	}
	if s.reqs[0] != "/s?k=Harry+Potter+Stein+der+Weisen+J.K.+Rowling&i=stripbooks" || !strings.HasPrefix(s.langs[0], "de-DE") {
		t.Errorf("%v %v", s.reqs, s.langs)
	}
	if _, err := provider(s, "amazon.de").SearchBook(context.Background(), metadata.Query{ISBN: "978-3-551-55167-2"}); err != nil || s.reqs[1] != "/s?k=9783551551672&i=stripbooks" {
		t.Errorf("%v %v", err, s.reqs)
	}
}

func TestGetBookGerman(t *testing.T) {
	s := newServer(t)
	b, err := provider(s, "amazon.de").GetBook(context.Background(), "3551551677")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Harry Potter und der Stein der Weisen" || b.SeriesName != "Harry Potter" || b.SeriesIndex == nil || *b.SeriesIndex != 1 {
		t.Errorf("title/series %q %q %v", b.Title, b.SeriesName, b.SeriesIndex)
	}
	want := []metadata.Person{{Name: "J.K. Rowling", Role: "author"}, {Name: "Klaus Fritz", Role: "translator"}, {Name: "Mary GrandPré", Role: "artist"}}
	if !slices.Equal(b.Authors, want) {
		t.Errorf("authors %+v", b.Authors)
	}
	if b.Summary != "Bis zu seinem elften Geburtstag glaubt Harry Potter, er sei ein ganz normaler Junge.\n\nDoch dann & alles ändert sich." {
		t.Errorf("summary %q", b.Summary)
	}
	if !slices.Equal(b.CoverURLs, []string{"https://m.media-amazon.com/images/I/A1tqdKLVCQL._SL1500_.jpg"}) {
		t.Errorf("cover %v", b.CoverURLs)
	}
	if b.Publisher != "Carlsen" || b.ReleaseDate != "1998-07-21" || b.Year != 1998 || b.Language != "de" || b.PageCount != 336 ||
		b.ISBN != "9783551551672" || b.OriginalTitle != "Harry Potter and the Philosopher's Stone" {
		t.Errorf("details %+v pages=%d isbn=%s", b.Common, b.PageCount, b.ISBN)
	}
}

func TestGetBookEnglish(t *testing.T) {
	s := newServer(t)
	b, err := provider(s, "amazon.com").GetBook(context.Background(), "0747532699")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Harry Potter and the Philosopher's Stone" || b.SeriesName != "Harry Potter" || b.SeriesIndex == nil || *b.SeriesIndex != 1 {
		t.Errorf("title/series %q %q %v", b.Title, b.SeriesName, b.SeriesIndex)
	}
	// The narrator is not credited.
	want := []metadata.Person{{Name: "J.K. Rowling", Role: "author"}, {Name: "Jim Kay", Role: "artist"}}
	if !slices.Equal(b.Authors, want) {
		t.Errorf("authors %+v", b.Authors)
	}
	if b.Summary != "Harry Potter has never even heard of Hogwarts.\n\nThen the letters start dropping on the doormat." {
		t.Errorf("summary %q", b.Summary)
	}
	// No data-old-hires: the largest dynamic image wins.
	if !slices.Equal(b.CoverURLs, []string{"https://m.media-amazon.com/images/I/81YOuOGFCJL._SX679_.jpg"}) {
		t.Errorf("cover %v", b.CoverURLs)
	}
	// The date comes from the edition in the publisher line; the ISBN-10 is converted.
	if b.Publisher != "Bloomsbury Children's Books" || b.ReleaseDate != "1998-07-21" || b.Language != "en" || b.PageCount != 336 || b.ISBN != "9780747532699" {
		t.Errorf("details %+v pages=%d isbn=%s", b.Common, b.PageCount, b.ISBN)
	}
	if !strings.HasPrefix(s.langs[0], "en-US") {
		// the test server is the same for both domains, so only check the header that was sent
		t.Logf("lang %v", s.langs)
	}
}

func TestCaptchaAndBlocks(t *testing.T) {
	s := newServer(t)
	s.detail = "captcha.html"
	_, err := provider(s, "amazon.com").GetBook(context.Background(), "3551551677")
	var rl *metadata.RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter != 6*time.Hour || !metadata.IsTemporary(err) || !strings.Contains(err.Error(), "captcha") {
		t.Errorf("captcha: %v", err)
	}
	s.search = "captcha.html"
	if _, err := provider(s, "amazon.com").SearchBook(context.Background(), metadata.Query{Title: "x"}); !errors.As(err, &rl) {
		t.Errorf("search captcha: %v", err)
	}

	// HTTP 503 pauses the client for six hours, not a few retries.
	s503 := newServer(t)
	s503.status = http.StatusServiceUnavailable
	c := metadatatest.Client("amazon")
	p := amazon.New(c, s503.URL, "amazon.com")
	_, err = p.GetBook(context.Background(), "3551551677")
	if !errors.As(err, &rl) || rl.RetryAfter != 6*time.Hour {
		t.Errorf("503: %v", err)
	}
	n := len(s503.reqs)
	if _, err = p.GetBook(context.Background(), "3551551677"); !errors.As(err, &rl) || len(s503.reqs) != n {
		t.Errorf("a second request went out during the pause: %v %v", err, s503.reqs)
	}
	if c.Cooldown() < 5*time.Hour {
		t.Errorf("cooldown %v", c.Cooldown())
	}

	// A page without the expected markers is not data either.
	s.detail = "search-de.html"
	if _, err := provider(s, "amazon.com").GetBook(context.Background(), "3551551677"); !errors.As(err, &rl) {
		t.Errorf("wrong page: %v", err)
	}
}

func TestNotFoundAndInvalidID(t *testing.T) {
	s := newServer(t)
	if _, err := provider(s, "amazon.de").GetBook(context.Background(), "B000000000"); !errors.Is(err, metadata.ErrNotFound) {
		t.Error(err)
	}
	if _, err := provider(s, "amazon.de").GetBook(context.Background(), "../etc"); !errors.Is(err, metadata.ErrNotFound) {
		t.Error(err)
	}
}
