package convert

import (
	"archive/zip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

const (
	// readBatch is how many pages are read from an archive at once at most. RAR archives are read
	// sequentially, so a batch is much cheaper than single files, but a batch is held in memory.
	readBatch = 48

	// PDF pages are rendered at 200 dpi, at most 2000 pixels high.
	pdfDPI    = "200"
	pdfHeight = "2000"
	// pdfWidth bounds the width too, so an odd aspect ratio cannot make a huge image (double-page
	// spreads stay at full height).
	pdfWidth = "4000"
	// pdfChunk is how many pages one mutool run renders, so the disk budget is checked in between.
	pdfChunk = 50
)

// Limits for reading comic archives. They are variables so tests can lower them.
var (
	// maxPage is the largest page taken out of an archive.
	maxPage int64 = media.MaxPageBytes
	// batchBytes bounds the uncompressed bytes of pages held in memory at once.
	batchBytes int64 = media.DefaultBatchBytes
	// maxTotalBytes and maxTotalPages bound what one archive may unpack to (zip bombs).
	maxTotalBytes int64 = 8 << 30
	maxTotalPages       = 10000
	// maxPDFPages refuses PDFs with more pages; maxPDFBytes bounds the rendered images on disk.
	maxPDFPages       = 10000
	maxPDFBytes int64 = 2 << 30
)

// convertComic repacks a CBR or CB7 into a CBZ, or renders a PDF into one.
func (s *Service) convertComic(ctx context.Context, t *task) (string, error) {
	out := filepath.Join(t.tmp, "out.cbz")
	switch t.srcFmt {
	case string(media.CBR), string(media.CB7):
		extra, err := s.comicInfoFor(ctx, t)
		if err != nil {
			return "", err
		}
		pages, err := repackComic(ctx, t.src, media.Format(t.srcFmt), out, extra)
		if err != nil {
			return "", err
		}
		t.expectPages = pages
		return out, nil
	case string(media.PDF):
		return out, s.renderPDF(ctx, t, out)
	}
	return "", fmt.Errorf("cannot convert %s files into %s", t.srcFmt, t.lib.target)
}

// repackComic copies the pages of the CBR or CB7 at src into a CBZ at dst: images stored (they are
// compressed already), natural page order, ComicInfo.xml kept. Everything else in the archive (thumbnail
// caches, __MACOSX, text files) is left out. If the archive has no ComicInfo.xml, fallback (may be nil)
// is written instead. It returns the number of pages.
func repackComic(ctx context.Context, src string, f media.Format, dst string, fallback []byte) (int, error) {
	a, err := media.OpenArchive(src, f)
	if err != nil {
		return 0, fmt.Errorf("opening the archive: %w", err)
	}
	defer a.Close()
	pages := media.PageNames(a)
	if len(pages) == 0 {
		return 0, errors.New("the archive contains no images")
	}

	var info []byte
	if name := comicInfoName(a.Names()); name != "" {
		files, err := a.ReadFiles([]string{name}, 4<<20)
		if err != nil {
			return 0, fmt.Errorf("reading ComicInfo.xml: %w", err)
		}
		info = files[name]
	}
	if len(info) == 0 {
		info = fallback
	}

	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	ok := false
	defer func() {
		if !ok {
			out.Close()
			os.Remove(dst)
		}
	}()
	zw := zip.NewWriter(out)
	now := time.Now()
	put := func(name string, data []byte, method uint16) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: now})
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	if len(info) > 0 {
		if err := put("ComicInfo.xml", info, zip.Deflate); err != nil {
			return 0, err
		}
	}
	seen := map[string]bool{"comicinfo.xml": true}
	if len(pages) > maxTotalPages {
		return 0, fmt.Errorf("the archive has too many pages (%d, limit %d)", len(pages), maxTotalPages)
	}
	var total int64
	skipped, err := media.ReadEach(a, pages, maxPage, batchBytes, readBatch, func(n string, data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		total += int64(len(data))
		if total > maxTotalBytes {
			return fmt.Errorf("the archive unpacks to more than %d MiB", maxTotalBytes>>20)
		}
		name := cleanEntry(n)
		if name == "" || seen[strings.ToLower(name)] {
			return fmt.Errorf("page %q has an unusable or duplicate name", n)
		}
		seen[strings.ToLower(name)] = true
		return put(name, data, zip.Store)
	})
	if err != nil {
		return 0, fmt.Errorf("reading pages: %w", err)
	}
	if len(skipped) > 0 {
		return 0, fmt.Errorf("page %q could not be read (larger than %d MiB?)", skipped[0], maxPage>>20)
	}
	if err := zw.Close(); err != nil {
		return 0, err
	}
	if err := out.Sync(); err != nil {
		return 0, err
	}
	if err := out.Close(); err != nil {
		return 0, err
	}
	ok = true
	return len(pages), nil
}

