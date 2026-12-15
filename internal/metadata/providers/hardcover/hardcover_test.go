package hardcover_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/hardcover"
)

// The fixtures are written by hand after the GraphQL schema and the search documents described in
// Hardcover's API documentation, not captured live: field names there are the part to double-check
// against the real API.

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type call struct {
	Query     string
	Variables map[string]any
	Auth      string
}

type server struct {
	*httptest.Server
	mu    sync.Mutex
	calls []call
	// answers maps a marker in the query to a fixture; the first match wins.
	answers map[string]string
}

func (s *server) all() []call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

func newServer(t *testing.T, answers map[string]string) *server {
	s := &server{answers: answers}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method %s", r.Method)
		}
		body, _ := io.ReadAll(r.Body)
		var c call
		if err := json.Unmarshal(body, &c); err != nil {
			t.Errorf("body: %v", err)
		}
		c.Auth = r.Header.Get("Authorization")
		s.mu.Lock()
		s.calls = append(s.calls, c)
		s.mu.Unlock()
		if c.Auth != "Bearer good-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write(fixture(t, "error_token.json"))
			return
		}
		marker := c.Query
		if v, ok := c.Variables["type"].(string); ok {
			marker += "|" + v
		}
		for k, name := range s.answers {
			if strings.Contains(marker, k) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(fixture(t, name))
				return
			}
		}
		t.Errorf("no answer for %q", marker)
		http.NotFound(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server, token string) *hardcover.Provider {
	return hardcover.New(metadatatest.Client("hardcover"), token, s.URL)
}

func TestInfo(t *testing.T) {
	i := hardcover.Info()
	if !i.RequiresCredentials || i.DefaultEnabled || i.KeyURL == "" || !i.Capabilities.SeriesSearch || !i.Capabilities.VolumeCovers || i.Rate.PerSecond > 1 {
		t.Fatalf("%+v", i)
	}
	if _, err := hardcover.Factory().New(metadata.Env{Client: metadatatest.Client("x")}); err == nil {
		t.Error("a provider without a token must not start")
	}
	if _, err := hardcover.Factory().New(metadata.Env{Client: metadatatest.Client("x"), Credentials: "t"}); err != nil {
		t.Error(err)
	}
}

