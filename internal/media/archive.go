package media

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"unicode"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

// Archive is a read-only view of a ZIP, RAR or 7z archive.
type Archive interface {
	// Names lists the regular files in the archive, in archive order.
	Names() []string
	// ReadFiles returns the contents of the named files. Files larger than limit are skipped.
	// RAR archives are read sequentially, so asking for several files at once is much cheaper
	// than asking one by one.
	ReadFiles(names []string, limit int64) (map[string][]byte, error)
	// ReadFilesBudget is ReadFiles with a memory budget: it stops reading once the files read so far add
	// up to budget bytes (budget <= 0 means no budget). At least one readable file is always returned if
	// there is one. Names that were neither returned nor skipped as too large are left for another call;
	// a call that returns nothing means that all remaining names are unreadable.
	ReadFilesBudget(names []string, limit, budget int64) (map[string][]byte, error)
	// ExtractTo streams the named file into w without holding it in memory and returns the number of
	// bytes written. It fails with ErrEntryTooLarge as soon as more than limit bytes have been produced
	// (counted while copying, the declared size is not trusted) and with ErrEntryNotFound if the name
	// is not in the archive. On error, w may already have received data.
	ExtractTo(name string, w io.Writer, limit int64) (int64, error)
	Close() error
}

// ErrEntryTooLarge is returned by ExtractTo when a file exceeds the limit.
var ErrEntryTooLarge = errors.New("archive entry exceeds the size limit")

// ErrEntryNotFound is returned by ExtractTo when a file is not in the archive.
var ErrEntryNotFound = errors.New("archive entry not found")

// copyLimited copies r to w and fails with ErrEntryTooLarge if r yields more than limit bytes.
func copyLimited(w io.Writer, r io.Reader, limit int64) (int64, error) {
	n, err := io.Copy(w, io.LimitReader(r, limit+1))
	if err == nil && n > limit {
		return n, ErrEntryTooLarge
	}
	return n, err
}

// OpenArchive opens the comic archive at p according to its format.
// Many CBR files are really ZIPs and vice versa, so the content signature wins over the extension.
func OpenArchive(p string, f Format) (Archive, error) {
	switch sniffArchive(p, f) {
	case CBZ:
		return openZip(p)
	case CBR:
		return openRar(p)
	case CB7:
		return open7z(p)
	}
	return nil, fmt.Errorf("%s is not an archive format", f)
}

// ---- ZIP ----

type zipArchive struct {
	rc    *zip.ReadCloser
	files map[string]*zip.File
	names []string
}

func openZip(p string) (*zipArchive, error) {
	rc, err := zip.OpenReader(p)
	if err != nil {
		return nil, err
	}
	return newZipArchive(rc), nil
}

func newZipArchive(rc *zip.ReadCloser) *zipArchive {
	a := &zipArchive{rc: rc, files: make(map[string]*zip.File, len(rc.File))}
	for _, f := range rc.File {
		if f.FileInfo().IsDir() {
			continue
		}
		a.files[f.Name] = f
		a.names = append(a.names, f.Name)
	}
	return a
}

func (a *zipArchive) Names() []string { return a.names }
func (a *zipArchive) Close() error    { return a.rc.Close() }

func (a *zipArchive) ReadFiles(names []string, limit int64) (map[string][]byte, error) {
	return a.ReadFilesBudget(names, limit, 0)
}

func (a *zipArchive) ReadFilesBudget(names []string, limit, budget int64) (map[string][]byte, error) {
	out := make(map[string][]byte, len(names))
	var total int64
	for _, n := range names {
		if budget > 0 && total >= budget {
			break
		}
		f, ok := a.files[n]
		if !ok || int64(f.UncompressedSize64) > limit {
			continue
		}
		data, err := readZipFile(f, limit)
		if err != nil {
			return out, fmt.Errorf("%s: %w", n, err)
		}
		out[n] = data
		total += int64(len(data))
	}
	return out, nil
}

func (a *zipArchive) ExtractTo(name string, w io.Writer, limit int64) (int64, error) {
	f, ok := a.files[name]
	if !ok {
		return 0, ErrEntryNotFound
	}
	if f.UncompressedSize64 > uint64(limit) {
		return 0, ErrEntryTooLarge
	}
	r, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer r.Close()
	return copyLimited(w, r, limit)
}

