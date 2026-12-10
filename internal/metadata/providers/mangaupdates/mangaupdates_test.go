package mangaupdates_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/mangaupdates"
)

// The fixtures are written by hand after the documented API of MangaUpdates (api.mangaupdates.com/v1
// docs), not captured live: field names such as publisher_name and the status text are the part to
// double-check.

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
	searchBody map[string]any
	paths      []string
}

func newServer(t *testing.T) *server {
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.paths = append(s.paths, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/series/search":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &s.searchBody)
			_, _ = w.Write(fixture(t, "search.json"))
		case r.Method == http.MethodGet && r.URL.Path == "/series/55099335":
			_, _ = w.Write(fixture(t, "series.json"))
		case r.Method == http.MethodGet && r.URL.Path == "/series/7":
			_, _ = w.Write(fixture(t, "series_manhwa.json"))
		case r.Method == http.MethodGet && r.URL.Path == "/series/404":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write(fixture(t, "error_notfound.json"))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server) *mangaupdates.Provider {
	return mangaupdates.New(metadatatest.Client("mangaupdates"), s.URL)
}

func TestInfo(t *testing.T) {
	i := mangaupdates.Info()
	if i.RequiresCredentials || !i.DefaultEnabled || !i.Supports(metadata.MediaManga) || !i.Capabilities.SeriesSearch || i.Rate.PerSecond > 1 {
		t.Fatalf("%+v", i)
	}
}

func TestParseStatus(t *testing.T) {
	for in, want := range map[string]struct {
		vols   int
		status string
	}{
		"12 Volumes (Complete)":                          {12, metadata.StatusEnded},
		"1 Volume (Complete)":                            {1, metadata.StatusEnded},
		"41 Volumes (Ongoing)\n376 Chapters (Ongoing)":   {41, metadata.StatusOngoing},
		"41 Volumes (Ongoing)<BR>376 Chapters (Ongoing)": {41, metadata.StatusOngoing},
		"Complete":              {0, metadata.StatusEnded},
		"10 Chapters (Ongoing)": {0, metadata.StatusOngoing},
		"3 Volumes (Hiatus)":    {3, metadata.StatusHiatus},
		"5 Volumes (Cancelled)": {5, metadata.StatusCancelled},
		"":                      {0, ""},
		"unknown":               {0, ""},
	} {
		if v, s := mangaupdates.ParseStatus(in); v != want.vols || s != want.status {
			t.Errorf("%q: %d %q, want %d %q", in, v, s, want.vols, want.status)
		}
	}
}

func TestSearchSeries(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchSeries(context.Background(), metadata.Query{Title: "Berserk"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d candidates: %+v", len(got), got)
	}
	c := got[0]
	if c.ExternalID != "55099335" || c.Title != "Berserk" || c.Year != 1989 || c.CoverURL != "https://cdn.mangaupdates.com/image/i1.jpg" ||
		c.Summary != "Guts, a former mercenary & swordsman...\n\nDark fantasy." || c.URL != "https://www.mangaupdates.com/series/pb8uwds/berserk" {
		t.Errorf("%+v", c)
	}
	if got[1].Year != 0 || got[1].CoverURL != "" || got[1].Summary != "" {
		t.Errorf("%+v", got[1])
	}
	if s.searchBody["search"] != "Berserk" || s.searchBody["perpage"] != float64(10) {
		t.Errorf("body %v", s.searchBody)
	}
}

func TestGetSeries(t *testing.T) {
	s := newServer(t)
	m, err := provider(s).GetSeries(context.Background(), "55099335")
	if err != nil {
		t.Fatal(err)
	}
	if m.ExternalID != "55099335" || m.Title != "Berserk" || m.Year != 1989 || m.Status != metadata.StatusOngoing || m.TotalVolumes != 41 ||
		m.Publisher != "Hakusensha" || m.AgeRating != "Mature 17+" {
		t.Errorf("%+v", m)
	}
	if !slices.Equal(m.AltTitles, []string{"Berserk: The Prototype", "ベルセルク", "Ber&serk"}) {
		t.Errorf("alt titles %q", m.AltTitles)
	}
	if m.Summary != "Guts, a former mercenary & swordsman.\n\nDark fantasy at its best." {
		t.Errorf("summary %q", m.Summary)
	}
	if !slices.Equal(m.Genres, []string{"Action", "Adventure", "Horror", "Mature"}) {
		t.Errorf("genres %v", m.Genres)
	}
	// Categories are tags in the order of their net votes; poorly voted ones are left out.
	if !slices.Equal(m.Tags, []string{"Revenge", "Dark Fantasy"}) {
		t.Errorf("tags %v", m.Tags)
	}
	want := []metadata.Person{{Name: "MIURA Kentarou", Role: "writer"}, {Name: "MIURA Kentarou", Role: "artist"}, {Name: "MORI Kouji", Role: "writer"}}
	if !slices.Equal(m.Authors, want) {
		t.Errorf("authors %v", m.Authors)
	}
	if !slices.Equal(m.CoverURLs, []string{"https://cdn.mangaupdates.com/image/i1.jpg"}) || len(m.Volumes) != 0 || len(m.Links) != 1 {
		t.Errorf("covers %v links %v", m.CoverURLs, m.Links)
	}
}

func TestGetSeriesManhwa(t *testing.T) {
	s := newServer(t)
	m, err := provider(s).GetSeries(context.Background(), "7")
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != metadata.StatusEnded || m.TotalVolumes != 0 || !slices.Equal(m.Tags, []string{"Manhwa"}) || m.Summary != "" || len(m.CoverURLs) != 0 || m.AgeRating != "" {
		t.Errorf("%+v", m)
	}
}

func TestNotFoundAndErrors(t *testing.T) {
	s := newServer(t)
	for _, id := range []string{"404", "abc", "", "1;2"} {
		if _, err := provider(s).GetSeries(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("id %q: %v", id, err)
		}
	}
	if len(s.paths) != 1 {
		t.Errorf("only a numeric ID reaches the server: %v", s.paths)
	}
	for status, temporary := range map[int]bool{500: true, 429: true, 400: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
		_, err := mangaupdates.New(metadatatest.Client("mangaupdates"), srv.URL).SearchSeries(context.Background(), metadata.Query{Title: "x"})
		srv.Close()
		if err == nil || metadata.IsTemporary(err) != temporary {
			t.Errorf("HTTP %d: %v", status, err)
		}
	}
	if _, err := provider(s).SearchBook(context.Background(), metadata.Query{}); !errors.Is(err, metadata.ErrUnsupported) {
		t.Error(err)
	}
}

// A real browser got "403 with an empty body" from POST /v1/series/search on 2026-12-02. There are
// no credentials to reject: this is a block, which is temporary and never pauses the provider.
func TestForbiddenIsTemporaryNotAnAuthError(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusUnauthorized} {
		var hits int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits++
			w.WriteHeader(status) // empty body
		}))
		p := mangaupdates.New(metadatatest.Client("mangaupdates"), srv.URL)
		_, err1 := p.SearchSeries(context.Background(), metadata.Query{Title: "Berserk"})
		_, err2 := p.GetSeries(context.Background(), "55099335")
		srv.Close()
		for _, err := range []error{err1, err2} {
			if err == nil || !metadata.IsTemporary(err) || metadata.IsAuthError(err) || !errors.Is(err, mangaupdates.ErrBlocked) {
				t.Errorf("HTTP %d: %v (temporary %v, auth %v)", status, err, metadata.IsTemporary(err), metadata.IsAuthError(err))
			}
		}
		if hits != 2 {
			t.Errorf("HTTP %d: %d requests; a block is not retried within the call", status, hits)
		}
	}
}