// comicInfoName finds ComicInfo.xml in an archive, the one closest to the root first.
func comicInfoName(names []string) string {
	best := ""
	for _, n := range names {
		if strings.EqualFold(path.Base(n), "ComicInfo.xml") && (best == "" || len(n) < len(best)) {
			best = n
		}
	}
	return best
}

// cleanEntry makes an archive member name safe and uniform for the ZIP: forward slashes, relative,
// without "." and ".." parts. "" if nothing is left.
func cleanEntry(n string) string {
	n = strings.ReplaceAll(n, "\\", "/")
	var parts []string
	for _, p := range strings.Split(n, "/") {
		if p != "" && p != "." && p != ".." {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "/")
}

// renderPDF renders every page of a PDF with mutool and packs the images into a CBZ.
func (s *Service) renderPDF(ctx context.Context, t *task, dst string) error {
	extra, err := s.comicInfoFor(ctx, t)
	if err != nil {
		return err
	}
	dir := filepath.Join(t.tmp, "pages")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	exts := []string{".png"}
	if s.mutoolJPEG(ctx) {
		exts = []string{".jpg", ".png"} // JPEG is far smaller; PNG is the fallback if the build rejects it
	}
	var want sql.NullInt64
	_ = s.DB.QueryRowContext(ctx, `SELECT page_count FROM books WHERE id = ?`, t.bookID).Scan(&want)
	count := s.pdfPageCount(ctx, t.src)
	if count <= 0 && want.Valid {
		count = int(want.Int64)
	}
	if count <= 0 {
		return errors.New("could not determine the page count of the PDF")
	}
	if count > maxPDFPages {
		return fmt.Errorf("PDF has too many pages (%d, limit %d)", count, maxPDFPages)
	}
	var pages []string
	var lastErr error
	for _, ext := range exts {
		_ = os.RemoveAll(dir)
		_ = os.MkdirAll(dir, 0o755)
		lastErr = nil
		for from := 1; from <= count; from += pdfChunk {
			to := min(from+pdfChunk-1, count)
			_, lastErr = s.runTool(ctx, toolMutool, "draw", "-q", "-r", pdfDPI, "-w", pdfWidth, "-h", pdfHeight,
				"-o", filepath.Join(dir, "page-%04d"+ext), t.src, fmt.Sprintf("%d-%d", from, to))
			if lastErr != nil {
				break
			}
			size, err := dirBytes(dir)
			if err != nil {
				return err
			}
			if size > maxPDFBytes {
				return fmt.Errorf("PDF renders to more than %d MiB", maxPDFBytes>>20)
			}
		}
		if lastErr != nil && !errors.Is(lastErr, ErrToolMissing) && ctx.Err() == nil {
			continue
		}
		if lastErr != nil {
			return lastErr
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		pages = pages[:0]
		for _, e := range entries {
			if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ext) {
				pages = append(pages, e.Name())
			}
		}
		if len(pages) > 0 {
			break
		}
		lastErr = errors.New("mutool rendered no pages")
	}
	if len(pages) == 0 {
		return lastErr
	}
	sort.Slice(pages, func(i, j int) bool { return media.NaturalLess(pages[i], pages[j]) })

	// Expect at least as many pages as the scan counted.
	if want.Valid && int64(len(pages)) < want.Int64 {
		return fmt.Errorf("mutool rendered %d of %d pages", len(pages), want.Int64)
	}
	t.expectPages = len(pages)

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			out.Close()
			os.Remove(dst)
		}
	}()
	zw := zip.NewWriter(out)
	now := time.Now()
	if len(extra) > 0 {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: "ComicInfo.xml", Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		if _, err := w.Write(extra); err != nil {
			return err
		}
	}
	for _, name := range pages {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: now})
		if err != nil {
			f.Close()
			return err
		}
		_, err = io.Copy(w, f)
		f.Close()
		if err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	ok = true
	return os.RemoveAll(dir)
}