func readZipFile(f *zip.File, limit int64) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, limit))
}

// ---- RAR ----

type rarArchive struct {
	path  string
	names []string
}

func openRar(p string) (*rarArchive, error) {
	files, err := rardecode.List(p)
	if err != nil {
		return nil, err
	}
	a := &rarArchive{path: p}
	for _, f := range files {
		if !f.IsDir {
			a.names = append(a.names, f.Name)
		}
	}
	return a, nil
}

func (a *rarArchive) Names() []string { return a.names }
func (a *rarArchive) Close() error    { return nil }

func (a *rarArchive) ReadFiles(names []string, limit int64) (map[string][]byte, error) {
	return a.ReadFilesBudget(names, limit, 0)
}

func (a *rarArchive) ReadFilesBudget(names []string, limit, budget int64) (map[string][]byte, error) {
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}
	out := make(map[string][]byte, len(names))
	if len(want) == 0 {
		return out, nil
	}
	r, err := rardecode.OpenReader(a.path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var total int64
	for len(out) < len(want) && (budget <= 0 || total < budget) {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return out, err
		}
		if !want[h.Name] || h.IsDir || h.UnPackedSize > limit {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(r, limit))
		if err != nil {
			return out, fmt.Errorf("%s: %w", h.Name, err)
		}
		out[h.Name] = data
		total += int64(len(data))
	}
	return out, nil
}

func (a *rarArchive) ExtractTo(name string, w io.Writer, limit int64) (int64, error) {
	r, err := rardecode.OpenReader(a.path)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return 0, ErrEntryNotFound
		}
		if err != nil {
			return 0, err
		}
		if h.Name != name || h.IsDir {
			continue
		}
		if h.UnPackedSize > limit {
			return 0, ErrEntryTooLarge
		}
		return copyLimited(w, r, limit)
	}
}

// ---- 7z ----

type sevenZipArchive struct {
	rc    *sevenzip.ReadCloser
	files map[string]*sevenzip.File
	names []string
}

func open7z(p string) (*sevenZipArchive, error) {
	rc, err := sevenzip.OpenReader(p)
	if err != nil {
		return nil, err
	}
	a := &sevenZipArchive{rc: rc, files: make(map[string]*sevenzip.File, len(rc.File))}
	for _, f := range rc.File {
		if f.FileInfo().IsDir() {
			continue
		}
		a.files[f.Name] = f
		a.names = append(a.names, f.Name)
	}
	return a, nil
}

func (a *sevenZipArchive) Names() []string { return a.names }
func (a *sevenZipArchive) Close() error    { return a.rc.Close() }

func (a *sevenZipArchive) ReadFiles(names []string, limit int64) (map[string][]byte, error) {
	return a.ReadFilesBudget(names, limit, 0)
}

func (a *sevenZipArchive) ReadFilesBudget(names []string, limit, budget int64) (map[string][]byte, error) {
	out := make(map[string][]byte, len(names))
	var total int64
	for _, n := range names {
		if budget > 0 && total >= budget {
			break
		}
		f, ok := a.files[n]
		if !ok || int64(f.UncompressedSize) > limit {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return out, fmt.Errorf("%s: %w", n, err)
		}
		data, err := io.ReadAll(io.LimitReader(r, limit))
		r.Close()
		if err != nil {
			return out, fmt.Errorf("%s: %w", n, err)
		}
		out[n] = data
		total += int64(len(data))
	}
	return out, nil
}

func (a *sevenZipArchive) ExtractTo(name string, w io.Writer, limit int64) (int64, error) {
	f, ok := a.files[name]
	if !ok {
		return 0, ErrEntryNotFound
	}
	if f.UncompressedSize > uint64(limit) {
		return 0, ErrEntryTooLarge
	}
	r, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer r.Close()
	return copyLimited(w, r, limit)
}

// ---- helpers ----

// DefaultBatchBytes is the usual memory budget for reading pages from an archive in batches.
const DefaultBatchBytes = 256 << 20

// MaxPageBytes is the largest single page image taken out of a comic archive.
const MaxPageBytes = 64 << 20

