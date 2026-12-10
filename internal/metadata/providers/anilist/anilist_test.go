package anilist_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/anilist"
)

// The *_frieren.json fixtures have the shape of a real answer captured on 2026-12-02 (shortened
// strings, the staff list extended by assistants). The others are written by hand after the GraphQL
// schema of AniList's documentation; the shape of errors is the part to double-check.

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
}

type server struct {
	*httptest.Server
	mu    sync.Mutex
	calls []call
}

// newServer answers every query with the fixture whose name is in answers under a marker found in
// the query text, with the given HTTP status.
func newServer(t *testing.T, status int, name string) *server {
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var c call
		if r.Method != http.MethodPost || json.Unmarshal(body, &c) != nil {
			t.Errorf("bad request %s %s", r.Method, body)
		}
		s.mu.Lock()
		s.calls = append(s.calls, c)
		s.mu.Unlock()
		if r.Header.Get("Authorization") != "" {
			t.Error("AniList needs no credentials, none must be sent")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(fixture(t, name))
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server) *anilist.Provider { return anilist.New(metadatatest.Client("anilist"), s.URL) }

func TestInfo(t *testing.T) {
	i := anilist.Info()
	if i.RequiresCredentials || !i.DefaultEnabled || !i.Supports(metadata.MediaManga) || i.Supports(metadata.MediaBook) ||
		!i.Capabilities.SeriesSearch || i.Capabilities.BookSearch || i.Rate.PerSecond > 0.5 {
		t.Fatalf("%+v", i)
	}
	if _, err := anilist.Factory().New(metadata.Env{Client: metadatatest.Client("x")}); err != nil {
		t.Error(err)
	}
}

func TestSearchSeries(t *testing.T) {
	s := newServer(t, 200, "search.json")
	got, err := provider(s).SearchSeries(context.Background(), metadata.Query{Title: " Yotsuba "})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d candidates: %+v", len(got), got)
	}
	c := got[0]
	if c.Provider != "anilist" || c.ExternalID != "30013" || c.Title != "Yotsuba&!" || c.Year != 2003 ||
		!slices.Equal(c.Authors, []string{"Kiyohiko Azuma"}) || !strings.HasSuffix(c.CoverURL, "bx30013.jpg") || c.URL != "https://anilist.co/manga/30013" {
		t.Errorf("%+v", c)
	}
	if c.Status != metadata.StatusOngoing || c.SeriesCount != 17 || got[1].Status != "" {
		t.Errorf("status %q count %d", c.Status, c.SeriesCount)
	}
	if !slices.Equal(c.AltTitles, []string{"よつばと!", "Yotsuba to!", "Yotsubato!"}) {
		t.Errorf("alt titles %v", c.AltTitles)
	}
	if got[1].Title != "Yotsuba Spin-off" || got[1].Year != 0 {
		t.Errorf("%+v", got[1])
	}
	if len(s.calls) != 1 || s.calls[0].Variables["search"] != "Yotsuba" || !strings.Contains(s.calls[0].Query, "type: MANGA") {
		t.Errorf("calls %+v", s.calls)
	}
}

func TestSearchSeriesEmpty(t *testing.T) {
	s := newServer(t, 200, "empty.json")
	got, err := provider(s).SearchSeries(context.Background(), metadata.Query{Title: "zzz"})
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := provider(s).SearchSeries(context.Background(), metadata.Query{Title: "  "}); err != nil || got != nil || len(s.calls) != 1 {
		t.Errorf("a blank title must not be searched: %v %v", got, err)
	}
}

func TestGetSeries(t *testing.T) {
	s := newServer(t, 200, "series.json")
	m, err := provider(s).GetSeries(context.Background(), "30013")
	if err != nil {
		t.Fatal(err)
	}
	if m.ExternalID != "30013" || m.Title != "Yotsuba&!" || m.OriginalTitle != "よつばと!" || m.Year != 2003 || m.ReleaseDate != "2003-03-21" ||
		m.Status != metadata.StatusOngoing || m.TotalVolumes != 0 || m.AgeRating != "" {
		t.Errorf("%+v", m)
	}
	if !slices.Equal(m.AltTitles, []string{"Yotsuba to!", "よつばと!", "Yotsubato!", "よつばと！"}) {
		t.Errorf("alt titles %q", m.AltTitles)
	}
	if m.Summary != "The daily life of a curious girl.\n\nHer father is a translator.\n\nVery funny." {
		t.Errorf("summary %q", m.Summary)
	}
	if !slices.Equal(m.Genres, []string{"Comedy", "Slice of Life"}) {
		t.Errorf("genres %v", m.Genres)
	}
	// Spoiler tags and tags with a low rank are left out.
	if !slices.Equal(m.Tags, []string{"Primarily Child Cast", "Iyashikei"}) {
		t.Errorf("tags %v", m.Tags)
	}
	want := []metadata.Person{{Name: "Kiyohiko Azuma", Role: "writer"}, {Name: "Kiyohiko Azuma", Role: "artist"}, {Name: "Some Creator", Role: "author"}}
	if !slices.Equal(m.Authors, want) {
		t.Errorf("authors %v", m.Authors)
	}
	if len(m.CoverURLs) != 2 || !strings.Contains(m.CoverURLs[0], "/large/") || len(m.Volumes) != 0 {
		t.Errorf("covers %v volumes %v", m.CoverURLs, m.Volumes)
	}
	if m.BannerURL != "https://s4.anilist.co/file/anilistcdn/media/manga/banner/30013-abc.jpg" {
		t.Errorf("banner %q", m.BannerURL)
	}
	if m.ExternalIDs["mal"] != "104" || len(m.Links) != 1 {
		t.Errorf("%v %v", m.ExternalIDs, m.Links)
	}
}

