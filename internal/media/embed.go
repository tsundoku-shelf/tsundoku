package media

import (
	"archive/zip"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Embed is the metadata Tsundoku wants to see inside a file. Writing it never removes what the file
// already says: an empty field leaves the file's value alone, and lists (genres, tags, provider
// IDs) are only ever added to.
type Embed struct {
	Title     string
	SortTitle string // written only if the file has no sort title of its own
	Series    string
	Number    *float64
	Count     int // volumes in the series (ComicInfo Count)
	Authors   []EmbedPerson
	Summary   string
	Publisher string
	// ReleaseDate is YYYY, YYYY-MM or YYYY-MM-DD; Year is used if it is empty.
	ReleaseDate string
	Year        int
	Language    string
	ISBN        string
	AgeRating   string
	Genres      []string
	Tags        []string
	// ReadingDirection is "rtl", "ltr" or "" (unknown).
	ReadingDirection string
	// MangaVolume also writes the number as ComicInfo <Volume> (manga libraries).
	MangaVolume bool
	// IDs maps a provider ID ("goodreads") to the entry's ID there.
	IDs       map[string]string
	Web       string // ComicInfo <Web>, written only if the file has none
	PageCount int
	// Cover is the original image (JPEG, PNG, WebP or GIF) that replaces the cover of the file if it differs (EPUB only).
	Cover []byte
}

// EmbedPerson is a creator with a role (author, translator, penciller, ...).
type EmbedPerson struct {
	Name string
	Role string
	Sort string // "Pratchett, Terry"; used where the format has a sort name
}

// SkipError says a file is left alone on purpose (DRM, an unusable archive, a format that cannot be
// rewritten). It is not a failure; the caller logs it and moves on.
type SkipError struct{ Reason string }

func (e *SkipError) Error() string { return "skipped: " + e.Reason }

// IsSkip reports whether err is a SkipError.
func IsSkip(err error) bool {
	var s *SkipError
	return errors.As(err, &s)
}

// Writable reports whether Tsundoku can write metadata into files of this format. RAR and 7z cannot
// be rewritten without an encoder, MOBI and PDF are not touched.
func (f Format) Writable() bool { return f == EPUB || f == CBZ }

// Prepared is a rewritten file that sits next to the original under a temporary name. Info is the
// size and modification time the file will have after Commit (a rename keeps both), so a caller can
// record them before the file is replaced.
type Prepared struct {
	Path string // the file to replace
	Temp string
	Info os.FileInfo
	// Removed lists what a page removal took out, ascending: 1-based page numbers of a comic, for an
	// EPUB the 1-based positions among the element children of <spine> (CFI step = 2 * position).
	// Total is the number of pages or spine elements before.
	Removed []int
	Total   int
}

// Commit moves the new file over the original, atomically.
func (p *Prepared) Commit() error {
	if err := os.Rename(p.Temp, p.Path); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(p.Path)); err == nil { // make the rename durable; best effort
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// Discard removes the temporary file.
func (p *Prepared) Discard() { _ = os.Remove(p.Temp) }

// Prepare writes the metadata e into a copy of the file at p. It returns (nil, nil) if the file
// already says everything e does, in which case nothing was written. The file at p is replaced
// only by Commit.
func Prepare(p string, f Format, e *Embed) (*Prepared, error) {
	switch f {
	case EPUB:
		return prepareEPUB(p, e)
	case CBZ:
		return prepareCBZ(p, e)
	}
	return nil, &SkipError{Reason: "files of this format are not modified"}
}

// zipEntry is a file to put into a rewritten ZIP.
type zipEntry struct {
	Name  string
	Data  []byte
	Store bool // no compression (images)
}

// rewriteZip writes a copy of the archive at p to a temporary file next to it. Entries not named in
// replace are copied as they are, compressed bytes and all, in their original order; replaced
// entries keep their place. Entries in add are appended.
func rewriteZip(p string, zr *zip.ReadCloser, replace map[string]zipEntry, add []zipEntry) (*Prepared, error) {
	return rewriteZipSkip(p, zr, replace, add, nil)
}

// rewriteZipSkip is rewriteZip that also leaves out the entries named in skip.
func rewriteZipSkip(p string, zr *zip.ReadCloser, replace map[string]zipEntry, add []zipEntry, skip map[string]bool) (*Prepared, error) {
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tsundoku-*")
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	zw := zip.NewWriter(tmp)
	zw.SetComment(zr.Comment)
	now := time.Now()
	put := func(e zipEntry) error {
		method := zip.Deflate
		if e.Store {
			method = zip.Store
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e.Name, Method: method, Modified: now})
		if err != nil {
			return err
		}
		_, err = w.Write(e.Data)
		return err
	}
	for _, f := range zr.File {
		if skip[f.Name] {
			continue
		}
		if e, hit := replace[f.Name]; hit {
			if err := put(e); err != nil {
				return nil, err
			}
			continue
		}
		if strings.HasSuffix(f.Name, "/") {
			// Directory entry: Copy would write its raw bytes (some tools store a 2-byte empty deflate
			// stream) into a directory writer, which rejects them. CreateHeader normalises it instead.
			fh := f.FileHeader
			if _, err := zw.CreateHeader(&fh); err != nil {
				return nil, fmt.Errorf("copy %s: %w", f.Name, err)
			}
			continue
		}
		if err := zw.Copy(f); err != nil {
			return nil, fmt.Errorf("copy %s: %w", f.Name, err)
		}
	}
	for _, e := range add {
		if err := put(e); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if err := tmp.Chmod(st.Mode().Perm()); err != nil {
		return nil, err
	}
	chownLike(tmp, st)
	if err := tmp.Sync(); err != nil {
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	info, err := os.Stat(tmp.Name())
	if err != nil {
		return nil, err
	}
	ok = true
	return &Prepared{Path: p, Temp: tmp.Name(), Info: info}, nil
}

// Fingerprint identifies the embedded metadata of a file, cover included: a hash of everything
// Tsundoku reads from it. The scanner compares it with the fingerprint recorded when Tsundoku wrote
// the file itself, to tell its own write from a change made by somebody else.
func Fingerprint(m *Meta) string {
	h := sha1.New()
	w := func(s string) {
		_, _ = io.WriteString(h, s)
		h.Write([]byte{0})
	}
	w(m.Title)
	w(m.Series)
	if m.Number != nil {
		w(strconv.FormatFloat(*m.Number, 'g', -1, 64))
	} else {
		w("")
	}
	for _, a := range m.Authors {
		w(a.Name)
		w(a.Role)
	}
	w("|")
	w(m.Summary)
	w(m.Publisher)
	w(m.ReleaseDate)
	w(strconv.Itoa(m.Year))
	w(m.Language)
	w(m.ISBN)
	w(m.AgeRating)
	for _, g := range m.Genres {
		w(g)
	}
	w("|")
	w(strconv.FormatBool(m.RightToLeft))
	pages := m.PageCount
	if m.BookPages {
		pages = 0
	}
	w(strconv.Itoa(pages))
	cs := sha1.Sum(m.Cover)
	w(hex.EncodeToString(cs[:]))
	return hex.EncodeToString(h.Sum(nil))
}

// formatNumber renders a volume number: 1, 2.5.
func formatNumber(n float64) string {
	if n == math.Trunc(n) && math.Abs(n) < 1e9 {
		return strconv.FormatInt(int64(n), 10)
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

func sameNumber(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// digitsOnly keeps the digits and an X of an ISBN, upper case.
func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' || r == 'x' || r == 'X' {
			b.WriteRune(r)
		}
	}
	return strings.ToUpper(b.String())
}

// containsFold reports whether list has s, ignoring case and surrounding space.
func containsFold(list []string, s string) bool {
	s = strings.TrimSpace(s)
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), s) {
			return true
		}
	}
	return false
}