// ReadEach reads the named files in batches of at most maxFiles files and about batchBytes bytes
// (whichever is reached first) and hands each file to fn, in the order of names: fn only ever
// receives the longest contiguous prefix of the remaining names that a batch returned, the rest is read
// again later. Only if a batch returns files but not the first remaining name (unusual RAR order) are the
// returned files delivered in names order, which may skip ahead. Only one batch is in memory at a time. Files larger
// than limit are not passed to fn but returned in skipped. fn's error aborts the reading.
func ReadEach(a Archive, names []string, limit, batchBytes int64, maxFiles int, fn func(name string, data []byte) error) (skipped []string, err error) {
	if maxFiles <= 0 {
		maxFiles = len(names)
	}
	pending := names
	for len(pending) > 0 {
		batch := pending[:min(maxFiles, len(pending))]
		files, err := a.ReadFilesBudget(batch, limit, batchBytes)
		if err != nil && len(files) == 0 {
			return skipped, err
		}
		if len(files) == 0 {
			// Nothing readable is left in this batch: all of it is too large or missing.
			skipped = append(skipped, batch...)
			pending = pending[len(batch):]
			continue
		}
		// Deliver only the longest contiguous prefix of pending that came back, so that fn sees
		// strict names order even if a RAR delivered an arbitrary subset. The rest is dropped and
		// read again in a later batch. If the prefix is empty (pending[0] did not come back although
		// other files did), deliver whatever came back in names order so that the loop progresses.
		n := 0
		for n < len(pending) {
			if _, ok := files[pending[n]]; !ok {
				break
			}
			n++
		}
		strict := n > 0
		if !strict {
			n = len(pending)
		}
		rest := make([]string, 0, len(pending))
		for i, name := range pending {
			data, ok := files[name]
			if !ok || (strict && i >= n) {
				rest = append(rest, name)
				continue
			}
			delete(files, name)
			if err := fn(name, data); err != nil {
				return skipped, err
			}
		}
		if err != nil {
			return skipped, err
		}
		pending = rest
	}
	return skipped, nil
}

// sniffArchive looks at the first bytes of the file to find the real archive type.
func sniffArchive(p string, fallback Format) Format {
	head, err := readHead(p, 8)
	if err != nil {
		return fallback
	}
	switch {
	case strings.HasPrefix(string(head), "PK\x03\x04"), strings.HasPrefix(string(head), "PK\x05\x06"):
		return CBZ
	case strings.HasPrefix(string(head), "Rar!\x1a\x07"):
		return CBR
	case strings.HasPrefix(string(head), "7z\xbc\xaf\x27\x1c"):
		return CB7
	}
	return fallback
}

var imageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true,
	".avif": true, ".jxl": true, ".bmp": true,
}

// IsImageName reports whether name looks like a page image inside an archive.
func IsImageName(name string) bool {
	base := path.Base(name)
	if strings.HasPrefix(base, ".") || strings.Contains(name, "__MACOSX/") {
		return false
	}
	return imageExts[strings.ToLower(path.Ext(base))]
}

// PageNames returns the page images of an archive in reading order (natural sort, so that
// "page2.jpg" comes before "page10.jpg").
func PageNames(a Archive) []string {
	var pages []string
	for _, n := range a.Names() {
		if IsImageName(n) {
			pages = append(pages, n)
		}
	}
	sort.SliceStable(pages, func(i, j int) bool { return NaturalLess(pages[i], pages[j]) })
	return pages
}

// NaturalLess compares strings case-insensitively, treating runs of digits as numbers.
func NaturalLess(a, b string) bool {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(ra) && j < len(rb) {
		ca, cb := ra[i], rb[j]
		if unicode.IsDigit(ca) && unicode.IsDigit(cb) {
			si := i
			for i < len(ra) && unicode.IsDigit(ra[i]) {
				i++
			}
			sj := j
			for j < len(rb) && unicode.IsDigit(rb[j]) {
				j++
			}
			na := strings.TrimLeft(string(ra[si:i]), "0")
			nb := strings.TrimLeft(string(rb[sj:j]), "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		if ca != cb {
			return ca < cb
		}
		i++
		j++
	}
	return len(ra)-i < len(rb)-j
}

// ArchiveKind returns the real archive type of the file at p (CBZ, CBR or CB7), judged by its
// content signature and falling back to f. OpenArchive uses the same rule.
func ArchiveKind(p string, f Format) Format { return sniffArchive(p, f) }
