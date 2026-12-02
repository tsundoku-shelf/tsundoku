package providers_test

import (
	"testing"

	"github.com/Jeansy91/tsundoku/internal/metadata"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers"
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
		if !i.Capabilities.BookSearch && !i.Capabilities.SeriesSearch {
			t.Errorf("%s searches nothing", i.ID)
		}
		for _, m := range i.MediaTypes {
			if m != metadata.MediaBook {
				t.Errorf("%s: only book providers are part of this stage", i.ID)
			}
		}
	}
	for _, id := range []string{"openlibrary", "dnb", "googlebooks", "hardcover", "isbndb"} {
		if !seen[id] {
			t.Errorf("%s missing", id)
		}
	}
}
