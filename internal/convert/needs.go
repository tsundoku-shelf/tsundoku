package convert

import (
	"path/filepath"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// Target formats of a library (libraries.target_format).
const (
	TargetEPUB  = "epub"
	TargetKEPUB = "kepub"
	TargetCBZ   = "cbz"
)

// FormatKepub is the source format of a Kobo EPUB ("Title.kepub.epub"). It is an EPUB to the scanner
// (books.format says "epub"), but a library whose target is kepub must tell it from a plain EPUB.
const FormatKepub = "kepub"

// FormatOf returns the format name of the file at p as conversion sees it: the media format
// ("epub", "mobi", "cbr" ...) or "kepub" for a Kobo EPUB. It is "" for files Tsundoku does not know.
func FormatOf(p string) string {
	name := strings.ToLower(filepath.Base(p))
	if strings.HasSuffix(name, ".kepub.epub") || strings.HasSuffix(name, ".kepub") {
		return FormatKepub
	}
	return string(media.DetectFormat(p))
}

// ValidTarget reports whether a library of this kind can have this target format.
func ValidTarget(kind library.Kind, target string) bool {
	switch kind {
	case library.KindBook:
		return target == TargetEPUB || target == TargetKEPUB
	case library.KindManga, library.KindComic:
		return target == TargetCBZ
	}
	return false
}

// Needs reports whether a file of format source (see FormatOf) has to be converted to make it match
// the target format of a library of the given kind. An empty or unsuitable target never needs
// conversion. convertPDF is the library's setting: PDFs become EPUBs only if it is on, because the
// result of turning a PDF into reflowable text is poor.
//
// Formats Tsundoku does not scan (FB2, DOCX, TXT ...) never reach a library, so they are not listed.
func Needs(kind library.Kind, target, source string, convertPDF bool) bool {
	if !ValidTarget(kind, target) {
		return false
	}
	switch kind {
	case library.KindBook:
		switch source {
		case string(media.MOBI), string(media.AZW3):
			return true
		case string(media.EPUB):
			return target == TargetKEPUB
		case string(media.PDF):
			return convertPDF
		}
		// A Kobo EPUB is a valid EPUB: it needs nothing either way. Comic archives are no books.
		return false
	default:
		switch source {
		case string(media.CBR), string(media.CB7), string(media.PDF):
			return true
		}
		return false
	}
}

// sourceFormats lists every format Needs knows, for building queries.
var sourceFormats = []string{
	string(media.EPUB), FormatKepub, string(media.MOBI), string(media.AZW3), string(media.PDF),
	string(media.CBZ), string(media.CBR), string(media.CB7),
}

// needed returns the source formats that need conversion in a library.
func needed(kind library.Kind, target string, convertPDF bool) []string {
	var out []string
	for _, f := range sourceFormats {
		if Needs(kind, target, f, convertPDF) {
			out = append(out, f)
		}
	}
	return out
}

// outputExt is the extension a converted file gets.
func outputExt(target string) string {
	switch target {
	case TargetKEPUB:
		return ".kepub.epub"
	case TargetCBZ:
		return ".cbz"
	}
	return ".epub"
}

// OutputExt is the file extension a file converted to target gets (".epub", ".kepub.epub" or ".cbz").
func OutputExt(target string) string { return outputExt(target) }
