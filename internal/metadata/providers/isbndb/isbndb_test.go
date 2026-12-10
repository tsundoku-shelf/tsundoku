package isbndb_test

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

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/isbndb"
)

// The fixtures are written by hand after the response format in the ISBNdb API documentation, not
// captured live (a paid key is needed).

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
	reqs []string
}

func (s *server) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.reqs)
}

func newServer(t *testing.T) *server {
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL.RequestURI())
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "good-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write(fixture(t, "unauthorized.json"))
			return
		}
		switch r.URL.EscapedPath() {
		case "/book/9780261102217":
			_, _ = w.Write(fixture(t, "book.json"))
		case "/book/9783608939842":
			_, _ = w.Write(fixture(t, "book_minimal.json"))
		case "/books/The%20Hobbit":
			_, _ = w.Write(fixture(t, "search.json"))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write(fixture(t, "not_found.json"))
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server, key string) *isbndb.Provider {
	return isbndb.New(metadatatest.Client("isbndb"), key, s.URL)
}

func TestInfo(t *testing.T) {
	i := isbndb.Info()
	if !i.RequiresCredentials || !i.Paid || i.DefaultEnabled || i.KeyURL == "" || i.Rate.PerSecond > 1 || !i.Supports(metadata.MediaBook) {
		t.Fatalf("%+v", i)
	}
	if _, err := isbndb.Factory().New(metadata.Env{Client: metadatatest.Client("x"), Credentials: "  "}); err == nil {
		t.Error("a provider without a key must not start")
	}
	if _, err := isbndb.Factory().New(metadata.Env{Client: metadatatest.Client("x"), Credentials: "k"}); err != nil {
		t.Error(err)
	}
}

func TestGetBook(t *testing.T) {
	s := newServer(t)
	b, err := provider(s, " good-key ").GetBook(context.Background(), "0261102214")
	if err != nil {
		t.Fatal(err)
	}
	if b.ExternalID != "9780261102217" || b.ISBN != "9780261102217" || b.Title != "The Hobbit" || b.Publisher != "HarperCollins Publishers" ||
		b.ReleaseDate != "1997-07-21" || b.Year != 1997 || b.Language != "en" || b.PageCount != 320 {
		t.Errorf("%+v", b)
	}
	if !slices.Equal(b.AltTitles, []string{"The Hobbit: or There and Back Again"}) {
		t.Errorf("alt titles %v", b.AltTitles)
	}
	want := []metadata.Person{{Name: "J. R. R. Tolkien", Role: metadata.RoleAuthor}, {Name: "Alan Lee", Role: metadata.RoleAuthor}}
	if !slices.Equal(b.Authors, want) {
		t.Errorf("authors %+v", b.Authors)
	}
	if b.Summary != "Bilbo Baggins is a hobbit.\n\nHe goes on an adventure." || !slices.Equal(b.Genres, []string{"Fantasy", "Fiction", "Juvenile"}) {
		t.Errorf("summary %q genres %v", b.Summary, b.Genres)
	}
	if len(b.CoverURLs) != 2 || !strings.HasSuffix(b.CoverURLs[0], "_original.jpg") {
		t.Errorf("covers %v", b.CoverURLs)
	}
	if reqs := s.requests(); len(reqs) != 1 || reqs[0] != "/book/9780261102217" {
		t.Errorf("requests %v (the ISBN-10 is sent as ISBN-13)", reqs)
	}
}

func TestGetBookMinimal(t *testing.T) {
	s := newServer(t)
	b, err := provider(s, "good-key").GetBook(context.Background(), "9783608939842")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Sparse Book: A Tale" || len(b.AltTitles) != 0 || b.ISBN != "9783608939842" || b.Language != "de" || b.ReleaseDate != "2012" ||
		b.Summary != "Short overview." || len(b.Authors) != 0 || len(b.CoverURLs) != 0 {
		t.Errorf("%+v", b)
	}
}

