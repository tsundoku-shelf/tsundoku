package mangadex_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/mangadex"
)

// The fixtures are written by hand after the API documentation of MangaDex (api.mangadex.org/docs),
// not captured live: attribute names and the relationship expansion are the part to double-check.
// (A real browser only got MangaDex's "Browser verification" page on 2026-12-02, no API answer.)

const (
	komi    = "a96676e5-8ae2-425e-b549-7f15dd34a6d8"
	coverDL = "https://uploads.example/covers"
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
	reqs []string // path?query of every request
	// covers overrides the cover answer: it gets the offset.
	covers func(offset int) []byte
}

func newServer(t *testing.T) *server {
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL.RequestURI())
		s.mu.Unlock()
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "Tsundoku/") {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/manga":
			_, _ = w.Write(fixture(t, "search.json"))
		case r.URL.Path == "/manga/"+komi:
			_, _ = w.Write(fixture(t, "manga.json"))
		case strings.HasPrefix(r.URL.Path, "/manga/"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write(fixture(t, "error.json"))
		case r.URL.Path == "/cover":
			if s.covers != nil {
				off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
				_, _ = w.Write(s.covers(off))
				return
			}
			_, _ = w.Write(fixture(t, "covers.json"))
		default:
			t.Errorf("unexpected %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func provider(s *server) *mangadex.Provider {
	return mangadex.New(metadatatest.Client("mangadex"), s.URL).WithCoverBase(coverDL)
}

func TestInfo(t *testing.T) {
	i := mangadex.Info()
	if i.RequiresCredentials || !i.DefaultEnabled || !i.Supports(metadata.MediaManga) || i.Supports(metadata.MediaComic) ||
		!i.Capabilities.SeriesSearch || !i.Capabilities.VolumeCovers || i.Rate.PerSecond > 2 {
		t.Fatalf("%+v", i)
	}
	p, err := mangadex.Factory().New(metadata.Env{Client: metadatatest.Client("x"), Settings: map[string]any{"language": "German"}})
	if err != nil || p.(*mangadex.Provider).Language != "de" {
		t.Errorf("%v %v", p, err)
	}
}

func TestSearchSeries(t *testing.T) {
	s := newServer(t)
	got, err := provider(s).SearchSeries(context.Background(), metadata.Query{Title: "Komi san", Language: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d candidates: %+v", len(got), got)
	}
	c := got[0]
	if c.ExternalID != komi || c.Title != "Komi Can't Communicate" || c.Year != 2015 || !slices.Equal(c.Authors, []string{"Oda Tomohito"}) ||
		c.Summary != "Komi ist ein schönes Mädchen." || c.CoverURL != coverDL+"/"+komi+"/main.jpg.256.jpg" || c.URL != "https://mangadex.org/title/"+komi {
		t.Errorf("%+v", c)
	}
	if !slices.Contains(c.AltTitles, "Komi-san kann nicht kommunizieren") || !slices.Contains(c.AltTitles, "古見さんは、コミュ症です。") {
		t.Errorf("alt titles %v", c.AltTitles)
	}
	if got[1].Title != "Nur Romaji" || got[1].Year != 0 {
		t.Errorf("%+v", got[1])
	}
	req := s.reqs[0]
	for _, want := range []string{"title=Komi+san", "includes%5B%5D=cover_art", "includes%5B%5D=author", "contentRating%5B%5D=pornographic"} {
		if !strings.Contains(req, want) {
			t.Errorf("%s missing in %s", want, req)
		}
	}
}

func TestGetSeries(t *testing.T) {
	s := newServer(t)
	m, err := provider(s).GetSeries(context.Background(), komi)
	if err != nil {
		t.Fatal(err)
	}
	// With no language set, German comes before English.
	if m.Title != "Komi Can't Communicate" || m.OriginalTitle != "古見さんは、コミュ症です。" || m.Summary != "Komi ist ein schönes Mädchen." ||
		m.Year != 2015 || m.Status != metadata.StatusEnded || m.TotalVolumes != 37 || m.AgeRating != "Teen" {
		t.Errorf("%+v", m)
	}
	if !slices.Contains(m.AltTitles, "Komi-san wa, Komyushou desu.") || slices.Contains(m.AltTitles, m.Title) {
		t.Errorf("alt titles %q", m.AltTitles)
	}
	if !slices.Equal(m.Genres, []string{"Comedy", "Romance"}) || !slices.Equal(m.Tags, []string{"School Life", "Gore"}) {
		t.Errorf("genres %v tags %v", m.Genres, m.Tags)
	}
	want := []metadata.Person{{Name: "Oda Tomohito", Role: "writer"}, {Name: "Oda Tomohito", Role: "artist"}, {Name: "Second Artist", Role: "artist"}}
	if !slices.Equal(m.Authors, want) {
		t.Errorf("authors %v", m.Authors)
	}
	if m.ExternalIDs["anilist"] != "85737" || m.ExternalIDs["mal"] != "96563" || len(m.ExternalIDs) != 2 {
		t.Errorf("external IDs %v", m.ExternalIDs)
	}
	if !slices.Equal(m.CoverURLs, []string{coverDL + "/" + komi + "/main-cover.jpg"}) {
		t.Errorf("covers %v", m.CoverURLs)
	}
	// One cover per volume; German wins over English and Japanese for volume 1; volumes without a
	// number are not assigned; numbers like 1.5 are kept.
	type vc struct {
		n float64
		f string
	}
	var got []vc
	for _, v := range m.Volumes {
		got = append(got, vc{v.Number, strings.TrimPrefix(v.CoverURL, coverDL+"/"+komi+"/")})
		if v.ISBN != "" || v.PageCount != 0 {
			t.Errorf("MangaDex has no ISBN or pages: %+v", v)
		}
	}
	if !slices.Equal(got, []vc{{1, "v1-de.jpg"}, {1.5, "v1.5.jpg"}, {2, "v2-ja.jpg"}, {3, "v3-ko.jpg"}}) {
		t.Errorf("volumes %v", got)
	}
}

func TestCoverLanguageFollowsSetting(t *testing.T) {
	s := newServer(t)
	p := provider(s)
	p.Language = "en"
	m, err := p.GetSeries(context.Background(), komi)
	if err != nil {
		t.Fatal(err)
	}
	if m.Summary != "Komi is a beautiful girl." {
		t.Errorf("summary %q", m.Summary)
	}
	if !strings.HasSuffix(m.Volumes[0].CoverURL, "v1-en.jpg") {
		t.Errorf("volume 1: %s", m.Volumes[0].CoverURL)
	}
}

func TestCoversArePaged(t *testing.T) {
	s := newServer(t)
	s.covers = func(offset int) []byte {
		n := 100
		if offset >= 100 {
			n = 30
		}
		var data []map[string]any
		for i := 0; i < n; i++ {
			v := offset + i + 1
			data = append(data, map[string]any{"id": fmt.Sprint(v), "type": "cover_art",
				"attributes": map[string]any{"volume": fmt.Sprint(v), "fileName": fmt.Sprintf("v%d.jpg", v), "locale": "ja"}})
		}
		b, _ := json.Marshal(map[string]any{"result": "ok", "total": 130, "limit": 100, "offset": offset, "data": data})
		return b
	}
	m, err := provider(s).GetSeries(context.Background(), komi)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Volumes) != 130 || m.Volumes[129].Number != 130 {
		t.Fatalf("%d volumes", len(m.Volumes))
	}
	var coverReqs []string
	for _, r := range s.reqs {
		if strings.HasPrefix(r, "/cover") {
			coverReqs = append(coverReqs, r)
		}
	}
	if len(coverReqs) != 2 || !strings.Contains(coverReqs[0], "offset=0") || !strings.Contains(coverReqs[1], "offset=100") || !strings.Contains(coverReqs[0], "limit=100") {
		t.Errorf("%v", coverReqs)
	}
}

func TestNotFound(t *testing.T) {
	s := newServer(t)
	for _, id := range []string{"11111111-2222-3333-4444-555555555555", "not-a-uuid", ""} {
		if _, err := provider(s).GetSeries(context.Background(), id); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("id %q: %v", id, err)
		}
	}
	if len(s.reqs) != 1 {
		t.Errorf("only the well-formed ID reaches the server: %v", s.reqs)
	}
}

func TestServerErrors(t *testing.T) {
	for status, temporary := range map[int]bool{500: true, 429: true, 403: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
		_, err := mangadex.New(metadatatest.Client("mangadex"), srv.URL).SearchSeries(context.Background(), metadata.Query{Title: "x"})
		srv.Close()
		if err == nil || metadata.IsTemporary(err) != temporary {
			t.Errorf("HTTP %d: %v", status, err)
		}
	}
	if _, err := mangadex.New(metadatatest.Client("mangadex"), "http://127.0.0.1:1").SearchBook(context.Background(), metadata.Query{}); !errors.Is(err, metadata.ErrUnsupported) {
		t.Error(err)
	}
}

// roundTripper lets a test answer requests for any host.
type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(r *http.Request, status int, contentType, body string, header ...string) *http.Response {
	h := http.Header{}
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	for i := 0; i+1 < len(header); i += 2 {
		h.Set(header[i], header[i+1])
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}
}

const verificationPage = `<!DOCTYPE html><html><head><title>MangaDex - Browser verification...</title></head><body>Checking your browser</body></html>`

// MangaDex protects its API against browsers and some clients: the answer is an HTML page, or a
// redirect to the page on mangadex.org. That is a temporary failure with a clear message, not an
// "invalid JSON" parse failure, and it must not end up in the cache.
func TestBrowserVerificationIsTemporary(t *testing.T) {
	for name, rt := range map[string]roundTripper{
		"html content type": func(r *http.Request) (*http.Response, error) {
			return response(r, 200, "text/html; charset=utf-8", verificationPage), nil
		},
		"html without content type": func(r *http.Request) (*http.Response, error) {
			return response(r, 200, "", "  \n"+verificationPage), nil
		},
		"redirect to mangadex.org": func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "api.mangadex.org" {
				return response(r, 302, "", "", "Location", "https://mangadex.org/verify?next=%2Fmanga"), nil
			}
			return response(r, 200, "application/json", `{"result":"ok","data":[]}`), nil // even if it looked like data
		},
	} {
		var hits int
		c := metadatatest.Client("mangadex")
		c.HTTP = &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
			hits++
			return rt(r)
		})}
		p := mangadex.New(c, "https://api.mangadex.org")
		check := func(err error) {
			t.Helper()
			if err == nil || !metadata.IsTemporary(err) || !errors.Is(err, mangadex.ErrBlocked) ||
				!strings.Contains(err.Error(), "browser verification") || strings.Contains(err.Error(), "JSON") {
				t.Errorf("%s: %v (temporary %v)", name, err, metadata.IsTemporary(err))
			}
		}
		_, err := p.SearchSeries(context.Background(), metadata.Query{Title: "Komi"})
		check(err)
		_, err = p.GetSeries(context.Background(), komi)
		check(err)
		if hits < 2 {
			t.Errorf("%s: %d requests", name, hits)
		}
	}
}

