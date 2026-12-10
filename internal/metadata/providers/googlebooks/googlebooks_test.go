package googlebooks_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/googlebooks"
)

// The volume fixtures are written by hand after the documented volume resource. The daily-quota
// answer (quota_day.json) has the shape of a real anonymous request made on 2026-12-02.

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
	mu   sync.Mutex
	reqs []url.Values
}

func (s *server) requests() []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.reqs)
}

func newServer(t *testing.T) *server {
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL.Query())
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		q := r.URL.Query()
		if q.Get("key") == "bad" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write(fixture(t, "key_invalid.json"))
			return
		}
		switch {
		case r.URL.Path == "/volumes" && strings.Contains(q.Get("q"), "nothing"):
			_, _ = w.Write(fixture(t, "empty.json"))
		case r.URL.Path == "/volumes":
			_, _ = w.Write(fixture(t, "search_hobbit.json"))
		case r.URL.Path == "/volumes/pD6arNyKyi8C":
			_, _ = w.Write(fixture(t, "volume.json"))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write(fixture(t, "not_found.json"))
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func TestInfo(t *testing.T) {
	i := googlebooks.Info()
	if i.RequiresCredentials || i.DefaultEnabled || i.KeyURL == "" || i.Paid || !i.Supports(metadata.MediaBook) {
		t.Fatalf("%+v", i)
	}
	if _, err := googlebooks.Factory().New(metadata.Env{Client: metadatatest.Client("x"), Credentials: "k"}); err != nil {
		t.Fatal(err)
	}
}

func TestSearchByTitle(t *testing.T) {
	s := newServer(t)
	p := googlebooks.New(metadatatest.Client("googlebooks"), "", s.URL)
	got, err := p.SearchBook(context.Background(), metadata.Query{Title: `Der "Hobbit"`, Authors: []string{"Tolkien"}, Language: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d candidates: %+v", len(got), got)
	}
	c := got[0]
	if c.ExternalID != "pD6arNyKyi8C" || c.Title != "Der Hobbit" || c.Year != 2012 || !slices.Equal(c.Authors, []string{"J. R. R. Tolkien"}) {
		t.Errorf("%+v", c)
	}
	if !slices.Equal(c.ISBNs, []string{"9783608939842"}) {
		t.Errorf("ISBNs %v (ISBN-10 and ISBN-13 of one book collapse)", c.ISBNs)
	}
	if want := "https://books.google.com/books/content?id=pD6arNyKyi8C&img=1&printsec=frontcover&source=gbs_api&zoom=0"; c.CoverURL != want {
		t.Errorf("cover %q", c.CoverURL)
	}
	if !strings.HasPrefix(c.Summary, "Bilbo Beutlin ist ein Hobbit, der Ruhe") || strings.ContainsAny(c.Summary, "<>") || strings.Contains(c.Summary, "&amp;") {
		t.Errorf("summary %q", c.Summary)
	}
	if c.URL != "https://books.google.com/books/about/Der_Hobbit.html?hl=&id=pD6arNyKyi8C" || got[1].URL != "https://books.google.com/books?id=hFfhrCOd3zIC&dq=intitle:hobbit&source=gbs_api" {
		t.Errorf("urls %q %q", c.URL, got[1].URL)
	}
	q := s.requests()[0]
	if q.Get("q") != `intitle:"Der Hobbit" inauthor:"Tolkien"` || q.Get("langRestrict") != "de" || q.Get("printType") != "books" ||
		q.Get("fields") == "" || q.Get("maxResults") != "10" || q.Has("key") {
		t.Errorf("query %v", q)
	}
}

func TestSearchByISBN(t *testing.T) {
	s := newServer(t)
	p := googlebooks.New(metadatatest.Client("googlebooks"), "", s.URL)
	if _, err := p.SearchBook(context.Background(), metadata.Query{Title: "x", ISBN: "9783608939842", Language: "de"}); err != nil {
		t.Fatal(err)
	}
	q := s.requests()[0]
	if q.Get("q") != "isbn:9783608939842" || q.Has("langRestrict") {
		t.Errorf("query %v (an ISBN is exact; no language restriction)", q)
	}
}

func TestSearchNothing(t *testing.T) {
	s := newServer(t)
	p := googlebooks.New(metadatatest.Client("googlebooks"), "", s.URL)
	got, err := p.SearchBook(context.Background(), metadata.Query{Title: "nothing"})
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := p.SearchBook(context.Background(), metadata.Query{}); err != nil || got != nil || len(s.requests()) != 1 {
		t.Fatalf("empty query must not call the API: %v %v", got, err)
	}
}

func TestGetBook(t *testing.T) {
	s := newServer(t)
	p := googlebooks.New(metadatatest.Client("googlebooks"), "", s.URL)
	b, err := p.GetBook(context.Background(), "pD6arNyKyi8C")
	if err != nil {
		t.Fatal(err)
	}
	if b.ExternalID != "pD6arNyKyi8C" || b.Title != "Der Hobbit" || b.Publisher != "Klett-Cotta" || b.ReleaseDate != "2012-03" || b.Year != 2012 ||
		b.PageCount != 336 || b.Language != "de" || b.ISBN != "9783608939842" {
		t.Errorf("%+v", b)
	}
	if !slices.Equal(b.AltTitles, []string{"Der Hobbit: oder Hin und zurück"}) {
		t.Errorf("alt titles %v", b.AltTitles)
	}
	if len(b.Authors) != 1 || b.Authors[0] != (metadata.Person{Name: "J. R. R. Tolkien", Role: metadata.RoleAuthor}) {
		t.Errorf("authors %+v", b.Authors)
	}
	if !slices.Equal(b.Genres, []string{"Fiction", "Fantasy", "Epic"}) {
		t.Errorf("genres %v", b.Genres)
	}
	if want := "Bilbo Beutlin ist ein Hobbit.\n\nEr liebt Ruhe.\n\n- Karte\n- Nachwort"; b.Summary != want {
		t.Errorf("summary %q", b.Summary)
	}
	// https, no page curl, the largest zoom; all sizes of the same image collapse into one URL.
	if want := "https://books.google.com/books/content?id=pD6arNyKyi8C&img=1&printsec=frontcover&source=gbs_api&zoom=0"; len(b.CoverURLs) != 1 || b.CoverURLs[0] != want {
		t.Errorf("covers %v", b.CoverURLs)
	}
	if len(b.Links) != 1 || !strings.HasPrefix(b.Links[0].URL, "https://books.google.com/books?id=pD6arNyKyi8C") {
		t.Errorf("links %v", b.Links)
	}
}

func TestGetBookNotFound(t *testing.T) {
	s := newServer(t)
	p := googlebooks.New(metadatatest.Client("googlebooks"), "", s.URL)
	for _, id := range []string{"nonexistent1", "", "a/../b", "id with space"} {
		if _, err := p.GetBook(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestKeyIsSentButNotLeaked(t *testing.T) {
	s := newServer(t)
	p := googlebooks.New(metadatatest.Client("googlebooks"), " secret-key ", s.URL)
	if _, err := p.GetBook(context.Background(), "pD6arNyKyi8C"); err != nil {
		t.Fatal(err)
	}
	if got := s.requests()[0].Get("key"); got != "secret-key" {
		t.Errorf("key %q", got)
	}

	// A rejected key is an authorization error with the key removed from the message.
	p = googlebooks.New(metadatatest.Client("googlebooks"), "bad", s.URL)
	_, err := p.GetBook(context.Background(), "pD6arNyKyi8C")
	if !metadata.IsAuthError(err) || metadata.IsTemporary(err) {
		t.Fatalf("%v", err)
	}
	if strings.Contains(err.Error(), "key=") {
		t.Errorf("error leaks the key: %v", err)
	}
	if _, err := p.SearchBook(context.Background(), metadata.Query{Title: "x"}); !metadata.IsAuthError(err) {
		t.Errorf("search: %v", err)
	}
}

func TestForbiddenAndErrors(t *testing.T) {
	for status, check := range map[int]func(error) bool{
		http.StatusForbidden:          metadata.IsAuthError,
		http.StatusServiceUnavailable: metadata.IsTemporary,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", status) }))
		p := googlebooks.New(metadatatest.Client("googlebooks"), "k", srv.URL)
		if _, err := p.SearchBook(context.Background(), metadata.Query{Title: "x"}); !check(err) {
			t.Errorf("status %d: %v", status, err)
		}
		srv.Close()
	}
	p := googlebooks.New(metadatatest.Client("googlebooks"), "", "http://127.0.0.1:1")
	if _, err := p.SearchSeries(context.Background(), metadata.Query{}); !errors.Is(err, metadata.ErrUnsupported) {
		t.Error(err)
	}
	if _, err := p.GetSeries(context.Background(), "x"); !errors.Is(err, metadata.ErrUnsupported) {
		t.Error(err)
	}
}

func TestCacheKeyIgnoresKey(t *testing.T) {
	a := metadata.CacheKey("GET", "https://x/volumes?q=a&key=one", nil, []string{"key"}, "")
	b := metadata.CacheKey("GET", "https://x/volumes?q=a&key=two", nil, []string{"key"}, "")
	if a != b {
		t.Error("the key must not be part of the cache key")
	}
}

func TestQuotaPerDayPausesForHours(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write(fixture(t, "quota_day.json"))
	}))
	defer srv.Close()
	// The factory installs the classifier on the shared client.
	c := metadatatest.Client("googlebooks")
	c.MaxRetries = 3
	if _, err := googlebooks.Factory().New(metadata.Env{Client: c}); err != nil {
		t.Fatal(err)
	}
	p := googlebooks.New(c, "", srv.URL)
	_, err := p.SearchBook(context.Background(), metadata.Query{Title: "x"})
	var rl *metadata.RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter < time.Hour || rl.RetryAfter > 25*time.Hour {
		t.Fatalf("want a long rate limit, got %v", err)
	}
	if hits != 1 {
		t.Errorf("%d requests: no retries within minutes", hits)
	}
	// Later requests do not reach the server either.
	if _, err := p.GetBook(context.Background(), "pD6arNyKyi8C"); !errors.As(err, &rl) || hits != 1 {
		t.Errorf("%v, %d requests", err, hits)
	}
	if !metadata.IsTemporary(err) {
		t.Error("the quota is a temporary condition")
	}
}

func TestClassifyError(t *testing.T) {
	now := time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC) // 12:00 Pacific
	body := fixture(t, "quota_day.json")
	d := googlebooks.ClassifyError(429, body, now)
	if d != 12*time.Hour+5*time.Minute {
		t.Errorf("until the next Pacific midnight: %v", d)
	}
	// Just before the reset it is still an hour at least.
	if d := googlebooks.ClassifyError(429, body, time.Date(2026, 12, 3, 7, 58, 0, 0, time.UTC)); d != time.Hour {
		t.Errorf("%v", d)
	}
	if googlebooks.ClassifyError(429, []byte(`{"error":{"message":"Rate Limit Exceeded: Queries per minute"}}`), now) != 0 ||
		googlebooks.ClassifyError(500, body, now) != 0 {
		t.Error("only the daily quota is special")
	}
}
