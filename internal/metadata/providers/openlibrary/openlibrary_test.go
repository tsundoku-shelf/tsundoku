package openlibrary_test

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

	"github.com/Jeansy91/tsundoku/internal/metadata"
	"github.com/Jeansy91/tsundoku/internal/metadata/metadatatest"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/openlibrary"
)

// fixtures are written after the documented responses of openlibrary.org (not captured live).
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
	serve := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(fixture(t, name))
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/search.json", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("title") == "Nothing" || r.URL.Query().Get("author") == "Unknown" {
			_, _ = w.Write([]byte(`{"numFound":0,"docs":[]}`))
			return
		}
		serve("search_hobbit.json")(w, r)
	})
	mux.HandleFunc("/isbn/9780261102217.json", serve("isbn_edition.json"))
	mux.HandleFunc("/books/OL7353617M.json", serve("isbn_edition.json"))
	mux.HandleFunc("/books/OL26331930M.json", serve("edition_de.json"))
	mux.HandleFunc("/works/OL262758W.json", serve("work.json"))
	mux.HandleFunc("/authors/OL26320A.json", serve("author.json"))
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL.RequestURI())
		s.mu.Unlock()
		if r.Header.Get("User-Agent") == "" {
			t.Error("request without User-Agent")
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server) *openlibrary.Provider {
	return openlibrary.New(metadatatest.Client("openlibrary"), s.URL, s.URL+"/covers")
}

func TestInfo(t *testing.T) {
	i := openlibrary.Info()
	if i.RequiresCredentials || !i.DefaultEnabled || !i.Supports(metadata.MediaBook) || i.Supports(metadata.MediaManga) {
		t.Fatalf("%+v", i)
	}
	if i.Rate.PerSecond > 1 {
		t.Fatalf("rate %+v", i.Rate)
	}
	p := openlibrary.Factory()
	if _, err := p.New(metadata.Env{Client: metadatatest.Client("x")}); err != nil {
		t.Fatal(err)
	}
}

func TestSearchByTitle(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "The Hobbit", Authors: []string{"Tolkien"}, Language: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d candidates (the one without a title is dropped): %+v", len(got), got)
	}
	c := got[0]
	if c.ExternalID != "OL26331930M" || c.Title != "The Hobbit" || c.Year != 1937 || c.Authors[0] != "J.R.R. Tolkien" ||
		c.URL != s.URL+"/works/OL262758W" || c.CoverURL != s.URL+"/covers/b/id/8406786-L.jpg?default=false" {
		t.Errorf("%+v", c)
	}
	if !slices.Equal(c.ISBNs, []string{"9780261102217"}) {
		t.Errorf("ISBNs %v: valid, unique ISBN-13 expected", c.ISBNs)
	}
	if got[1].ExternalID != "OL999M" || len(got[1].Authors) != 2 {
		t.Errorf("%+v", got[1])
	}
	reqs := s.requests()
	if len(reqs) != 1 || !strings.Contains(reqs[0], "fields=") || !strings.Contains(reqs[0], "lang=de") ||
		!strings.Contains(reqs[0], "author=Tolkien") || !strings.Contains(reqs[0], "title=The+Hobbit") {
		t.Errorf("request %v", reqs)
	}
}

func TestSearchRetriesWithoutAuthor(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "The Hobbit", Authors: []string{"Unknown"}})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if reqs := s.requests(); len(reqs) != 2 || strings.Contains(reqs[1], "author=") {
		t.Errorf("requests %v", reqs)
	}
}

func TestSearchNothing(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "Nothing"})
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := provider(s).SearchBook(context.Background(), metadata.Query{}); err != nil || got != nil {
		t.Fatalf("empty query: %v %v", got, err)
	}
}

func TestSearchByISBN(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "ignored", ISBN: "9780261102217"})
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	c := got[0]
	if c.ExternalID != "OL7353617M" || c.Title != "The Hobbit" || c.Year != 1997 || c.ISBNs[0] != "9780261102217" ||
		c.CoverURL != s.URL+"/covers/b/id/8406786-L.jpg?default=false" {
		t.Errorf("%+v", c)
	}
	if reqs := s.requests(); len(reqs) != 1 || reqs[0] != "/isbn/9780261102217.json" {
		t.Errorf("requests %v", reqs)
	}
}

func TestSearchUnknownISBNFallsBackToTitle(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "The Hobbit", ISBN: "9783608939842"})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if reqs := s.requests(); len(reqs) != 2 || !strings.HasPrefix(reqs[0], "/isbn/") || !strings.HasPrefix(reqs[1], "/search.json") {
		t.Errorf("requests %v", reqs)
	}
}

