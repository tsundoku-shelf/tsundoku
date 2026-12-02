// Package providers registers the built-in metadata providers.
package providers

import (
	"github.com/Jeansy91/tsundoku/internal/metadata"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/anilist"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/comicvine"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/dnb"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/googlebooks"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/hardcover"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/isbndb"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/mangadex"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/mangaupdates"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/metron"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/openlibrary"
)

// Factories returns the built-in providers. The order is the default priority until an admin changes
// it per media type. Books: the one with series and contributors first, then the national library
// for German editions, the open catalogues, and the paid database last. Manga: AniList for the
// series data, MangaDex for the covers of the volumes, then MangaUpdates. Comics: Metron (open data,
// ISBN and page counts) before ComicVine.
func Factories() []metadata.Factory {
	return []metadata.Factory{
		hardcover.Factory(),
		dnb.Factory(),
		openlibrary.Factory(),
		googlebooks.Factory(),
		isbndb.Factory(),
		anilist.Factory(),
		mangadex.Factory(),
		mangaupdates.Factory(),
		metron.Factory(),
		comicvine.Factory(),
	}
}

// Register adds the built-in providers to the registry. Providers without a key start enabled;
// those that need one stay off until an admin has set it.
func Register(r *metadata.Registry) {
	for _, f := range Factories() {
		r.Register(f)
	}
}
