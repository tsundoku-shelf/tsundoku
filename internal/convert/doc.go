// Package convert converts the files of managed libraries into the library's target format and keeps
// the originals for a while so a conversion can be undone. See docs/conversion.md.
//
// Books become EPUB (MOBI, AZW and AZW3 through Calibre's ebook-convert) or Kobo EPUB (EPUB through the
// kepubify library); CBR and CB7 comics are repacked in-process into a CBZ with stored images and PDFs
// are rendered page by page with MuPDF's mutool.
//
// A Service keeps its queue in the conversions table, so jobs survive restarts, and runs a few workers
// on it. A job converts into a temporary folder inside the library, validates the result, and only then
// swaps it for the original; the original moves to <data dir>/originals. The books row is updated in
// place, so the book keeps its ID and with it reading progress, metadata and request links. Libraries
// in mode "readonly" are never touched: the service refuses them whatever the caller does.
package convert
