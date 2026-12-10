package anilist_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/anilist"
)

const (
	aotMedia = `"id":53390,"title":{"romaji":"Shingeki no Kyojin","english":"Attack on Titan","native":"進撃の巨人"},"bannerImage":null,
"relations":{"edges":[
 {"relationType":"ADAPTATION","node":{"id":16498,"type":"ANIME","format":"TV","title":{"romaji":"Shingeki no Kyojin","english":"Attack on Titan","native":null},"bannerImage":"https://img/aot-tv.jpg"}},
 {"relationType":"ADAPTATION","node":{"id":20958,"type":"ANIME","format":"MOVIE","title":{"romaji":"Shingeki no Kyojin Movie","english":null,"native":null},"bannerImage":"https://img/aot-movie.jpg"}},
 {"relationType":"SIDE_STORY","node":{"id":1,"type":"MANGA","format":"MANGA","title":{"romaji":"Side","english":null,"native":null},"bannerImage":"https://img/side.jpg"}},
 {"relationType":"ADAPTATION","node":{"id":2,"type":"ANIME","format":"OVA","title":{"romaji":"No banner","english":null,"native":null},"bannerImage":null}}]}`
)

// graphqlServer answers by the shape of the query: by id ("Media(id") or search ("Page(").
func graphqlServer(t *testing.T, byID, search string) (*httptest.Server, *[]call) {
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var c call
		_ = json.Unmarshal(body, &c)
		calls = append(calls, c)
		ans := search
		if strings.Contains(c.Query, "Media(id") {
			ans = byID
		}
		_, _ = w.Write([]byte(ans))
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestGetSeriesBannerFromAdaptation(t *testing.T) {
	srv, _ := graphqlServer(t, `{"data":{"Media":{`+aotMedia+`}}}`, "")
	m, err := anilist.New(metadatatest.Client("anilist"), srv.URL).GetSeries(context.Background(), "53390")
	if err != nil {
		t.Fatal(err)
	}
	if m.BannerURL != "https://img/aot-tv.jpg" {
		t.Errorf("banner %q", m.BannerURL)
	}
}

func TestListBannersRelated(t *testing.T) {
	srv, calls := graphqlServer(t, "", `{"data":{"Page":{"media":[{`+aotMedia+`}]}}}`)
	hits, err := anilist.New(metadatatest.Client("anilist"), srv.URL).ListBanners(context.Background(), metadata.Query{Title: "Attack on Titan"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Attack on Titan (Anime, TV)", "Shingeki no Kyojin Movie (Anime, Movie)"}
	// SIDE_STORY is not a relation we take.
	if len(hits) != 2 || hits[0].Title != want[0] || hits[1].Title != want[1] || hits[0].Matched || hits[0].ExternalID != "16498" {
		t.Errorf("%+v", hits)
	}
	if len(*calls) != 1 {
		t.Errorf("calls %d", len(*calls))
	}
}

func TestListBannersMatchedIDAndAltTitle(t *testing.T) {
	srv, calls := graphqlServer(t, `{"data":{"Media":{`+aotMedia+`}}}`, `{"data":{"Page":{"media":[]}}}`)
	p := anilist.New(metadatatest.Client("anilist"), srv.URL)
	hits, err := p.ListBanners(context.Background(), metadata.Query{Title: "Nope", AltTitles: []string{"Also nope"}, ExternalID: "53390"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || !hits[0].Matched || !hits[1].Matched || hits[0].URL != "https://img/aot-tv.jpg" {
		t.Errorf("%+v", hits)
	}
	// by id, then both titles (nothing found, so the next one is tried)
	if len(*calls) != 3 || (*calls)[0].Variables["id"] != float64(53390) || (*calls)[2].Variables["search"] != "Also nope" {
		t.Errorf("calls %+v", *calls)
	}
}
