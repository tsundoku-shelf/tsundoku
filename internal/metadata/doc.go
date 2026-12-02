// Package metadata finds and merges metadata from providers such as Open Library, Deutsche
// Nationalbibliothek, Google Books, Hardcover, AniList, MangaDex, MangaUpdates, ComicVine and Metron.
//
// This package is the provider-independent foundation (see docs/metadata.md):
//
//   - Provider is the interface every provider implements; Registry holds the providers with their
//     enabled flag, sealed credentials and per-media-type priority.
//   - Client is the HTTP client all providers use: rate limited per provider, with Retry-After and
//     exponential backoff, and a response cache in the database.
//   - Match scores search results against what the library knows (title, authors, year, ISBN).
//   - Merge combines the values of several providers per field, honoring locked fields and values
//     that came from files, series.nfo or manual edits.
//   - Queue and Service run matching and refreshing in background jobs that survive restarts and
//     write the result to the database. Nothing here writes files next to the books.
package metadata