// pdfPageCount asks mutool for the page count of a PDF; 0 if unknown.
func (s *Service) pdfPageCount(ctx context.Context, src string) int {
	out, err := s.runTool(ctx, toolMutool, "show", src, "trailer/Root/Pages/Count")
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(out.Stdout))
	return n
}

// dirBytes is the total size of the files in dir.
func dirBytes(dir string) (int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() {
			total += info.Size()
		}
	}
	return total, nil
}

// mutoolJPEG reports whether the installed mutool can write JPEG files. Detected once from its usage
// text; a mutool that is not installed (or does not list JPEG) answers false.
func (s *Service) mutoolJPEG(ctx context.Context) bool {
	s.jpegOnce.Do(func() {
		out, _ := s.runTool(ctx, toolMutool, "draw")
		usage := strings.ToLower(out.Stdout + out.Stderr)
		s.jpeg = strings.Contains(usage, "jpeg") || strings.Contains(usage, "jpg")
	})
	return s.jpeg
}

// comicInfoFor builds a ComicInfo.xml from what the database knows about the book. It is used when
// the source has none (PDFs never do). nil if there is nothing to say.
func (s *Service) comicInfoFor(ctx context.Context, t *task) ([]byte, error) {
	e, err := s.embedFor(ctx, t.bookID, t.lib.kind)
	if err != nil {
		return nil, err
	}
	return media.NewComicInfoXML(e)
}

func (s *Service) embedFor(ctx context.Context, bookID int64, kind library.Kind) (*media.Embed, error) {
	var (
		title                                               string
		number                                              sql.NullFloat64
		summary, release, publisher, lang, age, sTitle, dir sql.NullString
		year                                                sql.NullInt64
		total                                               sql.NullInt64
	)
	err := s.DB.QueryRowContext(ctx, `
		SELECT b.title, b.number, b.summary, b.release_date, b.publisher, b.language, b.age_rating, b.year,
		       s.title, s.reading_direction, s.total_volumes
		FROM books b LEFT JOIN series s ON s.id = b.series_id WHERE b.id = ?`, bookID).
		Scan(&title, &number, &summary, &release, &publisher, &lang, &age, &year, &sTitle, &dir, &total)
	if err != nil {
		return nil, err
	}
	e := &media.Embed{
		Title: title, Series: sTitle.String, Summary: summary.String, Publisher: publisher.String,
		ReleaseDate: release.String, Language: lang.String, AgeRating: age.String,
		ReadingDirection: dir.String, MangaVolume: kind == library.KindManga,
	}
	if number.Valid {
		n := number.Float64
		e.Number = &n
	}
	if year.Valid {
		e.Year = int(year.Int64)
	}
	if total.Valid {
		e.Count = int(total.Int64)
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT a.name, ba.role FROM book_authors ba JOIN authors a ON a.id = ba.author_id
		WHERE ba.book_id = ? ORDER BY a.name`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p media.EmbedPerson
		if err := rows.Scan(&p.Name, &p.Role); err != nil {
			return nil, err
		}
		e.Authors = append(e.Authors, p)
	}
	return e, rows.Err()
}
