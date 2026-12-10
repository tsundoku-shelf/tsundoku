package buecherserien_test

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
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/buecherserien"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/scrape"
)

// The fixtures follow the structure of buecherserien.de as captured in a browser on 2026-12-09 (see
// docs/metadata.md): the two WordPress search endpoints, an author page with series sections (<ol> volumes,
// <ul> extras) and a book page. Trimmed; the volume lists beyond Alcatraz are invented.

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
		if ua := r.Header.Get("User-Agent"); strings.Contains(ua, "Mozilla") {
			t.Errorf("User-Agent %q", ua)
		}
		search := r.URL.Query().Get("search")
		switch {
		case r.URL.Path == "/de/wp-json/wp/v2/search":
			if strings.Contains(search, "Alcatraz") && !strings.Contains(search, "gegen") {
				_, _ = w.Write(fixture(t, "search-books.json"))
			} else {
				_, _ = w.Write(fixture(t, "search-empty.json"))
			}
		case r.URL.Path == "/wp-json/wp/v2/search":
			if strings.Contains(search, "Sanderson") {
				_, _ = w.Write(fixture(t, "search-authors.json"))
			} else {
				_, _ = w.Write(fixture(t, "search-empty.json"))
			}
		case r.URL.Path == "/brandon-sanderson/":
			_, _ = w.Write(fixture(t, "author.html"))
		case r.URL.Path == "/de/brandon-sanderson-alcatraz-und-die-dunkle-bibliothek/":
			_, _ = w.Write(fixture(t, "book.html"))
		case r.URL.Path == "/de/brandon-sanderson-alcatraz-und-das-pergament-des-todes/",
			r.URL.Path == "/blocked/", r.URL.Path == "/de/blocked/":
			_, _ = w.Write(fixture(t, "blocked.html"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server) *buecherserien.Provider {
	return buecherserien.New(metadatatest.Client("buecherserien"), s.URL)
}

func TestInfo(t *testing.T) {
	i := buecherserien.Info()
	if !i.Scraper || i.DefaultEnabled || i.RequiresCredentials || !i.Supports(metadata.MediaBook) || i.Supports(metadata.MediaManga) ||
		!i.Capabilities.BookSearch || !i.Capabilities.SeriesSearch || i.Rate.PerSecond > 0.5 || i.Rate.Burst != 1 || i.Name != "Bücherserien.de" {
		t.Fatalf("%+v", i)
	}
}

func TestSearchSeriesThroughABook(t *testing.T) {
	s := newServer(t)
	// "Alcatraz" is no series name the site's search knows, but a book title word: the best book hit names
	// the author and the series. Four requests at most; here book search, book page, author page.
	got, err := provider(s).SearchSeries(context.Background(), metadata.Query{Title: "Alcatraz"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	c := got[0]
	if c.ExternalID != "brandon-sanderson#Alcatraz-Serie_in_der_richtigen_Reihenfolge" || c.Title != "Alcatraz-Serie" ||
		!slices.Equal(c.Authors, []string{"Brandon Sanderson"}) || c.SeriesCount != 4 || c.Year != 2007 ||
		c.URL != s.URL+"/brandon-sanderson/#Alcatraz-Serie_in_der_richtigen_Reihenfolge" || c.Status != "" {
		t.Errorf("%+v", c)
	}
	if r := s.requests(); len(r) != 3 || !strings.HasPrefix(r[0], "/de/wp-json/wp/v2/search?search=Alcatraz&per_page=10") ||
		r[1] != "/de/brandon-sanderson-alcatraz-und-die-dunkle-bibliothek/" || r[2] != "/brandon-sanderson/" {
		t.Errorf("%v", r)
	}
}

func TestSearchSeriesByAuthor(t *testing.T) {
	s := newServer(t)
	// The series name finds no book; the author is known: author search, author page.
	got, err := provider(s).SearchSeries(context.Background(), metadata.Query{Title: "Sturmlicht-Chroniken", Authors: []string{"Brandon Sanderson"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Die Sturmlicht-Chroniken" || got[0].SeriesCount != 3 || got[0].ExternalID != "brandon-sanderson#Die_Sturmlicht-Chroniken_in_der_richtigen_Reihenfolge" {
		t.Fatalf("%+v", got)
	}
	r := s.requests()
	if len(r) != 3 || !strings.HasPrefix(r[0], "/de/wp-json/") || !strings.HasPrefix(r[1], "/wp-json/wp/v2/search?search=Brandon+Sanderson") || r[2] != "/brandon-sanderson/" {
		t.Errorf("%v", r)
	}
	// Long title without a hit: the second try with the first words, so four requests.
	s2 := newServer(t)
	_, err = provider(s2).SearchSeries(context.Background(), metadata.Query{Title: "Die Sturmlicht Chroniken von Roshar im Detail", Authors: []string{"Brandon Sanderson"}})
	if err != nil || len(s2.requests()) != 4 {
		t.Errorf("%v %v", err, s2.requests())
	}
	// Alternative title in parentheses.
	got, err = provider(newServer(t)).SearchSeries(context.Background(), metadata.Query{Title: "Mistborn", Authors: []string{"Brandon Sanderson"}})
	if err != nil || len(got) != 1 || got[0].Title != "Die Nebelgeboren-Reihe" || !slices.Equal(got[0].AltTitles, []string{"Mistborn-Series"}) || got[0].SeriesCount != 3 {
		t.Errorf("%+v %v", got, err)
	}
	// No author and no book: nothing.
	got, err = provider(newServer(t)).SearchSeries(context.Background(), metadata.Query{Title: "Sturmlicht"})
	if err != nil || len(got) != 0 {
		t.Errorf("%+v %v", got, err)
	}
	// Series without numbered volumes are no candidates.
	got, err = provider(newServer(t)).SearchSeries(context.Background(), metadata.Query{Title: "Das Rad der Zeit", Authors: []string{"Brandon Sanderson"}})
	if err != nil || len(got) != 0 {
		t.Errorf("%+v %v", got, err)
	}
}

func TestGetSeries(t *testing.T) {
	s := newServer(t)
	m, err := provider(s).GetSeries(context.Background(), "brandon-sanderson#Alcatraz-Serie_in_der_richtigen_Reihenfolge")
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Alcatraz-Serie" || m.TotalVolumes != 4 || len(m.Volumes) != 4 || m.Status != "" || m.Year != 2007 ||
		len(m.Authors) != 1 || m.Authors[0].Name != "Brandon Sanderson" || m.Language != "de" {
		t.Fatalf("%+v", m)
	}
	v := m.Volumes[2]
	if v.Number != 3 || v.Title != "Alcatraz und die Ritter von Crystallia" || v.ReleaseDate != "2009" {
		t.Errorf("%+v", v)
	}
	if m.Volumes[1].Title != "Alcatraz und das Pergament des Todes" || m.Volumes[1].ReleaseDate != "2008" {
		t.Errorf("%+v", m.Volumes[1])
	}
	if m.SummaryKind != metadata.SummaryBlurb || !strings.HasPrefix(m.Summary, "Schon immer zieht Alcatraz Smedry") ||
		!slices.Equal(m.CoverURLs, []string{"https://www.buecherserien.de/de/wp-content/uploads/brandon-sanderson-alcatraz-1.jpg"}) {
		t.Errorf("%q %v", m.Summary, m.CoverURLs)
	}
	if len(s.requests()) != 2 {
		t.Errorf("%v", s.requests())
	}

	// The extras <ul> and the alternative title.
	m, err = provider(newServer(t)).GetSeries(context.Background(), "brandon-sanderson#Die_Nebelgeboren-Reihe_Mistborn-Series_in_der_richtigen_Reihenfolge")
	if err != nil || m.Title != "Die Nebelgeboren-Reihe" || m.TotalVolumes != 3 || !slices.Equal(m.AltTitles, []string{"Mistborn-Series"}) || m.Summary != "" {
		t.Fatalf("%+v %v", m, err)
	}
	if m.Volumes[2].Title != "Held aller Zeiten / Herrscher des Lichts" || m.Volumes[2].ReleaseDate != "2010" {
		t.Errorf("%+v", m.Volumes)
	}
	// "noch nicht übersetzt" stays a volume, the note stays out of the title.
	m, err = provider(newServer(t)).GetSeries(context.Background(), "brandon-sanderson#Die_Sturmlicht-Chroniken_in_der_richtigen_Reihenfolge")
	if err != nil || m.TotalVolumes != 3 || m.Volumes[2].Title != "Der Funke der Wahrheit" {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestGetSeriesNotFound(t *testing.T) {
	s := newServer(t)
	p := provider(s)
	for _, id := range []string{
		"brandon-sanderson#Secret_Projects_in_der_richtigen_Reihenfolge", // <ul> only
		"brandon-sanderson#Weitere_Buecher_von_Brandon_Sanderson",
		"brandon-sanderson#Gibt_es_nicht",
		"../etc#x", "brandon sanderson#x", "brandon-sanderson#a b", "brandon-sanderson", "#x", "x/y#z", "unknown-author#Alcatraz",
	} {
		if _, err := p.GetSeries(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	for _, r := range s.requests() {
		if strings.Contains(r, "..") || strings.Contains(r, " ") {
			t.Errorf("request %q", r)
		}
	}
}

func TestGetBook(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "brandon-sanderson-alcatraz-und-die-dunkle-bibliothek")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Alcatraz und die dunkle Bibliothek" || len(b.Authors) != 1 || b.Authors[0].Name != "Brandon Sanderson" ||
		b.SeriesName != "Alcatraz" || b.SeriesIndex == nil || *b.SeriesIndex != 1 || b.Publisher != "Heyne" || b.PageCount != 304 ||
		b.ReleaseDate != "2008-05-05" || b.Year != 2008 || b.ISBN != "9783453524149" || b.Language != "de" ||
		!slices.Equal(b.CoverURLs, []string{"https://www.buecherserien.de/de/wp-content/uploads/brandon-sanderson-alcatraz-1.jpg"}) {
		t.Errorf("%+v", b)
	}
	if b.SummaryKind != metadata.SummaryBlurb || !strings.HasPrefix(b.Summary, "Schon immer zieht Alcatraz Smedry") ||
		!strings.HasSuffix(b.Summary, "Welt der Bücher hinabtaucht…") || strings.Contains(b.Summary, "Zurück") || strings.Contains(b.Summary, "Ähnliche") {
		t.Errorf("%q", b.Summary)
	}
	if _, err := provider(s).GetBook(context.Background(), "gibt-es-nicht"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("%v", err)
	}
	if _, err := provider(s).GetBook(context.Background(), "a/b"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("%v", err)
	}
}

func TestSearchBook(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "Alcatraz"})
	if err != nil || len(got) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	c := got[1]
	if c.ExternalID != "brandon-sanderson-alcatraz-und-die-dunkle-bibliothek" || c.Title != "Alcatraz und die dunkle Bibliothek" ||
		!slices.Equal(c.Authors, []string{"Brandon Sanderson"}) || c.URL != s.URL+"/de/brandon-sanderson-alcatraz-und-die-dunkle-bibliothek/" {
		t.Errorf("%+v", c)
	}
	if got[2].Title != "Die Schwester der Königin" { // HTML entity decoded
		t.Errorf("%+v", got[2])
	}
}

func TestSearchSkipsReviews(t *testing.T) {
	s := newServer(t)
	slug, err := provider(s).SearchSeries(context.Background(), metadata.Query{Title: "Skyward", Authors: []string{"Brandon Sanderson"}})
	if err != nil || len(slug) != 0 {
		t.Fatalf("%+v %v", slug, err)
	}
}

func TestBlockedPages(t *testing.T) {
	s := newServer(t)
	p := provider(s)
	// The book page the search points at is an error page: the provider is paused and nothing is cached.
	_, err := p.GetBook(context.Background(), "blocked")
	var rl *metadata.RateLimitedError
	var be *scrape.BlockedError
	if !errors.As(err, &be) || !errors.As(err, &rl) {
		t.Errorf("%v", err)
	}
	// Author page without the marker.
	if _, err := provider(s).GetSeries(context.Background(), "blocked#x"); !errors.As(err, &be) {
		t.Errorf("%v", err)
	}
	// A search answer that is no JSON list.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":"rest_no_route"}`))
	}))
	defer bad.Close()
	if _, err := buecherserien.New(metadatatest.Client("buecherserien"), bad.URL).SearchBook(context.Background(), metadata.Query{Title: "x"}); !errors.As(err, &be) {
		t.Errorf("%v", err)
	}
}