func TestSearchBook(t *testing.T) {
	s := newServer(t, map[string]string{"|Book": "search_book.json"})
	got, err := provider(s, "good-token").SearchBook(context.Background(), metadata.Query{Title: "The Hobbit", Authors: []string{"Tolkien"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d candidates: %+v", len(got), got)
	}
	c := got[0]
	if c.ExternalID != "328491" || c.Title != "The Hobbit" || c.Year != 1937 || !slices.Equal(c.Authors, []string{"J.R.R. Tolkien"}) ||
		!slices.Equal(c.ISBNs, []string{"9780261102217"}) || c.CoverURL != "https://assets.hardcover.app/books/328491/hobbit.jpg" ||
		c.URL != "https://hardcover.app/books/the-hobbit" || c.Summary != "Bilbo Baggins is a hobbit.\n\nA long journey follows." {
		t.Errorf("%+v", c)
	}
	if got[1].ExternalID != "12" || got[1].Year != 0 || got[1].CoverURL != "" {
		t.Errorf("numeric ID and null fields: %+v", got[1])
	}
	calls := s.all()
	if len(calls) != 1 || calls[0].Variables["q"] != "The Hobbit Tolkien" || calls[0].Variables["type"] != "Book" {
		t.Errorf("calls %+v", calls)
	}
}

func TestSearchBookRetriesWithoutAuthor(t *testing.T) {
	s := newServer(t, map[string]string{"|Book": "search_empty.json"})
	got, err := provider(s, "good-token").SearchBook(context.Background(), metadata.Query{Title: "Hobbit", Authors: []string{"Nobody"}})
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
	calls := s.all()
	if len(calls) != 2 || calls[0].Variables["q"] != "Hobbit Nobody" || calls[1].Variables["q"] != "Hobbit" {
		t.Errorf("calls %+v", calls)
	}
}

func TestSearchByISBN(t *testing.T) {
	s := newServer(t, map[string]string{"ByISBN": "isbn_editions.json"})
	got, err := provider(s, "good-token").SearchBook(context.Background(), metadata.Query{Title: "x", ISBN: "0261102214"})
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	c := got[0]
	if c.ExternalID != "328491" || c.Year != 1937 || !slices.Equal(c.ISBNs, []string{"9780261102217"}) || !slices.Equal(c.Authors, []string{"J.R.R. Tolkien"}) {
		t.Errorf("%+v", c)
	}
	if calls := s.all(); calls[0].Variables["isbn"] != "9780261102217" {
		t.Errorf("ISBN-10 must be sent as ISBN-13: %+v", calls)
	}
}

func TestSearchByUnknownISBNFallsBackToSearch(t *testing.T) {
	s := newServer(t, map[string]string{"ByISBN": "isbn_empty.json", "|Book": "search_book.json"})
	got, err := provider(s, "good-token").SearchBook(context.Background(), metadata.Query{Title: "The Hobbit", ISBN: "9780261102217"})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if len(s.all()) != 2 {
		t.Errorf("calls %d", len(s.all()))
	}
	if got, err := provider(s, "good-token").SearchBook(context.Background(), metadata.Query{}); err != nil || got != nil {
		t.Errorf("%v %v", got, err)
	}
}

func TestSearchSeries(t *testing.T) {
	s := newServer(t, map[string]string{"|Series": "search_series.json"})
	got, err := provider(s, "good-token").SearchSeries(context.Background(), metadata.Query{Title: "Lord of the Rings", Authors: []string{"Tolkien"}})
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	c := got[0]
	if c.ExternalID != "1001" || c.Title != "The Lord of the Rings" || !slices.Equal(c.Authors, []string{"J.R.R. Tolkien"}) || c.URL != "https://hardcover.app/series/the-lord-of-the-rings" {
		t.Errorf("%+v", c)
	}
	if c.Status != metadata.StatusEnded || c.SeriesCount != 7 {
		t.Errorf("status %q count %d", c.Status, c.SeriesCount)
	}
	if calls := s.all(); calls[0].Variables["q"] != "Lord of the Rings" {
		t.Errorf("the series search does not include the author: %+v", calls[0].Variables)
	}
}

func TestGetBook(t *testing.T) {
	s := newServer(t, map[string]string{"query Book(": "book.json"})
	b, err := provider(s, "good-token").GetBook(context.Background(), "328491")
	if err != nil {
		t.Fatal(err)
	}
	if b.ExternalID != "328491" || b.Title != "The Hobbit" || b.ReleaseDate != "1937-09-21" || b.Year != 1937 || b.PageCount != 310 ||
		b.Publisher != "HarperCollins" || b.Language != "en" || b.ISBN != "9780261102217" {
		t.Errorf("%+v", b)
	}
	if !slices.Equal(b.AltTitles, []string{"The Hobbit: or There and Back Again"}) {
		t.Errorf("alt titles %v", b.AltTitles)
	}
	if want := "Bilbo Baggins is a hobbit.\n\nHe is swept into an adventure.\n\nDragons!"; b.Summary != want {
		t.Errorf("summary %q", b.Summary)
	}
	wantPeople := []metadata.Person{
		{Name: "J.R.R. Tolkien", Role: metadata.RoleAuthor}, {Name: "Alan Lee", Role: metadata.RoleArtist},
		{Name: "Wolfgang Krege", Role: metadata.RoleTranslator}, {Name: "Jane Doe", Role: metadata.RoleCoverArtist},
	}
	if !slices.Equal(b.Authors, wantPeople) {
		t.Errorf("people %+v (narrators and forewords are not credited)", b.Authors)
	}
	if b.SeriesName != "The Lord of the Rings" || b.SeriesIndex == nil || *b.SeriesIndex != 0 {
		t.Errorf("series %q %v", b.SeriesName, b.SeriesIndex)
	}
	if !slices.Equal(b.Genres, []string{"Fantasy", "Fiction", "Adventure", "Classics", "Young Adult", "Children"}) {
		t.Errorf("genres %v", b.Genres)
	}
	if !slices.Equal(b.CoverURLs, []string{"https://assets.hardcover.app/books/328491/hobbit.jpg"}) || len(b.Links) != 1 {
		t.Errorf("covers %v links %v", b.CoverURLs, b.Links)
	}
	if v := s.all()[0].Variables["id"]; v != float64(328491) {
		t.Errorf("id variable %v (%T)", v, v)
	}
}

func TestGetBookSparse(t *testing.T) {
	s := newServer(t, map[string]string{"query Book(": "book_sparse.json"})
	b, err := provider(s, "good-token").GetBook(context.Background(), "77")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Sparse" || b.ISBN != "9783608939842" || b.Language != "de" || b.PageCount != 336 || b.Summary != "" ||
		b.SeriesName != "" || len(b.Genres) != 0 || len(b.CoverURLs) != 0 || len(b.Authors) != 0 || len(b.Links) != 0 {
		t.Errorf("%+v", b)
	}
}

func TestGetBookNotFound(t *testing.T) {
	s := newServer(t, map[string]string{"query Book(": "book_missing.json"})
	if _, err := provider(s, "good-token").GetBook(context.Background(), "1"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("%v", err)
	}
	n := len(s.all())
	for _, id := range []string{"", "abc", "1 or 1", "-5", "99999999999999999999"} {
		if _, err := provider(s, "good-token").GetBook(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
		if _, err := provider(s, "good-token").GetSeries(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("series %q: %v", id, err)
		}
	}
	if len(s.all()) != n {
		t.Error("invalid IDs must not reach the API")
	}
}

func TestGetSeries(t *testing.T) {
	s := newServer(t, map[string]string{"query Series(": "series.json", "VolumeISBNs": "series_isbns.json"})
	m, err := provider(s, "good-token").GetSeries(context.Background(), "1001")
	if err != nil {
		t.Fatal(err)
	}
	if m.ExternalID != "1001" || m.Title != "The Lord of the Rings" || m.Status != metadata.StatusEnded || m.TotalVolumes != 3 ||
		m.Summary != "Epic fantasy.\n\nThree volumes." {
		t.Errorf("%+v", m)
	}
	if len(m.Authors) != 1 || m.Authors[0].Name != "J.R.R. Tolkien" || len(m.Links) != 1 {
		t.Errorf("%+v %+v", m.Authors, m.Links)
	}
	want := []metadata.VolumeMetadata{
		{Number: 1, Title: "The Fellowship of the Ring", ISBN: "9780261103573", ReleaseDate: "1954-07-29", PageCount: 423, CoverURL: "https://assets.hardcover.app/books/11/fellowship.jpg", Authors: []string{"J.R.R. Tolkien"}},
		{Number: 2, Title: "The Two Towers", ISBN: metadata.NormalizeISBN("0261102362"), ReleaseDate: "1954-11-11", PageCount: 352, Authors: []string{"J.R.R. Tolkien", "Christopher Tolkien"}},
		{Number: 3, Title: "The Return of the King", ReleaseDate: "1955", PageCount: 416, CoverURL: "https://assets.hardcover.app/books/13/king.jpg"},
	}
	if !slices.EqualFunc(m.Volumes, want, func(a, b metadata.VolumeMetadata) bool {
		return reflect.DeepEqual(a, b)
	}) {
		t.Errorf("volumes\n got %+v\nwant %+v", m.Volumes, want)
	}
	if !slices.Equal(m.CoverURLs, []string{"https://assets.hardcover.app/books/11/fellowship.jpg"}) {
		t.Errorf("covers %v", m.CoverURLs)
	}
	calls := s.all()
	if len(calls) != 2 || !slices.Equal(anySlice(calls[1].Variables["ids"]), []float64{11, 12, 13}) {
		t.Errorf("calls %+v", calls)
	}
}

func TestGetSeriesQueryFilters(t *testing.T) {
	s := newServer(t, map[string]string{"query Series(": "series.json", "VolumeISBNs": "series_isbns.json"})
	if _, err := provider(s, "good-token").GetSeries(context.Background(), "1001"); err != nil {
		t.Fatal(err)
	}
	q := s.all()[0].Query
	for _, want := range []string{"distinct_on: position", "canonical_id: {_is_null: true}", "is_partial_book: {_eq: false}",
		"compilation: {_eq: false}", "users_count: desc"} {
		if !strings.Contains(q, want) {
			t.Errorf("series query lacks %q", want)
		}
	}
}

func TestGetSeriesLocalizedTitles(t *testing.T) {
	s := newServer(t, map[string]string{"query Series(": "series.json", "VolumeISBNs": "series_isbns.json", "VolumeTitles": "series_titles.json"})
	m, err := provider(s, "good-token").GetSeries(metadata.WithLanguage(context.Background(), "de"), "1001")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Volumes) != 3 || m.Volumes[0].Title != "Der Herr der Ringe: Die Gefährten" || m.Volumes[0].Language != "de" ||
		m.Volumes[1].Title != "The Two Towers" || m.Volumes[1].Language != "" || m.Volumes[2].Language != "de" || m.Volumes[0].ISBN == "" {
		t.Errorf("%+v", m.Volumes)
	}
	var found bool
	for _, c := range s.all() {
		if strings.Contains(c.Query, "VolumeTitles") {
			found = true
			if c.Variables["lang"] != "German" {
				t.Errorf("lang %v", c.Variables["lang"])
			}
		}
	}
	if !found {
		t.Error("no title query")
	}
}

func TestGetSeriesLocalizedTitlesFailure(t *testing.T) {
	// No answer for the title query: the original titles and the ISBNs stay.
	s := newServer(t, map[string]string{"query Series(": "series.json", "VolumeISBNs": "series_isbns.json", "VolumeTitles": "error_query.json"})
	m, err := provider(s, "good-token").GetSeries(metadata.WithLanguage(context.Background(), "de"), "1001")
	if err != nil || m.Volumes[0].Title != "The Fellowship of the Ring" || m.Volumes[0].ISBN == "" {
		t.Errorf("%v %+v", err, m)
	}
}

func anySlice(v any) []float64 {
	var out []float64
	l, _ := v.([]any)
	for _, x := range l {
		out = append(out, x.(float64))
	}
	return out
}

func TestGetSeriesNotFound(t *testing.T) {
	s := newServer(t, map[string]string{"query Series(": "series_missing.json"})
	if _, err := provider(s, "good-token").GetSeries(context.Background(), "5"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("%v", err)
	}
}

func TestTokenHandling(t *testing.T) {
	s := newServer(t, map[string]string{"|Book": "search_empty.json"})
	// The token page shows "Bearer ..."; pasting it that way works.
	for _, tok := range []string{"good-token", " good-token ", "Bearer good-token", "bearer   good-token"} {
		if _, err := provider(s, tok).SearchBook(context.Background(), metadata.Query{Title: "x"}); err != nil {
			t.Errorf("%q: %v", tok, err)
		}
	}
	// A rejected token (HTTP 401) is an authorization error and not worth retrying.
	n := len(s.all())
	_, err := provider(s, "wrong-token").SearchBook(context.Background(), metadata.Query{Title: "x"})
	if !metadata.IsAuthError(err) || metadata.IsTemporary(err) {
		t.Fatalf("%v", err)
	}
	if strings.Contains(err.Error(), "wrong-token") {
		t.Errorf("error leaks the token: %v", err)
	}
	if len(s.all()) != n+1 {
		t.Errorf("401 must not be retried")
	}
}

func TestGraphQLErrors(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		auth bool
	}{"error_token.json": {"error_token.json", true}, "error_query.json": {"error_query.json", false}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(fixture(t, c.body)) }))
		p := hardcover.New(metadatatest.Client("hardcover"), "t", srv.URL)
		_, err := p.GetBook(context.Background(), "1")
		if err == nil || metadata.IsAuthError(err) != c.auth || metadata.IsTemporary(err) {
			t.Errorf("%s: %v (auth %v, temporary %v)", name, err, metadata.IsAuthError(err), metadata.IsTemporary(err))
		}
		srv.Close()
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", http.StatusTooManyRequests) }))
	defer down.Close()
	_, err := hardcover.New(metadatatest.Client("hardcover"), "t", down.URL).SearchSeries(context.Background(), metadata.Query{Title: "x"})
	if !metadata.IsTemporary(err) {
		t.Errorf("429: %v", err)
	}
}
