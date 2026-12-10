package comicvine_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/comicvine"
)

// Two editions of Bleach, modelled on ComicVine's entries: the German one has no language field, only
// its publisher, its deck and German texts.
func TestEditionLanguage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		env := func(results string) string {
			return `{"error":"OK","limit":1,"offset":0,"number_of_page_results":1,"number_of_total_results":1,"status_code":1,"version":"1.0","results":` + results + `}`
		}
		var body string
		switch r.URL.Path {
		case "/search/":
			body = env(`[
 {"id":55020,"name":"Bleach","start_year":"2006","count_of_issues":74,"publisher":{"id":1,"name":"Tokyopop GmbH"},"deck":"German language edition of the Japanese Bleach manga.","resource_type":"volume"},
 {"id":18132,"name":"Bleach","start_year":"2004","count_of_issues":74,"publisher":{"id":2,"name":"Viz Media"},"deck":"","resource_type":"volume"},
 {"id":99,"name":"Bleach","start_year":"2010","count_of_issues":3,"publisher":{"id":3,"name":"Panini"},"deck":"","resource_type":"volume"}]`)
		case "/volume/4050-55020/":
			body = env(`{"id":55020,"name":"Bleach","start_year":"2006","count_of_issues":74,"publisher":{"id":1,"name":"Tokyopop GmbH"},
 "description":"<p>Ichigo Kurosaki kann Geister sehen und wird zu einem Shinigami, nachdem er die Kräfte von Rukia erhalten hat.</p>"}`)
		case "/volume/4050-18132/":
			body = env(`{"id":18132,"name":"Bleach","start_year":"2004","count_of_issues":74,"publisher":{"id":2,"name":"Viz Media"},
 "description":"<p>Ichigo Kurosaki can see ghosts.</p>"}`)
		case "/issues/":
			body = env(`[]`)
		case "/issue/4000-1/":
			body = env(`{"id":1,"name":"Der Tod und die Erdbeere","issue_number":"1","cover_date":"2006-01-01",
 "description":"<p>Ichigo Kurosaki kann Geister sehen und wird von einem Mädchen in schwarzer Kleidung um Hilfe gebeten, weil sie nicht mehr kämpfen kann.</p>","volume":{"id":55020,"name":"Bleach"}}`)
		case "/issue/4000-2/":
			body = env(`{"id":2,"name":"Strawberry and the Soul Reapers","issue_number":"1","cover_date":"2004-01-01",
 "description":"<p>Ichigo Kurosaki can see ghosts, and one night a girl in black asks him for help because she is not able to fight on her own anymore.</p>","volume":{"id":18132,"name":"Bleach"}}`)
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	p := comicvine.New(metadatatest.Client("comicvine"), goodKey, srv.URL)
	ctx := context.Background()

	got, err := p.SearchSeries(ctx, metadata.Query{Title: "Bleach"})
	if err != nil || len(got) != 3 {
		t.Fatalf("%v %+v", err, got)
	}
	for i, want := range []string{"de", "en", ""} {
		if got[i].Language != want {
			t.Errorf("search %d (%s): language %q, want %q", i, got[i].Publisher, got[i].Language, want)
		}
	}
	for id, want := range map[string]string{"55020": "de", "18132": "en"} {
		m, err := p.GetSeries(ctx, id)
		if err != nil || m.Language != want {
			t.Errorf("series %s: %v language %q, want %q", id, err, m.Language, want)
		}
	}
	for id, want := range map[string]string{"1": "de", "2": "en"} {
		b, err := p.GetBook(ctx, id)
		if err != nil || b.Language != want {
			t.Errorf("book %s: %v language %q, want %q", id, err, b.Language, want)
		}
	}
}
