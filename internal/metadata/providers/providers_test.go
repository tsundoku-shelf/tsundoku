package providers_test

import (
	"slices"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers"
)

func TestFactories(t *testing.T) {
	seen := map[string]bool{}
	for _, f := range providers.Factories() {
		i := f.Info
		if i.ID == "" || i.Name == "" || i.Description == "" || len(i.MediaTypes) == 0 || i.Rate.PerSecond <= 0 || i.CacheTTL <= 0 || seen[i.ID] {
			t.Errorf("incomplete or duplicate provider %+v", i)
		}
		seen[i.ID] = true
		if i.RequiresCredentials && (i.DefaultEnabled || i.KeyURL == "") {
			t.Errorf("%s: a provider with a required key is off by default and says where to get it", i.ID)
		}
		if i.Paid && !i.RequiresCredentials {
			t.Errorf("%s: paid without a key", i.ID)
		}
		if !i.Capabilities.BookSearch && !i.Capabilities.SeriesSearch && !i.Capabilities.Banner {
			t.Errorf("%s searches nothing", i.ID)
		}
		if len(i.Fields()) == 0 {
			t.Errorf("%s: no credential fields", i.ID)
		}
		if i.Scraper && (i.DefaultEnabled || i.RequiresCredentials) {
			t.Errorf("%s: a web page provider is off by default and needs no key", i.ID)
		}
		for _, f := range i.SettingFields {
			if f.Name == "" || len(f.Options) == 0 || (f.Default != "" && !f.Valid(f.Default)) {
				t.Errorf("%s: bad setting field %+v", i.ID, f)
			}
		}
		if len(i.CredentialFields) > 1 && !i.RequiresCredentials {
			t.Errorf("%s: several credential fields without required credentials", i.ID)
		}
	}
	for _, id := range []string{"openlibrary", "dnb", "googlebooks", "hardcover", "isbndb", "goodreads", "amazon", "kobo", "thalia", "buecherserien", "wikipedia", "anilist", "mangadex", "mangaupdates", "kitsu", "comicvine", "metron"} {
		if !seen[id] {
			t.Errorf("%s missing", id)
		}
	}
}

// Every media type has providers, and the default order is the one documented.
func TestDefaultPriority(t *testing.T) {
	order := map[metadata.MediaType][]string{}
	for _, f := range providers.Factories() {
		for _, m := range f.Info.MediaTypes {
			order[m] = append(order[m], f.Info.ID)
		}
	}
	want := map[metadata.MediaType][]string{
		metadata.MediaBook:  {"hardcover", "dnb", "openlibrary", "applebooks", "googlebooks", "isbndb", "goodreads", "buecherserien", "amazon", "kobo", "thalia", "wikipedia"},
		metadata.MediaManga: {"anilist", "mangadex", "mangaupdates", "kitsu", "comicvine", "thalia", "wikipedia"},
		metadata.MediaComic: {"metron", "comicvine", "thalia", "wikipedia"},
	}
	for m, w := range want {
		if !slices.Equal(order[m], w) {
			t.Errorf("%s: %v, want %v", m, order[m], w)
		}
	}
}
