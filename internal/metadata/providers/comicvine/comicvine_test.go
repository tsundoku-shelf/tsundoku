package comicvine_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/comicvine"
)

// The fixtures are written by hand after the documented responses of the ComicVine API
// (comicvine.gamespot.com/api/documentation), not captured live: the field names and the
// status_code values are the part to double-check.

const goodKey = "good-key"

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
	// status, if set, is answered to every request.
	status int
}

func (s *server) queries(prefix string) []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []url.Values
	for _, u := range s.reqs {
		if strings.HasPrefix(u.Path, prefix) {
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
		status := s.status
		s.mu.Unlock()
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		if q.Get("format") != "json" {
			t.Errorf("format %q", q.Get("format"))
		}
		if q.Get("api_key") != goodKey {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write(fixture(t, "error_key.json"))
			return
		}
		name := ""
		switch {
		case r.URL.Path == "/search/" && q.Get("resources") == "volume":
			name = "search_volume.json"
		case r.URL.Path == "/search/" && q.Get("resources") == "issue":
			name = "search_issue.json"
		case r.URL.Path == "/volume/4050-18057/":
			name = "volume.json"
		case r.URL.Path == "/issues/" && q.Get("filter") == "volume:18057":
			name = "issues_page1.json"
		case r.URL.Path == "/issue/4000-300001/":
			name = "issue.json"
		case strings.HasPrefix(r.URL.Path, "/volume/4050-0") || strings.HasPrefix(r.URL.Path, "/issue/4000-0"):
			name = "error_notfound.json"
		case r.URL.Path == "/volume/4050-13/":
			name = "error_filter.json"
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

func provider(s *server, key string) *comicvine.Provider {
	return comicvine.New(metadatatest.Client("comicvine"), key, s.URL)
}

func TestInfo(t *testing.T) {
	i := comicvine.Info()
	if !i.RequiresCredentials || i.DefaultEnabled || i.KeyURL != "https://comicvine.gamespot.com/api/" || i.Paid || !i.Supports(metadata.MediaComic) ||
		!i.Supports(metadata.MediaManga) || !i.Capabilities.SeriesSearch || !i.Capabilities.VolumeCovers || len(i.CredentialFields) != 0 {
		t.Fatalf("%+v", i)
	}
	if _, err := comicvine.Factory().New(metadata.Env{Client: metadatatest.Client("x")}); err == nil {
		t.Error("a provider without a key must not start")
	}
	if _, err := comicvine.Factory().New(metadata.Env{Client: metadatatest.Client("x"), Credentials: "k"}); err != nil {
		t.Error(err)
	}
}

func TestSearchSeries(t *testing.T) {
	s := newServer(t)
	got, err := provider(s, goodKey).SearchSeries(context.Background(), metadata.Query{Title: "Saga"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d candidates: %+v", len(got), got)
	}
	c := got[0]
	if c.ExternalID != "18057" || c.Title != "Saga" || c.Year != 2012 || c.Summary != "An epic space opera." ||
		c.CoverURL != "https://comicvine.gamespot.com/a/uploads/original/1/1/saga.jpg" || c.URL != "https://comicvine.gamespot.com/saga/4050-18057/" ||
		!slices.Equal(c.AltTitles, []string{"Saga (Image)", "Saga Comics"}) {
		t.Errorf("%+v", c)
	}
	if got[1].Year != 0 || got[1].CoverURL != "" {
		t.Errorf("a blank placeholder is no cover: %+v", got[1])
	}
	q := s.queries("/search/")[0]
	if q.Get("query") != "Saga" || q.Get("resources") != "volume" || q.Get("api_key") != goodKey || !strings.Contains(q.Get("field_list"), "count_of_issues") {
		t.Errorf("%v", q)
	}
}

func TestGetSeries(t *testing.T) {
	s := newServer(t)
	m, err := provider(s, goodKey).GetSeries(context.Background(), "18057")
	if err != nil {
		t.Fatal(err)
	}
	if m.ExternalID != "18057" || m.Title != "Saga" || m.Year != 2012 || m.Publisher != "Image" || m.TotalVolumes != 66 || m.Language != "en" ||
		!slices.Equal(m.AltTitles, []string{"Saga (Image)", "Saga Comics"}) {
		t.Errorf("%+v", m)
	}
	if m.Summary != "Two soldiers from opposite sides of a war fall in love.\n\nCollected Editions\n\n- Volume 1\n- Volume 2" {
		t.Errorf("summary %q", m.Summary)
	}
	if !slices.Equal(m.CoverURLs, []string{"https://comicvine.gamespot.com/a/uploads/original/1/1/saga.jpg"}) || len(m.Links) != 1 {
		t.Errorf("covers %v links %v", m.CoverURLs, m.Links)
	}
	// Issue numbers become the numbers of the books: "002" is 2, "2.5" stays, "1AU", annuals and
	// a second issue 1 are skipped.
	type vc struct {
		n          float64
		title, day string
		cover      string
	}
	var got []vc
	for _, v := range m.Volumes {
		got = append(got, vc{v.Number, v.Title, v.ReleaseDate, v.CoverURL})
	}
	want := []vc{{1, "Chapter One", "2012-03-14", "https://cv/saga1.jpg"}, {2, "", "2012-04", "https://cv/saga2.jpg"}, {2.5, "Interlude", "2012-05-01", ""}}
	if !slices.Equal(got, want) {
		t.Errorf("volumes %+v", got)
	}
	is := s.queries("/issues/")
	if len(is) != 1 || is[0].Get("limit") != "100" || is[0].Get("offset") != "0" || !strings.Contains(is[0].Get("field_list"), "issue_number") {
		t.Errorf("issue requests %v", is)
	}
}

func TestIssuesArePaged(t *testing.T) {
	var offsets []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/volume/") {
			_, _ = w.Write(fixture(t, "volume.json"))
			return
		}
		off := r.URL.Query().Get("offset")
		offsets = append(offsets, off)
		n, first := 100, 1
		if off == "100" {
			n, first = 20, 101
		}
		var b strings.Builder
		b.WriteString(`{"status_code":1,"number_of_total_results":120,"results":[`)
		for i := 0; i < n; i++ {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"id":` + strconv.Itoa(1000+first+i) + `,"issue_number":"` + strconv.Itoa(first+i) + `"}`)
		}
		b.WriteString("]}")
		_, _ = w.Write([]byte(b.String()))
	}))
	defer srv.Close()
	m, err := comicvine.New(metadatatest.Client("comicvine"), goodKey, srv.URL).GetSeries(context.Background(), "18057")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Volumes) != 120 || m.Volumes[119].Number != 120 || !slices.Equal(offsets, []string{"0", "100"}) {
		t.Errorf("%d volumes, offsets %v", len(m.Volumes), offsets)
	}
}

func TestSearchBook(t *testing.T) {
	s := newServer(t)
	one := 1.0
	got, err := provider(s, goodKey).SearchBook(context.Background(), metadata.Query{SeriesTitle: "Saga", Title: "Saga #1", VolumeNumber: &one})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ExternalID != "300001" || got[0].Title != "Saga #1: Chapter One" || got[0].Year != 2012 || got[0].CoverURL != "https://cv/saga1.jpg" {
		t.Fatalf("%+v", got)
	}
	if got[0].Series != "Saga" || got[0].SeriesIndex == nil || *got[0].SeriesIndex != 1 {
		t.Errorf("series %q index %v", got[0].Series, got[0].SeriesIndex)
	}
	if q := s.queries("/search/")[0]; q.Get("resources") != "issue" || q.Get("query") != "Saga 1" {
		t.Errorf("%v", q)
	}
}

func TestGetBook(t *testing.T) {
	s := newServer(t)
	b, err := provider(s, goodKey).GetBook(context.Background(), "300001")
	if err != nil {
		t.Fatal(err)
	}
	if b.ExternalID != "300001" || b.Title != "Chapter One" || b.Summary != "Alana and Marko run." || b.ReleaseDate != "2012-03-14" || b.Year != 2012 ||
		b.SeriesName != "Saga" || b.SeriesIndex == nil || *b.SeriesIndex != 1 || !slices.Equal(b.CoverURLs, []string{"https://cv/saga1.jpg"}) || b.Language != "" {
		t.Errorf("%+v", b)
	}
	want := []metadata.Person{{Name: "Brian K. Vaughan", Role: "writer"}, {Name: "Fiona Staples", Role: "penciller"}, {Name: "Fiona Staples", Role: "inker"},
		{Name: "Fiona Staples", Role: "colorist"}, {Name: "Fiona Staples", Role: "cover_artist"}, {Name: "Fonografiks", Role: "letterer"}}
	if !slices.Equal(b.Authors, want) {
		t.Errorf("authors %v", b.Authors)
	}
}

func TestErrors(t *testing.T) {
	s := newServer(t)
	ctx := context.Background()
	// A wrong key is an auth error, which the queue does not retry, with the key out of the message.
	_, err := provider(s, "wrong-key").SearchSeries(ctx, metadata.Query{Title: "Saga"})
	if !metadata.IsAuthError(err) || metadata.IsTemporary(err) || strings.Contains(err.Error(), "wrong-key") {
		t.Errorf("%v", err)
	}
	for _, id := range []string{"0", "00", "abc", ""} {
		if _, err := provider(s, goodKey).GetSeries(ctx, id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("series %q: %v", id, err)
		}
		if _, err := provider(s, goodKey).GetBook(ctx, id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("book %q: %v", id, err)
		}
	}
	// status_code 104 is a mistake of ours that retrying does not fix.
	if _, err := provider(s, goodKey).GetSeries(ctx, "13"); err == nil || metadata.IsTemporary(err) || metadata.IsAuthError(err) {
		t.Errorf("%v", err)
	}
}

// ComicVine says 420 when the hourly quota is used up: the client holds the provider back and the
// job returns later, instead of retrying at once.
func TestRateLimited(t *testing.T) {
	s := newServer(t)
	s.status = metadata.StatusEnhanceYourCalm
	_, err := provider(s, goodKey).SearchSeries(context.Background(), metadata.Query{Title: "Saga"})
	var rl *metadata.RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter < time.Minute || !metadata.IsTemporary(err) || strings.Contains(err.Error(), goodKey) {
		t.Errorf("%v", err)
	}
	if len(s.reqs) != 1 {
		t.Errorf("%d requests", len(s.reqs))
	}
	// Other failures keep the key out of the error as well.
	s.status = http.StatusBadGateway
	if _, err := provider(s, goodKey).SearchSeries(context.Background(), metadata.Query{Title: "Saga"}); err == nil || strings.Contains(err.Error(), goodKey) {
		t.Errorf("%v", err)
	}
}

func TestBrokenImagePlaceholderIsNoCover(t *testing.T) {
	const broken = "https://comicvine.gamespot.com/a/bundles/phoenixsite/images/core/loose/img_broken.png"
	body := `{"error":"OK","status_code":1,"results":[{"id":1,"name":"One Piece","start_year":"1997","resource_type":"volume",
	 "image":{"original_url":"` + broken + `","super_url":"` + broken + `","medium_url":"` + broken + `"}}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	got, err := comicvine.New(metadatatest.Client("comicvine"), goodKey, srv.URL).SearchSeries(context.Background(), metadata.Query{Title: "One Piece"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].CoverURL != "" {
		t.Errorf("%+v", got)
	}
}
