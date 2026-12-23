// Package media reads the files Tsundoku manages: it detects formats, opens comic archives
// (CBZ, CBR, CB7), and extracts the metadata and cover image embedded in a file
// (OPF in EPUB, ComicInfo.xml in comic archives, EXTH in MOBI/AZW3, the info dictionary in PDF).
package media

import (
	"path/filepath"
	"strings"
)

// Format is a supported file format, named by its canonical extension.
type Format string

const (
	EPUB Format = "epub"
	PDF  Format = "pdf"
	MOBI Format = "mobi"
	AZW3 Format = "azw3"
	CBZ  Format = "cbz"
	CBR  Format = "cbr"
	CB7  Format = "cb7"
)

var extensions = map[string]Format{
	".epub":  EPUB,
	".kepub": EPUB,
	".pdf":   PDF,
	".mobi":  MOBI,
	".azw":   MOBI,
	".prc":   MOBI,
	".azw3":  AZW3,
	".cbz":   CBZ,
	".cbr":   CBR,
	".cb7":   CB7,
}

// DetectFormat returns the format of path by its extension, or "" if it is not supported.
func DetectFormat(path string) Format {
	return extensions[strings.ToLower(filepath.Ext(path))]
}

// IsComicArchive reports whether f is an image archive (one image per page).
func (f Format) IsComicArchive() bool { return f == CBZ || f == CBR || f == CB7 }

// Person is a creator with a role such as author, writer, penciller or translator.
type Person struct {
	Name string
	Role string
}

// Meta is the metadata embedded in a single file. Empty fields are unknown.
type Meta struct {
	Title       string
	Series      string
	Number      *float64 // volume / issue number within the series
	Authors     []Person
	Summary     string
	Publisher   string
	Year        int
	ReleaseDate string // YYYY, YYYY-MM or YYYY-MM-DD
	Language    string
	ISBN        string
	AgeRating   string
	Genres      []string
	PageCount   int
	// PagesEstimated: PageCount is an estimate (an e-book whose text has no fixed pages).
	PagesEstimated bool
	// BookPages: PageCount was derived from the content of an e-book (EPUB, MOBI). It is not part of
	// the Fingerprint, which was recorded for these files without a count.
	BookPages   bool
	RightToLeft bool // ComicInfo <Manga>YesAndRightToLeft</Manga>

	// Cover is the raw cover image (JPEG, PNG, GIF or WebP); nil if the file has none.
	Cover []byte
}

// maxCoverBytes caps how much of a single image is read into memory for the cover.
const maxCoverBytes = 32 << 20
