package comicvine_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/comicvine"
)

var _ metadata.PortraitProvider = (*comicvine.Provider)(nil)

// people.json has the shape of ComicVine's /people/ answer (field_list id,name,image); the second person is an invented decoy.
func TestFindPortrait(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/people/" || q.Get("api_key") != "k" || q.Get("format") != "json" {
			t.Errorf("unexpected request %s", r.URL)
		}
		name := strings.TrimPrefix(q.Get("filter"), "name:")
		switch name {
		case "Brian Michael Bendis":
			_, _ = w.Write(fixture(t, "people.json"))
		case "Sam Example":
			_, _ = w.Write(fixture(t, "people_two.json"))
		case "Pat Blank":
			_, _ = w.Write(fixture(t, "people_blank.json"))
		default:
			_, _ = w.Write([]byte(`{"error":"OK","status_code":1,"number_of_total_results":0,"results":[]}`))
		}
	}))
	defer srv.Close()
	p := comicvine.New(metadatatest.Client("comicvine"), "k", srv.URL)
	ctx := context.Background()
	got, err := p.FindPortrait(ctx, metadata.AuthorQuery{Name: "Brian Michael Bendis"})
	if err != nil || got.ExternalID != "40439" || !strings.HasSuffix(got.URL, "/original/1/12345/bendis.jpg") {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, name := range []string{"Sam Example", "Pat Blank", "Nobody"} { // two of the name, a placeholder picture, none
		if _, err := p.FindPortrait(ctx, metadata.AuthorQuery{Name: name}); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
