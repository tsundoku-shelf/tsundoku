// Package providers registers the built-in metadata providers.
package providers

import (
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/amazon"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/anilist"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/applebooks"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/buecherserien"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/comicvine"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/dnb"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/goodreads"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/googlebooks"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/hardcover"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/isbndb"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/kitsu"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/kobo"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/mangadex"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/mangaupdates"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/metron"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/openlibrary"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/thalia"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/providers/wikipedia"
)

// Factories returns the built-in providers. The order is the default priority until an admin changes
// it per media type. Books: the one with series and contributors first, then the national library
// for German editions, the open catalogues, the paid database, and last the providers that read web
// pages (Goodreads, Bücherserien.de, Amazon, Kobo, Thalia), which are off until an admin switches them on. Manga: AniList for the
// series data, MangaDex for the covers of the volumes, then MangaUpdates, then Kitsu (only a series picture, when AniList has none), then ComicVine for
// manga in Western editions (English volumes and the like). Comics: Metron (open data,
// ISBN and page counts) before ComicVine. Thalia (a web page provider for all three media types) comes after
// the specialised manga and comic sources. Wikipedia is last for every media type: its plot summary wins
// over the blurbs whatever its place (see Merge), and for the other fields the specialised sources come first.
func Factories() []metadata.Factory {
	return []metadata.Factory{
		hardcover.Factory(),
		dnb.Factory(),
		openlibrary.Factory(),
		applebooks.Factory(),
		googlebooks.Factory(),
		isbndb.Factory(),
		goodreads.Factory(),
		buecherserien.Factory(),
		amazon.Factory(),
		kobo.Factory(),
		anilist.Factory(),
		mangadex.Factory(),
		mangaupdates.Factory(),
		kitsu.Factory(),
		metron.Factory(),
		comicvine.Factory(),
		thalia.Factory(),
		wikipedia.Factory(),
	}
}

// Register adds the built-in providers to the registry. Providers without a key start enabled;
// those that need one stay off until an admin has set it.
func Register(r *metadata.Registry) {
	for _, f := range Factories() {
		r.Register(f)
	}
}
