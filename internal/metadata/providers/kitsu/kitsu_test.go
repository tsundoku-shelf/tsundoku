package kitsu_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/kitsu"
)

// The answers have the shape of Kitsu's JSON:API (kitsu.io/api/edge/manga?filter[text]=...); written by hand, not captured
// live: coverImage is the wide picture, posterImage the cover.
const berserkAnswer = `{"data":[
 {"id":"1","type":"manga","attributes":{"canonicalTitle":"Berserk: Another Story","titles":{"en":"Berserk: Another Story"},
   "coverImage":{"original":"https://media.example/other.jpg"}}},
 {"id":"2","type":"manga","attributes":{"canonicalTitle":"Berserk","titles":{"en":"Berserk","en_jp":"Berserk","ja_jp":"ベルセルク"},"abbreviatedTitles":["BRSK"],
   "posterImage":{"original":"https://media.example/poster.jpg"},
   "coverImage":{"tiny":"https://media.example/tiny.jpg","large":"https://media.example/large.jpg","original":"https://media.example/original.jpg"}}}]}`

type server struct {
	*httptest.Server
	mu      sync.Mutex
	queries []string
}

func newServer(t *testing.T, answers map[string]string) *server {
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.queries = append(s.queries, r.URL.Query().Get("filter[text]"))
		s.mu.Unlock()
		if r.URL.Path != "/manga" || r.Header.Get("Authorization") != "" || !strings.HasPrefix(r.Header.Get("User-Agent"), "Tsundoku/") {
			t.Errorf("unexpected request %s, UA %q", r.URL, r.Header.Get("User-Agent"))
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		body, ok := answers[r.URL.Query().Get("filter[text]")]
		if !ok {
			body = `{"data":[]}`
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func find(t *testing.T, s *server, q metadata.Query) string {
	t.Helper()
	u, err := kitsu.New(metadatatest.Client("kitsu"), s.URL).FindBanner(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestInfo(t *testing.T) {
	i := kitsu.Info()
	if i.RequiresCredentials || !i.DefaultEnabled || !i.Supports(metadata.MediaManga) || i.Supports(metadata.MediaBook) ||
		!i.Capabilities.Banner || i.Capabilities.SeriesSearch || i.Capabilities.BookSearch {
		t.Fatalf("%+v", i)
	}
	p, err := kitsu.Factory().New(metadata.Env{Client: metadatatest.Client("kitsu")})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.(metadata.BannerFinder); !ok {
		t.Error("not a BannerFinder")
	}
	if _, err := p.SearchSeries(context.Background(), metadata.Query{}); err != metadata.ErrUnsupported {
		t.Errorf("SearchSeries: %v", err)
	}
}

// The entry whose title is the same after normalising wins over the first hit; the original image over the others.
func TestFindBannerExactTitle(t *testing.T) {
	s := newServer(t, map[string]string{"berserk": berserkAnswer})
	if got := find(t, s, metadata.Query{MediaType: metadata.MediaManga, Title: "berserk"}); got != "https://media.example/original.jpg" {
		t.Errorf("banner %q", got)
	}
}

func TestFindBannerFallsBackToLarge(t *testing.T) {
	s := newServer(t, map[string]string{"Berserk": `{"data":[{"id":"2","attributes":{"canonicalTitle":"Berserk","coverImage":{"large":"https://media.example/large.jpg"}}}]}`})
	if got := find(t, s, metadata.Query{Title: "Berserk"}); got != "https://media.example/large.jpg" {
		t.Errorf("banner %q", got)
	}
}

// With no hit for the title, the alternative titles are tried (at most three requests); a different series is no match.
func TestFindBannerAltTitles(t *testing.T) {
	s := newServer(t, map[string]string{"ベルセルク": berserkAnswer, "Berserk Deluxe": berserkAnswer})
	got := find(t, s, metadata.Query{Title: "Berserk Maximum", AltTitles: []string{"Berserk Deluxe", "ベルセルク", "x", "y"}})
	if got != "https://media.example/original.jpg" {
		t.Errorf("banner %q", got)
	}
	// The first query finds nothing; the second returns an entry that has the Japanese title of the series: no third query.
	if len(s.queries) != 2 {
		t.Errorf("queries %q", s.queries)
	}
}

func TestFindBannerNoMatch(t *testing.T) {
	s := newServer(t, map[string]string{"Vagabond": berserkAnswer})
	if got := find(t, s, metadata.Query{Title: "Vagabond"}); got != "" {
		t.Errorf("a different series gave %q", got)
	}
	if got := find(t, s, metadata.Query{Title: ""}); got != "" {
		t.Errorf("empty title gave %q", got)
	}
}

func TestListBanners(t *testing.T) {
	s := newServer(t, map[string]string{"Berserk": berserkAnswer})
	hits, err := kitsu.New(metadatatest.Client("kitsu"), s.URL).ListBanners(context.Background(), metadata.Query{Title: "Berserk"})
	if err != nil || len(hits) != 2 || hits[1].ExternalID != "2" || hits[1].Title != "Berserk" || hits[1].URL != "https://media.example/original.jpg" {
		t.Fatalf("%v %+v", err, hits)
	}
	if hits, err := kitsu.New(metadatatest.Client("kitsu"), s.URL).ListBanners(context.Background(), metadata.Query{Title: "Nothing"}); err != nil || len(hits) != 0 {
		t.Errorf("%v %+v", err, hits)
	}
}