// MangaDex is written in PHP: empty maps come as [], and optional fields as null.
func phpServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/manga":
			_, _ = w.Write(fixture(t, "search_php.json"))
		case r.URL.Path == "/manga/"+komi:
			_, _ = w.Write(fixture(t, "manga_php.json"))
		case r.URL.Path == "/cover":
			_, _ = w.Write(fixture(t, "covers_php.json"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestPHPStyleSearch(t *testing.T) {
	srv := phpServer(t)
	p := mangadex.New(metadatatest.Client("mangadex"), srv.URL).WithCoverBase(coverDL)
	got, err := p.SearchSeries(context.Background(), metadata.Query{Title: "Komi", Language: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d candidates: %+v", len(got), got)
	}
	if c := got[0]; c.ExternalID != komi || c.Year != 0 || c.Summary != "" || c.SeriesCount != 0 ||
		c.CoverURL != coverDL+"/"+komi+"/main.jpg.256.jpg" || !slices.Contains(c.AltTitles, "古見さんは、コミュ症です。") {
		t.Errorf("%+v", c)
	}
	if c := got[1]; c.Title != "Nur Romaji" || c.Year != 2001 || c.SeriesCount != 12 || c.Summary != "Text" {
		t.Errorf("%+v", c)
	}
}

func TestPHPStyleGetSeries(t *testing.T) {
	srv := phpServer(t)
	p := mangadex.New(metadatatest.Client("mangadex"), srv.URL).WithCoverBase(coverDL)
	m, err := p.GetSeries(context.Background(), komi)
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Komi Can't Communicate" || m.Year != 0 || m.Summary != "" || m.TotalVolumes != 3 ||
		m.ExternalIDs["anilist"] != "97852" || m.ExternalIDs["mal"] != "https://x" || !slices.Equal(m.Genres, []string{"Comedy"}) {
		t.Errorf("%+v", m)
	}
	if len(m.Volumes) != 2 || m.Volumes[0].Number != 1 || m.Volumes[1].Number != 2 || m.Volumes[1].CoverURL != coverDL+"/"+komi+"/v2.jpg" {
		t.Errorf("volumes %+v", m.Volumes)
	}
	if len(m.Authors) != 0 {
		t.Errorf("authors without attributes: %+v", m.Authors)
	}
}

func TestErrorBodyIsInTheError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"result":"error","errors":[{"id":"1","status":400,"title":"validation_exception","detail":"Error validating limit"}]}`))
	}))
	t.Cleanup(srv.Close)
	p := mangadex.New(metadatatest.Client("mangadex"), srv.URL)
	_, err := p.SearchSeries(context.Background(), metadata.Query{Title: "x"})
	var he *metadata.HTTPError
	if err == nil || !errors.As(err, &he) || he.Status != 400 || !strings.Contains(err.Error(), "validation_exception: Error validating limit") {
		t.Fatalf("%v", err)
	}
}
func TestToleratesNonLocalizedDescriptions(t *testing.T) {
	// A related resource (author, cover_art) may carry a plain string, an empty array or null where
	// a language map is expected.
	body := `{"result":"ok","total":1,"data":[{"id":"` + komi + `","type":"manga","attributes":{
		"title":{"en":"Komi"},"description":"plain text","altTitles":["x",{"ja":"y"}]},
		"relationships":[
		 {"id":"a1","type":"author","attributes":{"name":"Oda Tomohito","description":"just a string"}},
		 {"id":"a2","type":"artist","attributes":{"name":"Other","description":[]}},
		 {"id":"c1","type":"cover_art","attributes":{"fileName":"main.jpg","description":""}},
		 {"id":"c2","type":"cover_art","attributes":{"fileName":"b.jpg","description":null}}]}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	p := mangadex.New(metadatatest.Client("mangadex"), srv.URL).WithCoverBase(coverDL)
	got, err := p.SearchSeries(context.Background(), metadata.Query{Title: "Komi"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Komi" || !slices.Equal(got[0].Authors, []string{"Oda Tomohito"}) {
		t.Errorf("%+v", got)
	}
}
