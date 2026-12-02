package dnb_test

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
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/dnb"
)

// The fixtures are written by hand after the MARC 21 / SRU format of services.dnb.de, not captured
// live. They contain what the real records are known for: non-sorting marks, ISBD punctuation,
// relator codes in $4, 264 and 260 variants.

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
	mu      sync.Mutex
	queries []string
}

func (s *server) cqls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.queries)
}

func newServer(t *testing.T) *server {
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sru":
			q := r.URL.Query()
			if q.Get("operation") != "searchRetrieve" || q.Get("recordSchema") != "MARC21-xml" || q.Get("version") != "1.1" {
				t.Errorf("unexpected SRU parameters %v", q)
			}
			cql := q.Get("query")
			s.mu.Lock()
			s.queries = append(s.queries, cql)
			s.mu.Unlock()
			w.Header().Set("Content-Type", "text/xml")
			name := "empty.xml"
			switch {
			case cql == "num=9783608963762", cql == "idn=1176204537":
				name = "record_de.xml"
			case cql == "idn=1055555555":
				name = "record_part.xml"
			case strings.Contains(cql, "Hobbit"):
				name = "search_hobbit.xml"
			case strings.Contains(cql, "Syntax"):
				name = "diagnostic.xml"
			}
			_, _ = w.Write(fixture(t, name))
		case "/cover":
			switch r.URL.Query().Get("isbn") {
			case "9783608963762":
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(fixture(t, "cover.png"))
			case "9780261102217":
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write(fixture(t, "cover_missing.html"))
			default:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server) *dnb.Provider {
	return dnb.New(metadatatest.Client("dnb"), s.URL+"/sru", s.URL+"/cover")
}

func TestInfo(t *testing.T) {
	i := dnb.Info()
	if i.RequiresCredentials || !i.DefaultEnabled || !i.Supports(metadata.MediaBook) || !i.Capabilities.ISBNLookup || i.Capabilities.SeriesSearch {
		t.Fatalf("%+v", i)
	}
	if _, err := dnb.Factory().New(metadata.Env{Client: metadatatest.Client("x")}); err != nil {
		t.Fatal(err)
	}
}

func TestGetBookMapsMARC(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "1176204537")
	if err != nil {
		t.Fatal(err)
	}
	if b.ExternalID != "1176204537" || b.Title != "Der Hobbit" {
		t.Errorf("title %q", b.Title)
	}
	if !slices.Equal(b.AltTitles, []string{"Der Hobbit : oder Hin und zurück"}) {
		t.Errorf("alt titles %v", b.AltTitles)
	}
	wantAuthors := []metadata.Person{
		{Name: "J. R. R. Tolkien", Role: metadata.RoleAuthor},
		{Name: "Wolfgang Krege", Role: metadata.RoleTranslator},
		{Name: "Alan Lee", Role: metadata.RoleArtist},
	}
	if !slices.Equal(b.Authors, wantAuthors) {
		t.Errorf("authors %+v (readers and persons without a role are not credited)", b.Authors)
	}
	if b.Publisher != "Klett-Cotta" || b.ReleaseDate != "2019" || b.Year != 2019 {
		t.Errorf("publisher %q date %q", b.Publisher, b.ReleaseDate)
	}
	if b.ISBN != "9783608963762" || b.Language != "de" || b.PageCount != 336 {
		t.Errorf("isbn %q lang %q pages %d", b.ISBN, b.Language, b.PageCount)
	}
	// 830 wins over 490: "1" instead of "Band 1" gives the same number.
	if b.SeriesName != "Tolkien-Edition" || b.SeriesIndex == nil || *b.SeriesIndex != 1 {
		t.Errorf("series %q %v", b.SeriesName, b.SeriesIndex)
	}
	if want := "Bilbo Beutlin ist ein Hobbit.\n\nEr liebt Ruhe und Bequemlichkeit."; b.Summary != want {
		t.Errorf("summary %q", b.Summary)
	}
	if len(b.CoverURLs) != 1 || b.CoverURLs[0] != s.URL+"/cover?isbn=9783608963762" {
		t.Errorf("covers %v", b.CoverURLs)
	}
	if len(b.Links) != 1 || b.Links[0].URL != "https://d-nb.info/1176204537" {
		t.Errorf("links %v", b.Links)
	}
}

func TestGetBookPartTitle(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "1055555555")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Das Lied von Eis und Feuer. 1. Die Herren von Winterfell" {
		t.Errorf("title %q", b.Title)
	}
	// Only a 264 with second indicator 3 (manufacture) exists; it is better than nothing.
	if b.Publisher != "Penhaligon" || b.Year != 2010 || b.ISBN != "" || len(b.CoverURLs) != 0 {
		t.Errorf("%+v", b)
	}
	if len(b.Authors) != 1 || b.Authors[0].Name != "George R. R. Martin" {
		t.Errorf("authors %+v", b.Authors)
	}
}

