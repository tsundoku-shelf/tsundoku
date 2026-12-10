package metron_test

import (
	"context"
	"encoding/base64"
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
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/metron"
)

// The fixtures are written by hand after the documented API of Metron (metron.cloud/docs and the
// Mokkari client's models), not captured live: field names such as page, isbn and the role objects
// are the part to double-check.

const (
	user = "reader"
	pass = "s3cret:with colon"
)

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
	reqs []*url.URL
}

func (s *server) queries(path string) []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []url.Values
	for _, u := range s.reqs {
		if u.Path == path {
			out = append(out, u.Query())
		}
	}
	return out
}

func newServer(t *testing.T) *server {
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		u, p, ok := r.BasicAuth()
		if !ok || u != user || p != pass {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write(fixture(t, "error_detail.json"))
			return
		}
		q := r.URL.Query()
		name := ""
		switch {
		case r.URL.Path == "/series/" && q.Get("name") == "Saga":
			name = "series_search.json"
		case r.URL.Path == "/series/":
			name = "series_empty.json"
		case r.URL.Path == "/series/2078/":
			name = "series.json"
		case r.URL.Path == "/issue/" && q.Get("series_id") == "2078" && q.Get("page") == "1":
			name = "issues_page1.json"
		case r.URL.Path == "/issue/" && q.Get("series_id") == "2078" && q.Get("page") == "2":
			name = "issues_page2.json"
		case r.URL.Path == "/issue/" && q.Get("series_name") == "Saga":
			name = "issue_search.json"
		case r.URL.Path == "/issue/9001/":
			name = "issue.json"
		case r.URL.Path == "/issue/9005/":
			name = "issue_unknown_rating.json"
		case strings.HasSuffix(r.URL.Path, "/1/"):
			w.WriteHeader(http.StatusNotFound)
			name = "error_notfound.json"
		default:
			t.Errorf("unexpected %s", r.URL)
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(fixture(t, name))
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server, u, p string) *metron.Provider {
	return metron.New(metadatatest.Client("metron"), u, p, s.URL)
}

func TestInfo(t *testing.T) {
	i := metron.Info()
	if !i.RequiresCredentials || i.DefaultEnabled || i.KeyURL == "" || !i.Supports(metadata.MediaComic) || i.Supports(metadata.MediaManga) ||
		!i.Capabilities.SeriesSearch || !i.Capabilities.BookSearch || !i.Capabilities.VolumeCovers || i.Rate.PerSecond > 0.5 {
		t.Fatalf("%+v", i)
	}
	f := i.Fields()
	if len(f) != 2 || f[0].Name != "username" || f[0].Secret || f[1].Name != "password" || !f[1].Secret {
		t.Errorf("fields %+v", f)
	}
	ok := `{"username":"a","password":"b"}`
	if _, err := metron.Factory().New(metadata.Env{Client: metadatatest.Client("x"), Credentials: ok}); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"", "plain-key", `{"username":"a"}`, `{"username":"a","password":" "}`} {
		if _, err := metron.Factory().New(metadata.Env{Client: metadatatest.Client("x"), Credentials: bad}); err == nil {
			t.Errorf("credentials %q must not start the provider", bad)
		}
	}
}

func TestBasicAuthIsSent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer srv.Close()
	if _, err := metron.New(metadatatest.Client("metron"), user, pass, srv.URL).SearchSeries(context.Background(), metadata.Query{Title: "x"}); err != nil {
		t.Fatal(err)
	}
	if want := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass)); got != want {
		t.Errorf("Authorization %q", got)
	}
}

func TestSearchSeries(t *testing.T) {
	s := newServer(t)
	got, err := provider(s, user, pass).SearchSeries(context.Background(), metadata.Query{Title: "Saga", Year: 2012})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d candidates: %+v", len(got), got)
	}
	// The list names a series "Saga (2012)"; the year is its own field.
	if c := got[0]; c.ExternalID != "2078" || c.Title != "Saga" || c.Year != 2012 || c.URL != "https://metron.cloud/series/2078/" {
		t.Errorf("%+v", c)
	}
	if got[1].Title != "Saga of the Swamp Thing" {
		t.Errorf("%+v", got[1])
	}
	if q := s.queries("/series/"); len(q) != 1 || q[0].Get("year_began") != "2012" {
		t.Errorf("%v", q)
	}
}

// When nothing is found for the year of the folder, the search is repeated without it.
func TestSearchSeriesWithoutYear(t *testing.T) {
	s := newServer(t)
	got, err := provider(s, user, pass).SearchSeries(context.Background(), metadata.Query{Title: "Nothing", Year: 1999})
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
	if q := s.queries("/series/"); len(q) != 2 || q[0].Get("year_began") != "1999" || q[1].Get("year_began") != "" {
		t.Errorf("%v", q)
	}
}

