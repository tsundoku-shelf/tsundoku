package openlibrary_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/openlibrary"
)

// search_authors.json has the shape of openlibrary.org/search/authors.json (captured 2026-12-02, the entries shortened);
// the decoys are invented.
func portraitProvider(t *testing.T) *openlibrary.Provider {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/authors.json" {
			t.Errorf("unexpected request %s", r.URL)
		}
		switch r.URL.Query().Get("q") {
		case "J. K. Rowling":
			_, _ = w.Write(fixture(t, "search_authors.json"))
		case "Anna Example":
			_, _ = w.Write(fixture(t, "search_authors_same.json"))
		default:
			_, _ = w.Write([]byte(`{"numFound":0,"docs":[]}`))
		}
	}))
	t.Cleanup(srv.Close)
	return openlibrary.New(metadatatest.Client("openlibrary"), srv.URL, "https://covers.example")
}

var _ metadata.PortraitProvider = (*openlibrary.Provider)(nil)

func TestFindPortrait(t *testing.T) {
	p := portraitProvider(t)
	got, err := p.FindPortrait(context.Background(), metadata.AuthorQuery{Name: "J. K. Rowling"})
	if err != nil {
		t.Fatal(err)
	}
	// The name "J K Rowling" folds to the same words, so two authors share it; the one with far more works wins.
	if got.ExternalID != "OL23919A" || got.URL != "https://covers.example/a/olid/OL23919A-L.jpg?default=false" {
		t.Fatalf("%+v", got)
	}
	// An ID of the NFO needs no search at all.
	got, err = p.FindPortrait(context.Background(), metadata.AuthorQuery{Name: "x", IDs: map[string]string{"openlibrary": "OL123A"}})
	if err != nil || !strings.Contains(got.URL, "/OL123A-L.jpg") {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestFindPortraitAmbiguousAndUnknown(t *testing.T) {
	p := portraitProvider(t)
	if _, err := p.FindPortrait(context.Background(), metadata.AuthorQuery{Name: "Anna Example"}); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("two of one name: %v", err)
	}
	got, err := p.FindPortrait(context.Background(), metadata.AuthorQuery{Name: "Anna Example", BornYear: 1985})
	if err != nil || got.ExternalID != "OL200A" {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := p.FindPortrait(context.Background(), metadata.AuthorQuery{Name: "Nobody"}); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("%v", err)
	}
}
