package dnb_test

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

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/dnb"
)

// record_hp.xml, record_onepiece.xml, search_hp.xml and blurb_hp.html follow real SRU answers and the
// blurb service of services.dnb.de as captured on 2026-12-02 (IDNs and some values made up): no 520, the
// blurb behind 856 "Inhaltstext", 700 analytical entries with $t, several 264 and 490, the publisher
// series "Carlsen" 1693. The Hobbit fixtures are written by hand and have non-sorting marks, ISBD
// punctuation, relator codes in $4 and 264/260 variants.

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
	fetched []string // hosts and paths of blurb requests, as the client addressed them
}

func (s *server) blurbs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.fetched)
}

// rewriter sends every request to the test server and tells it the host that was meant.
type rewriter struct{ target *url.URL }

func (rw rewriter) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.Header.Set("X-Orig-Url", r.URL.String())
	r2.URL.Scheme, r2.URL.Host = rw.target.Scheme, rw.target.Host
	return http.DefaultTransport.RoundTrip(r2)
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
			case cql == "num=9783551551672", cql == "idn=958577617":
				name = "record_hp.xml"
			case cql == "idn=1400000001":
				name = "record_dnbinfo.xml"
			case cql == "idn=1330000001":
				name = "record_hp_deluxe.xml"
			case cql == "idn=1234567890":
				name = "record_onepiece.xml"
			case strings.Contains(cql, "Harry Potter"):
				name = "search_hp.xml"
			case cql == "idn=1055555555":
				name = "record_part.xml"
			case strings.Contains(cql, "Hobbit"):
				name = "search_hobbit.xml"
			case strings.Contains(cql, "Syntax"):
				name = "diagnostic.xml"
			}
			_, _ = w.Write(fixture(t, name))
		case "/1400000001/04", "/1400000001/34":
			s.mu.Lock()
			s.fetched = append(s.fetched, r.Header.Get("X-Orig-Url"))
			s.mu.Unlock()
			if r.URL.Path == "/1400000001/34" {
				w.Header().Set("Content-Type", "application/pdf")
				_, _ = w.Write([]byte("%PDF-1.4 ..."))
				return
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write(fixture(t, "blurb_page.html"))
		case "/plus/idn/958577617/blurb/", "/plus/idn/1176204537/blurb/":
			s.mu.Lock()
			s.fetched = append(s.fetched, r.Header.Get("X-Orig-Url"))
			s.mu.Unlock()
			w.Header().Set("Content-Type", "text/html")
			if r.URL.Path == "/plus/idn/958577617/blurb/" {
				_, _ = w.Write(fixture(t, "blurb_hp.html"))
			} else {
				_, _ = w.Write(fixture(t, "blurb_hobbit.html"))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// client sends all requests to the test server (the blurbs live on services.dnb.de).
func client(s *server) *metadata.Client {
	c := metadatatest.Client("dnb")
	u, _ := url.Parse(s.URL)
	c.HTTP = &http.Client{Transport: rewriter{u}}
	return c
}

func provider(s *server) *dnb.Provider { return dnb.New(client(s), s.URL+"/sru") }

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
	if len(b.CoverURLs) != 0 {
		t.Errorf("covers %v: the DNB cover service is not usable from a server", b.CoverURLs)
	}
	if want := []string{"https://services.dnb.de/plus/idn/1176204537/blurb/"}; !slices.Equal(s.blurbs(), want) {
		t.Errorf("blurb requests %v", s.blurbs())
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
	if b.Publisher != "Penhaligon" || b.Year != 2010 || b.ISBN != "" || len(b.CoverURLs) != 0 || b.Summary != "" {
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

func TestSearchByISBN(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "x", ISBN: "3608963766"})
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	c := got[0]
	if c.ExternalID != "1176204537" || c.Title != "Der Hobbit" || c.Year != 2019 || !slices.Equal(c.Authors, []string{"J. R. R. Tolkien"}) ||
		!slices.Equal(c.ISBNs, []string{"9783608963762"}) || c.CoverURL != "https://portal.dnb.de/opac/mvb/cover?isbn=9783608963762" || c.URL != "https://d-nb.info/1176204537" || c.Summary != "" {
		t.Errorf("%+v", c)
	}
	if len(s.blurbs()) != 0 {
		t.Errorf("a search must not fetch blurbs: %v", s.blurbs())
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
	p := dnb.New(metadatatest.Client("dnb"), srv.URL+"/sru")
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
	p := dnb.New(metadatatest.Client("dnb"), srv.URL)
	if _, err := p.SearchBook(context.Background(), metadata.Query{Title: "x"}); err == nil {
		t.Error("broken XML must fail")
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", http.StatusBadGateway) }))
	defer down.Close()
	p = dnb.New(metadatatest.Client("dnb"), down.URL)
	if _, err := p.GetBook(context.Background(), "1176204537"); !metadata.IsTemporary(err) {
		t.Errorf("%v", err)
	}
	if _, err := p.SearchSeries(context.Background(), metadata.Query{}); !errors.Is(err, metadata.ErrUnsupported) {
		t.Errorf("%v", err)
	}
}

func TestGetBookRealHarryPotter(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "958577617")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Harry Potter und der Stein der Weisen" || b.ISBN != "9783551551672" || b.Publisher != "Carlsen" || b.Year != 2018 ||
		b.PageCount != 335 || b.Language != "de" {
		t.Errorf("%+v", b)
	}
	// The analytical 700 ($t) is no contributor but the original title of the translation.
	wantAuthors := []metadata.Person{
		{Name: "J. K. Rowling", Role: metadata.RoleAuthor},
		{Name: "Klaus Fritz", Role: metadata.RoleTranslator},
		{Name: "Mary GrandPré", Role: metadata.RoleArtist}, // no $4, only $e Illustrator
	}
	if !slices.Equal(b.Authors, wantAuthors) {
		t.Errorf("authors %+v", b.Authors)
	}
	if b.OriginalTitle != "Harry Potter and the philosopher's stone" {
		t.Errorf("original title %q", b.OriginalTitle)
	}
	// "Carlsen" 1693 (490 and 830) is the publisher's paperback line, not the story series.
	if b.SeriesName != "" || b.SeriesIndex != nil {
		t.Errorf("series %q %v", b.SeriesName, b.SeriesIndex)
	}
	// The blurb comes from the DNB service only; the link to carlsen.de is ignored. HTML becomes text.
	want := "Bis zu seinem elften Geburtstag glaubt Harry Potter, er sei ein ganz normaler Junge. Doch dann kommt ein Brief aus Hogwarts.\n\n" +
		"Dies ist der erste Band der weltberühmten Serie.\n\nAlle Bände der Serie:\n\n" +
		"Harry Potter und der Stein der Weisen\n\nHarry Potter und die Kammer des Schreckens"
	if b.Summary != want {
		t.Errorf("summary %q", b.Summary)
	}
	if got := s.blurbs(); !slices.Equal(got, []string{"https://services.dnb.de/plus/idn/958577617/blurb/"}) {
		t.Errorf("blurb requests %v", got)
	}
	if len(b.CoverURLs) != 0 {
		t.Errorf("covers %v", b.CoverURLs)
	}
}

func TestGetBookRealOnePiece(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "1234567890")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "One Piece - Heroines 1" || b.ISBN != "9783551750198" || b.PageCount != 192 || b.Year != 2024 {
		t.Errorf("%+v", b)
	}
	// The first 264 $b ("Carlsen Manga", no place) is the publisher.
	if b.Publisher != "Carlsen Manga" {
		t.Errorf("publisher %q", b.Publisher)
	}
	// 490 ind1=0 without $v is the series name; the publisher's "Carlsen Manga" is not.
	if b.SeriesName != "One Piece" || b.SeriesIndex != nil {
		t.Errorf("series %q %v", b.SeriesName, b.SeriesIndex)
	}
	// 700 with $t is the original work (no contributor); one without role is not credited.
	if len(b.Authors) != 1 || b.Authors[0].Name != "Eiichirō Oda" || b.OriginalTitle != "One Piece" {
		t.Errorf("authors %+v original %q", b.Authors, b.OriginalTitle)
	}
	if b.Summary != "" || len(s.blurbs()) != 0 {
		t.Errorf("no 856: summary %q requests %v", b.Summary, s.blurbs())
	}
}

func TestSearchRealRecordsAndPageCounts(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchBook(context.Background(), metadata.Query{Title: "Harry Potter und der Stein der Weisen", Authors: []string{"Rowling"}})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].ExternalID != "1330000001" || got[1].ExternalID != "958577617" || got[1].Year != 2018 {
		t.Errorf("%+v", got)
	}
	if len(s.blurbs()) != 0 {
		t.Errorf("blurbs fetched during a search: %v", s.blurbs())
	}
	b, err := provider(s).GetBook(context.Background(), "1330000001")
	if err != nil {
		t.Fatal(err)
	}
	// "4192 Seiten", and 490 ind1=0 as the series.
	if b.PageCount != 4192 || b.SeriesName != "Harry Potter" || b.Summary != "" {
		t.Errorf("%+v", b)
	}
}

func TestOnlyBlurbsOfTheDNBServiceAreFetched(t *testing.T) {
	record := func(urls ...string) string {
		var sb strings.Builder
		sb.WriteString(`<?xml version="1.0"?><searchRetrieveResponse xmlns="http://www.loc.gov/zing/srw/"><records><record><recordData><record xmlns="http://www.loc.gov/MARC21/slim"><controlfield tag="001">958577617</controlfield><datafield tag="245" ind1="1" ind2="0"><subfield code="a">T</subfield></datafield>`)
		for _, u := range urls {
			sb.WriteString(`<datafield tag="856" ind1="4" ind2="2"><subfield code="3">Inhaltstext</subfield><subfield code="u">` + u + `</subfield></datafield>`)
		}
		sb.WriteString(`<datafield tag="856" ind1="4" ind2="2"><subfield code="3">Inhaltsverzeichnis</subfield><subfield code="u">https://services.dnb.de/plus/idn/958577617/blurb/</subfield></datafield>`)
		sb.WriteString(`</record></recordData></record></records></searchRetrieveResponse>`)
		return sb.String()
	}
	for _, u := range []string{
		"http://www.carlsen.de", "https://example.com/plus/idn/958577617/blurb/", "https://services.dnb.de.evil.example/plus/idn/958577617/blurb/",
		"https://user@services.dnb.de/plus/idn/958577617/blurb/", "https://services.dnb.de/other/958577617", "https://services.dnb.de:8443/plus/idn/958577617/blurb/",
		"ftp://services.dnb.de/plus/idn/958577617/blurb/", "services.dnb.de/plus/idn/958577617/blurb/", "%zz",
	} {
		var hosts []string
		var mu sync.Mutex
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/sru" {
				_, _ = w.Write([]byte(record(u)))
				return
			}
			mu.Lock()
			hosts = append(hosts, r.Header.Get("X-Orig-Url"))
			mu.Unlock()
			_, _ = w.Write([]byte("<p>x</p>"))
		}))
		c := metadatatest.Client("dnb")
		tu, _ := url.Parse(srv.URL)
		c.HTTP = &http.Client{Transport: rewriter{tu}}
		b, err := dnb.New(c, srv.URL+"/sru").GetBook(context.Background(), "958577617")
		srv.Close()
		if err != nil || b.Summary != "" || len(hosts) != 0 {
			t.Errorf("%q: %v summary %q requests %v", u, err, b.Summary, hosts)
		}
	}
}