func TestGetBookEdition(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "OL7353617M")
	if err != nil {
		t.Fatal(err)
	}
	if b.ExternalID != "OL7353617M" || b.Title != "The Hobbit" || b.Publisher != "HarperCollins Publishers" ||
		b.ReleaseDate != "1997-07-21" || b.Year != 1997 || b.Language != "en" || b.PageCount != 320 || b.ISBN != "9780261102217" {
		t.Errorf("%+v", b)
	}
	if want := "Bilbo Baggins is a hobbit.\n\nHe goes on an adventure."; b.Summary != want {
		t.Errorf("summary %q", b.Summary)
	}
	if b.SeriesName != "The Lord of the Rings" || b.SeriesIndex == nil || *b.SeriesIndex != 0 {
		t.Errorf("series %q %v", b.SeriesName, b.SeriesIndex)
	}
	if len(b.Authors) != 1 || b.Authors[0] != (metadata.Person{Name: "J.R.R. Tolkien", Role: metadata.RoleAuthor}) {
		t.Errorf("authors %+v", b.Authors)
	}
	if !slices.Equal(b.Genres, []string{"Fantasy fiction", "Hobbits", "Middle Earth (Imaginary place)", "Dragons"}) {
		t.Errorf("genres %v", b.Genres)
	}
	wantCovers := []string{s.URL + "/covers/b/id/8406786-L.jpg?default=false", s.URL + "/covers/b/id/12345-L.jpg?default=false"}
	if !slices.Equal(b.CoverURLs, wantCovers) {
		t.Errorf("covers %v", b.CoverURLs)
	}
	if !slices.Equal(b.AltTitles, []string{"The Hobbit: or There and Back Again", "The Hobbit, or There and Back Again", "Der kleine Hobbit"}) {
		t.Errorf("alt titles %v", b.AltTitles)
	}
	if b.ExternalIDs["goodreads"] != "5907" || len(b.Links) != 1 || b.Links[0].URL != s.URL+"/books/OL7353617M" {
		t.Errorf("%v %v", b.ExternalIDs, b.Links)
	}
}

func TestGetBookGermanEditionWithoutCover(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "OL26331930M")
	if err != nil {
		t.Fatal(err)
	}
	if b.Language != "de" || b.Publisher != "Klett-Cotta" || b.ReleaseDate != "2012" || b.ISBN != "9783608939842" {
		t.Errorf("%+v", b)
	}
	// "Fahrenheit 451" has no separator: it is a name without a number.
	if b.SeriesName != "Fahrenheit 451" || b.SeriesIndex != nil {
		t.Errorf("series %q %v", b.SeriesName, b.SeriesIndex)
	}
	// Edition without authors: those of the work; its description is used too.
	if len(b.Authors) != 1 || !strings.HasPrefix(b.Summary, "Work description") {
		t.Errorf("%+v %q", b.Authors, b.Summary)
	}
	// The work's cover comes first because the edition has none.
	if len(b.CoverURLs) != 1 || !strings.Contains(b.CoverURLs[0], "/12345-L.jpg?default=false") {
		t.Errorf("covers %v", b.CoverURLs)
	}
}

func TestGetBookWork(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "OL262758W")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "The Hobbit, or There and Back Again" || b.ReleaseDate != "1937" || b.ISBN != "" || len(b.Authors) != 1 {
		t.Errorf("%+v", b)
	}
}

func TestGetBookNotFound(t *testing.T) {
	s := newServer(t)
	for _, id := range []string{"OL1M", "OL1W", "../etc/passwd", "OL26320A", ""} {
		if _, err := provider(s).GetBook(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	for _, r := range s.requests() {
		if strings.Contains(r, "..") || strings.Contains(r, "OL26320A") {
			t.Errorf("invalid ID reached the server: %s", r)
		}
	}
}

func TestServerErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	p := openlibrary.New(metadatatest.Client("openlibrary"), srv.URL, srv.URL)
	if _, err := p.SearchBook(context.Background(), metadata.Query{Title: "x"}); !metadata.IsTemporary(err) {
		t.Errorf("5xx must be temporary: %v", err)
	}
	if _, err := p.SearchSeries(context.Background(), metadata.Query{Title: "x"}); !errors.Is(err, metadata.ErrUnsupported) {
		t.Errorf("%v", err)
	}
	if _, err := p.GetSeries(context.Background(), "x"); !errors.Is(err, metadata.ErrUnsupported) {
		t.Errorf("%v", err)
	}
}

func TestBrokenJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>")) }))
	defer srv.Close()
	p := openlibrary.New(metadatatest.Client("openlibrary"), srv.URL, srv.URL)
	if _, err := p.GetBook(context.Background(), "OL1M"); err == nil || errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("%v", err)
	}
}
