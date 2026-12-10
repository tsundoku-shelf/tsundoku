package wikipedia_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/wikipedia"
)

// The portrait fixtures have the shape of the Wikidata answers of wbsearchentities and wbgetentities (formatversion 2),
// captured on 2026-12-09 for Terry Pratchett (Q46248, occupations writer and novelist, picture "10.12.12TerryPratchettByLuigiNovi1.jpg");
// the other items (Q9000001 and up) are invented decoys.

func portraitServer(t *testing.T) (*httptest.Server, *[]string) {
	var mu sync.Mutex
	var reqs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reqs = append(reqs, r.URL.RawQuery)
		mu.Unlock()
		q := r.URL.Query()
		send := func(name string) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(fixture(t, name))
		}
		switch {
		case q.Get("action") == "wbsearchentities" && q.Get("search") == "Terry Pratchett":
			send("portrait-search.json")
		case q.Get("action") == "wbsearchentities" && q.Get("search") == "John Doe":
			send("portrait-search-ambiguous.json")
		case q.Get("action") == "wbsearchentities":
			_, _ = w.Write([]byte(`{"searchinfo":{"search":"x"},"search":[],"success":1}`))
		case q.Get("action") == "wbgetentities" && q.Get("ids") == "Q46248|Q9000001":
			send("portrait-entities.json")
		case q.Get("action") == "wbgetentities" && q.Get("ids") == "Q9100001|Q9100002":
			send("portrait-entities-ambiguous.json")
		case q.Get("action") == "wbgetentities" && q.Get("ids") == "Q46248":
			send("portrait-entities-q46248.json")
		case q.Get("action") == "query" && strings.Contains(q.Get("srsearch"), "P648=OL25712A"):
			send("portrait-search-p648.json")
		default:
			t.Errorf("unexpected request %s", r.URL.RawQuery)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &reqs
}

func portraitProvider(srv *httptest.Server) *wikipedia.Provider {
	p := wikipedia.New(metadatatest.Client("wikipedia"), srv.URL+"/{lang}", srv.URL+"/wikidata")
	p.SetCommonsURL("https://commons.example")
	return p
}

var _ metadata.PortraitProvider = (*wikipedia.Provider)(nil)

// By name: the writer is picked, the footballer of the same name and the novel series are not.
func TestFindPortraitByName(t *testing.T) {
	srv, _ := portraitServer(t)
	got, err := portraitProvider(srv).FindPortrait(context.Background(), metadata.AuthorQuery{Name: "Terry Pratchett", Media: []metadata.MediaType{metadata.MediaBook}})
	if err != nil {
		t.Fatal(err)
	}
	want := "https://commons.example/wiki/Special:FilePath/10.12.12TerryPratchettByLuigiNovi1.jpg?width=400"
	if got.URL != want || got.ExternalID != "Q46248" {
		t.Fatalf("%+v", got)
	}
}

// The ID of the NFO pins the item (Wikidata directly, Open Library through P648), no name search.
func TestFindPortraitByID(t *testing.T) {
	srv, reqs := portraitServer(t)
	p := portraitProvider(srv)
	for _, ids := range []map[string]string{{"wikidata": "Q46248"}, {"openlibrary": "OL25712A"}} {
		got, err := p.FindPortrait(context.Background(), metadata.AuthorQuery{Name: "Whoever", IDs: ids})
		if err != nil || got.ExternalID != "Q46248" {
			t.Fatalf("%v: %+v, %v", ids, got, err)
		}
	}
	for _, r := range *reqs {
		if strings.Contains(r, "wbsearchentities") {
			t.Errorf("searched by name: %s", r)
		}
	}
}

// Two writers of one name: the year of birth decides, without it there is no portrait.
func TestFindPortraitAmbiguous(t *testing.T) {
	srv, _ := portraitServer(t)
	p := portraitProvider(srv)
	if _, err := p.FindPortrait(context.Background(), metadata.AuthorQuery{Name: "John Doe"}); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("ambiguous: %v", err)
	}
	got, err := p.FindPortrait(context.Background(), metadata.AuthorQuery{Name: "John Doe", BornYear: 1960})
	if err != nil || got.ExternalID != "Q9100002" || !strings.Contains(got.URL, "John_Doe_1960.jpg") {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := p.FindPortrait(context.Background(), metadata.AuthorQuery{Name: "John Doe", BornYear: 1999}); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("wrong year: %v", err)
	}
}

func TestFindPortraitUnknown(t *testing.T) {
	srv, _ := portraitServer(t)
	if _, err := portraitProvider(srv).FindPortrait(context.Background(), metadata.AuthorQuery{Name: "Nobody Atall"}); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("%v", err)
	}
}

// Wikimedia wants a descriptive User-Agent for the pictures.
func TestImageHeader(t *testing.T) {
	p := wikipedia.New(metadatatest.Client("wikipedia"), "http://x/{lang}", "http://x")
	if h := p.ImageHeader("https://commons.wikimedia.org/wiki/Special:FilePath/a.jpg?width=400"); !strings.HasPrefix(h.Get("User-Agent"), "Tsundoku/") {
		t.Errorf("%v", h)
	}
	if h := p.ImageHeader("https://example.com/a.jpg"); h != nil {
		t.Errorf("%v", h)
	}
}