func TestGetSeries(t *testing.T) {
	s := newServer(t)
	m, err := provider(s, user, pass).GetSeries(context.Background(), "2078")
	if err != nil {
		t.Fatal(err)
	}
	if m.ExternalID != "2078" || m.Title != "Saga" || m.Year != 2012 || m.Status != metadata.StatusHiatus || m.TotalVolumes != 66 || m.Publisher != "Image Comics" ||
		m.Summary != "An epic space opera & family saga." || !slices.Equal(m.Genres, []string{"Science Fiction", "Fantasy"}) {
		t.Errorf("%+v", m)
	}
	if m.ExternalIDs["comicvine"] != "18057" || len(m.Links) != 1 {
		t.Errorf("%v %v", m.ExternalIDs, m.Links)
	}
	type vc struct {
		n          float64
		date, cove string
	}
	var got []vc
	for _, v := range m.Volumes {
		got = append(got, vc{v.Number, v.ReleaseDate, v.CoverURL})
	}
	want := []vc{{1, "2012-03-14", "https://static.metron.cloud/media/issue/2012/saga-1.jpg"}, {2, "2012-04-01", "https://static.metron.cloud/media/issue/2012/saga-2.jpg"}, {2.5, "2012-05-01", ""}}
	if !slices.Equal(got, want) {
		t.Errorf("volumes %+v", got)
	}
	if !slices.Equal(m.CoverURLs, []string{"https://static.metron.cloud/media/issue/2012/saga-1.jpg"}) {
		t.Errorf("covers %v", m.CoverURLs)
	}
	if q := s.queries("/issue/"); len(q) != 2 {
		t.Errorf("the issue list must follow its pages: %v", q)
	}
}

func TestSearchBookAndGetBook(t *testing.T) {
	s := newServer(t)
	p := provider(s, user, pass)
	one := 1.0
	got, err := p.SearchBook(context.Background(), metadata.Query{SeriesTitle: "Saga", VolumeNumber: &one})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ExternalID != "9001" || got[0].Title != "Saga #1" || got[0].Year != 2012 {
		t.Fatalf("%+v", got)
	}
	if q := s.queries("/issue/")[0]; q.Get("number") != "1" || q.Get("series_name") != "Saga" {
		t.Errorf("%v", q)
	}

	b, err := p.GetBook(context.Background(), "9001")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Chapter One; Prologue" || b.ISBN != "9781607066019" || b.PageCount != 44 || b.ReleaseDate != "2012-03-14" || b.Year != 2012 ||
		b.Publisher != "Image Comics" || b.AgeRating != "Mature" || b.SeriesName != "Saga" || b.SeriesIndex == nil || *b.SeriesIndex != 1 ||
		b.Summary != "The first issue." || !slices.Equal(b.CoverURLs, []string{"https://static.metron.cloud/media/issue/2012/saga-1.jpg"}) {
		t.Errorf("%+v", b)
	}
	want := []metadata.Person{{Name: "Brian K. Vaughan", Role: "writer"}, {Name: "Fiona Staples", Role: "artist"},
		{Name: "Fiona Staples", Role: "colorist"}, {Name: "Fiona Staples", Role: "cover_artist"}}
	if !slices.Equal(b.Authors, want) {
		t.Errorf("authors %v", b.Authors)
	}

	sparse, err := p.GetBook(context.Background(), "9005")
	if err != nil {
		t.Fatal(err)
	}
	if sparse.Title != "Titled" || sparse.AgeRating != "" || sparse.ISBN != "" || sparse.ReleaseDate != "2012-07" || len(sparse.CoverURLs) != 0 || sparse.PageCount != 0 {
		t.Errorf("%+v", sparse)
	}
}

func TestErrors(t *testing.T) {
	s := newServer(t)
	ctx := context.Background()
	// Wrong credentials are an auth error and the password never shows up in the message.
	_, err := provider(s, user, "wrong").GetSeries(ctx, "2078")
	if !metadata.IsAuthError(err) || metadata.IsTemporary(err) || strings.Contains(err.Error(), "wrong") {
		t.Errorf("%v", err)
	}
	if _, err := provider(s, user, "wrong").SearchSeries(ctx, metadata.Query{Title: "Saga"}); !metadata.IsAuthError(err) {
		t.Errorf("%v", err)
	}
	if _, err := provider(s, user, pass).GetSeries(ctx, "1"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("%v", err)
	}
	if _, err := provider(s, user, pass).GetBook(ctx, "1"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("%v", err)
	}
	n := len(s.reqs)
	for _, id := range []string{"", "x", "../series/1"} {
		if _, err := provider(s, user, pass).GetSeries(ctx, id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("series %q: %v", id, err)
		}
		if _, err := provider(s, user, pass).GetBook(ctx, id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("book %q: %v", id, err)
		}
	}
	if len(s.reqs) != n {
		t.Error("malformed IDs must not reach the server")
	}
}