func TestGetBookNotFound(t *testing.T) {
	s := newServer(t)
	if _, err := provider(s).GetBook(context.Background(), "1999999999"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("%v", err)
	}
	for _, id := range []string{"", `1" or tit=x`, "abc"} {
		if _, err := provider(s).GetBook(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	for _, q := range s.cqls() {
		if strings.Contains(q, "or tit") {
			t.Errorf("unchecked ID in query %q", q)
		}
	}
}

func TestCoverThatIsNotAnImageIsMissing(t *testing.T) {
	s := newServer(t)
	// The English record's ISBN: the cover service answers 200 with an HTML page.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sru" {
			_, _ = w.Write(fixture(t, "search_hobbit.xml"))
			return
		}
		s.Config.Handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	p := dnb.New(metadatatest.Client("dnb"), srv.URL+"/sru", srv.URL+"/cover")
	b, err := p.GetBook(context.Background(), "1002345678")
	if err != nil {
		t.Fatal(err)
	}
	if len(b.CoverURLs) != 0 {
		t.Errorf("covers %v", b.CoverURLs)
	}
	if b.Publisher != "HarperCollins" || b.ReleaseDate != "2012" || b.PageCount != 320 || b.Language != "en" || b.Title != "The Hobbit" {
		t.Errorf("%+v", b)
	}
}

func TestSearchByISBN(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "x", ISBN: "3608963766"})
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	c := got[0]
	if c.ExternalID != "1176204537" || c.Title != "Der Hobbit" || c.Year != 2019 || !slices.Equal(c.Authors, []string{"J. R. R. Tolkien"}) ||
		!slices.Equal(c.ISBNs, []string{"9783608963762"}) || c.CoverURL != s.URL+"/cover?isbn=9783608963762" ||
		c.URL != "https://d-nb.info/1176204537" || !strings.HasPrefix(c.Summary, "Bilbo") {
		t.Errorf("%+v", c)
	}
	if q := s.cqls(); len(q) != 1 || q[0] != "num=9783608963762" {
		t.Errorf("queries %v (ISBN-10 is converted to ISBN-13)", q)
	}
}

func TestSearchByTitleAndAuthorPrefersGerman(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: `Der "Hobbit"`, Authors: []string{"Tolkien"}})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].ExternalID != "1176204537" || got[1].ExternalID != "1002345678" {
		t.Errorf("order: %s then %s; the German record comes first", got[0].ExternalID, got[1].ExternalID)
	}
	if q := s.cqls(); len(q) != 1 || q[0] != `tit="Der Hobbit" and per="Tolkien"` {
		t.Errorf("queries %v", q)
	}
	// With another language the order of the library is kept.
	got, _ = provider(s).SearchBook(context.Background(), metadata.Query{Title: "Hobbit", Language: "en"})
	if len(got) != 2 || got[0].ExternalID != "1002345678" {
		t.Errorf("%+v", got)
	}
}

func TestSearchWithoutResultRetriesWithoutAuthor(t *testing.T) {
	s := newServer(t)
	// "Hobbit" also appears in the query that has the author; make that one empty.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Query().Get("query"), "per=") {
			_, _ = w.Write(fixture(t, "empty.xml"))
			return
		}
		s.Config.Handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	p := dnb.New(metadatatest.Client("dnb"), srv.URL+"/sru", srv.URL+"/cover")
	got, err := p.SearchBook(context.Background(), metadata.Query{Title: "Hobbit", Authors: []string{"Nobody"}})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestSearchNothing(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "Unbekannt"})
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := provider(s).SearchBook(context.Background(), metadata.Query{}); err != nil || got != nil {
		t.Fatalf("%v %v", got, err)
	}
}

func TestSRUErrorsAndBrokenAnswers(t *testing.T) {
	s := newServer(t)
	_, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "Syntax"})
	if err == nil || metadata.IsTemporary(err) || !strings.Contains(err.Error(), "Query syntax error") {
		t.Errorf("diagnostic: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html><body>")) }))
	defer srv.Close()
	p := dnb.New(metadatatest.Client("dnb"), srv.URL, srv.URL)
	if _, err := p.SearchBook(context.Background(), metadata.Query{Title: "x"}); err == nil {
		t.Error("broken XML must fail")
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", http.StatusBadGateway) }))
	defer down.Close()
	p = dnb.New(metadatatest.Client("dnb"), down.URL, down.URL)
	if _, err := p.GetBook(context.Background(), "1176204537"); !metadata.IsTemporary(err) {
		t.Errorf("%v", err)
	}
	if _, err := p.SearchSeries(context.Background(), metadata.Query{}); !errors.Is(err, metadata.ErrUnsupported) {
		t.Errorf("%v", err)
	}
}