func TestGetSeriesFinishedAdult(t *testing.T) {
	s := newServer(t, 200, "series_done.json")
	m, err := provider(s).GetSeries(context.Background(), "1")
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != metadata.StatusEnded || m.TotalVolumes != 41 || m.AgeRating != "Adults Only 18+" || m.Year != 1989 || m.ReleaseDate != "1989" ||
		m.Title != "Berserk" || m.OriginalTitle != "ベルセルク" || m.Summary != "" || len(m.CoverURLs) != 0 || m.ExternalIDs != nil {
		t.Errorf("%+v", m)
	}
}

func TestGetSeriesNotFound(t *testing.T) {
	for _, status := range []int{404, 200} {
		s := newServer(t, status, "error_notfound.json")
		if _, err := provider(s).GetSeries(context.Background(), "5"); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("HTTP %d: %v", status, err)
		}
	}
	s := newServer(t, 200, "empty.json")
	for _, id := range []string{"x", "-1", "0", ""} {
		if _, err := provider(s).GetSeries(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("id %q: %v", id, err)
		}
	}
	if len(s.calls) != 0 {
		t.Error("invalid IDs must not reach the server")
	}
}

func TestErrors(t *testing.T) {
	s := newServer(t, 400, "error_validation.json")
	_, err := provider(s).GetSeries(context.Background(), "5")
	if err == nil || metadata.IsTemporary(err) {
		t.Errorf("a rejected query cannot be fixed by retrying: %v", err)
	}
	s = newServer(t, 500, "error_validation.json")
	if _, err := provider(s).GetSeries(context.Background(), "5"); err == nil || !metadata.IsTemporary(err) {
		t.Errorf("a server error is temporary: %v", err)
	}
}

func TestNoVolumes(t *testing.T) {
	p := anilist.New(metadatatest.Client("anilist"), "http://127.0.0.1:1")
	if _, err := p.SearchBook(context.Background(), metadata.Query{Title: "x"}); !errors.Is(err, metadata.ErrUnsupported) {
		t.Error(err)
	}
	if _, err := p.GetBook(context.Background(), "1"); !errors.Is(err, metadata.ErrUnsupported) {
		t.Error(err)
	}
}

func TestGetSeriesRealShapeReleasing(t *testing.T) {
	s := newServer(t, 200, "series_frieren.json")
	m, err := provider(s).GetSeries(context.Background(), "118586")
	if err != nil {
		t.Fatal(err)
	}
	// "volumes": null for a series that is still releasing is no volume count (not 0 either).
	if m.TotalVolumes != 0 || m.Status != metadata.StatusOngoing || m.Title != "Frieren: Beyond Journey’s End" ||
		m.OriginalTitle != "葬送のフリーレン" || m.ReleaseDate != "2020-04-28" || m.ExternalIDs["mal"] != "126287" {
		t.Errorf("%+v", m)
	}
	// Story and Art are credited; "Art (assistant)" and "Assistant" are not.
	want := []metadata.Person{{Name: "Kanehito Yamada", Role: "writer"}, {Name: "Tsukasa Abe", Role: "artist"}}
	if !slices.Equal(m.Authors, want) {
		t.Errorf("authors %v", m.Authors)
	}
}

func TestSearchSeriesRealShape(t *testing.T) {
	s := newServer(t, 200, "search_frieren.json")
	got, err := provider(s).SearchSeries(context.Background(), metadata.Query{Title: "Frieren"})
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if c := got[0]; c.ExternalID != "118586" || c.Year != 2020 || !slices.Equal(c.Authors, []string{"Kanehito Yamada"}) {
		t.Errorf("%+v", c)
	}
}