func TestBlurbFailureOnlyCostsTheSummary(t *testing.T) {
	s := newServer(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sru" {
			s.Config.Handler.ServeHTTP(w, r)
			return
		}
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()
	c := metadatatest.Client("dnb")
	tu, _ := url.Parse(srv.URL)
	c.HTTP = &http.Client{Transport: rewriter{tu}}
	b, err := dnb.New(c, srv.URL+"/sru").GetBook(context.Background(), "958577617")
	if err != nil || b.Title == "" || b.Summary != "" {
		t.Errorf("%v %+v", err, b)
	}
}

// The "Inhaltstext" link of current records points to d-nb.info/{IDN}/04, which answers a whole HTML
// page: only its content is the summary, not navigation, header or footer.
func TestBlurbFromDNBInfoPage(t *testing.T) {
	s := newServer(t)
	b, err := provider(s).GetBook(context.Background(), "1400000001")
	if err != nil {
		t.Fatal(err)
	}
	want := "Bilbo Beutlin lebt zufrieden in seiner Hobbithöhle.\n\nDoch dann steht Gandalf vor der Tür – und ein Abenteuer beginnt.\n\nEs ist ein Klassiker."
	if b.Summary != want {
		t.Errorf("summary %q", b.Summary)
	}
	if got := s.blurbs(); !slices.Equal(got, []string{"https://d-nb.info/1400000001/04"}) {
		t.Errorf("blurb requests %v (the table of contents link must not be fetched)", got)
	}
	if len(b.CoverURLs) != 0 {
		t.Errorf("GetBook must not promise a cover: %v", b.CoverURLs)
	}
}

func TestOtherDNBInfoPathsAreIgnored(t *testing.T) {
	for _, u := range []string{
		"https://d-nb.info/1400000001/05", "https://d-nb.info/abc/04", "https://d-nb.info/1400000001/04/x", "https://d-nb.info.evil.example/1400000001/04",
		"https://www.d-nb.info/1400000001/04", "https://d-nb.info:8443/1400000001/04", "https://user@d-nb.info/1400000001/04", "https://d-nb.info/",
	} {
		rec := `<datafield tag="856" ind1="4" ind2="2"><subfield code="3">Inhaltstext</subfield><subfield code="u">` + u + `</subfield></datafield>`
		if got := dnb.BlurbURLsForTest(rec); len(got) != 0 {
			t.Errorf("%q accepted: %v", u, got)
		}
	}
}