func TestGetBookNotFound(t *testing.T) {
	s := newServer(t)
	if _, err := provider(s, "good-key").GetBook(context.Background(), "9780000000002"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("%v", err)
	}
	n := len(s.requests())
	for _, id := range []string{"", "not an isbn", "../x"} {
		if _, err := provider(s, "good-key").GetBook(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if len(s.requests()) != n {
		t.Error("invalid IDs must not reach the API")
	}
}

func TestSearchByISBN(t *testing.T) {
	s := newServer(t)
	got, err := provider(s, "good-key").SearchBook(context.Background(), metadata.Query{Title: "x", ISBN: "9780261102217"})
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	c := got[0]
	if c.ExternalID != "9780261102217" || c.Title != "The Hobbit" || c.Year != 1997 || !slices.Equal(c.Authors, []string{"J. R. R. Tolkien", "Alan Lee"}) ||
		!slices.Equal(c.ISBNs, []string{"9780261102217"}) || !strings.HasPrefix(c.Summary, "Bilbo Baggins") {
		t.Errorf("%+v", c)
	}
}

func TestSearchByTitle(t *testing.T) {
	s := newServer(t)
	got, err := provider(s, "good-key").SearchBook(context.Background(), metadata.Query{Title: "The Hobbit", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ExternalID != "9780261102217" || got[1].Year != 2012 || got[1].ExternalID != "9780618968633" {
		t.Fatalf("%+v", got)
	}
	reqs := s.requests()
	if len(reqs) != 1 || !strings.HasPrefix(reqs[0], "/books/The%20Hobbit?") || !strings.Contains(reqs[0], "column=title") ||
		!strings.Contains(reqs[0], "language=en") || !strings.Contains(reqs[0], "pageSize=10") {
		t.Errorf("requests %v", reqs)
	}
}

func TestSearchUnknownISBNFallsBackToTitleAndNoResults(t *testing.T) {
	s := newServer(t)
	got, err := provider(s, "good-key").SearchBook(context.Background(), metadata.Query{Title: "The Hobbit", ISBN: "9780000000002"})
	if err != nil || len(got) != 2 || len(s.requests()) != 2 {
		t.Fatalf("%v %v %v", got, err, s.requests())
	}
	got, err = provider(s, "good-key").SearchBook(context.Background(), metadata.Query{Title: "Nothing/at all?"})
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
	if reqs := s.requests(); !strings.HasPrefix(reqs[len(reqs)-1], "/books/Nothing%2Fat%20all%3F?") {
		t.Errorf("the title must be escaped in the path: %v", reqs)
	}
	if got, err := provider(s, "good-key").SearchBook(context.Background(), metadata.Query{}); err != nil || got != nil {
		t.Errorf("%v %v", got, err)
	}
}

func TestBadKey(t *testing.T) {
	s := newServer(t)
	n := len(s.requests())
	_, err := provider(s, "wrong-key").SearchBook(context.Background(), metadata.Query{Title: "The Hobbit"})
	if !metadata.IsAuthError(err) || metadata.IsTemporary(err) {
		t.Fatalf("%v", err)
	}
	if strings.Contains(err.Error(), "wrong-key") {
		t.Errorf("error leaks the key: %v", err)
	}
	if len(s.requests()) != n+1 {
		t.Error("401 must not be retried")
	}
}

func TestRateLimitAndUnsupported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "slow down", http.StatusTooManyRequests) }))
	defer srv.Close()
	p := isbndb.New(metadatatest.Client("isbndb"), "k", srv.URL)
	if _, err := p.GetBook(context.Background(), "9780261102217"); !metadata.IsTemporary(err) {
		t.Errorf("%v", err)
	}
	if _, err := p.SearchSeries(context.Background(), metadata.Query{}); !errors.Is(err, metadata.ErrUnsupported) {
		t.Error(err)
	}
	if _, err := p.GetSeries(context.Background(), "x"); !errors.Is(err, metadata.ErrUnsupported) {
		t.Error(err)
	}
}
