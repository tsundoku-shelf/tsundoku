package library

import (
	"cmp"
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/nfo"
)

// Library is a library row as the scanner needs it.
type Library struct {
	ID int64
	// Root is the first folder of the library. Roots lists all folders; if it is empty, Root alone is
	// scanned. The folders act as one: same-named series folders in two roots are one series.
	Root  string
	Roots []string
	Kind  Kind
}

// roots returns the absolute folders of the library, in order and without duplicates.
func (l Library) roots() ([]string, error) {
	in := l.Roots
	if len(in) == 0 {
		in = []string{l.Root}
	}
	var out []string
	for _, r := range in {
		abs, err := filepath.Abs(r)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, abs) {
			out = append(out, abs)
		}
	}
	return out, nil
}

// Options control a single scan.
type Options struct {
	// Force re-reads every file instead of only new and changed ones.
	Force bool
	// SeriesID, if not 0, limits the scan to the folders of this series (see seriesScope). Such a scan
	// adds and updates books but never removes any, and it does not count as a scan of the library.
	SeriesID int64
	// Progress, if set, is called from the scanning goroutine as the scan advances.
	Progress func(Progress)
}

// Progress describes how far a running scan is.
type Progress struct {
	Phase string `json:"phase"` // walking, reading, cleanup, metadata; waiting (series scans, see Manager)
	Total int    `json:"total"`
	Done  int    `json:"done"`
}

// Result summarizes a finished scan.
type Result struct {
	Added     int `json:"added"`
	Updated   int `json:"updated"`
	Moved     int `json:"moved"`
	Removed   int `json:"removed"`
	Unchanged int `json:"unchanged"`
	Failed    int `json:"failed"` // files listed with a scan_error
	// Unreadable counts the files the walk met but could not stat.
	Unreadable int           `json:"unreadable"`
	Duration   time.Duration `json:"duration_ns"`

	// AddedIDs are the IDs of the books this scan added (not moved ones), for hooks such as format
	// conversion. Initial: it was the first scan of the library, which found its existing collection.
	AddedIDs []int64 `json:"-"`
	Initial  bool    `json:"-"`
}

// Scanner keeps the database in sync with the files of a library.
//
// A scan walks the library folder and only reads files that are new or whose size or
// modification time changed, so rescanning a large, mostly unchanged library costs little more
// than listing its folders. Files that disappeared and reappear elsewhere with the same content
// are treated as moved, so reading progress survives renames.
type Scanner struct {
	DB      *sql.DB
	DataDir string // thumbnails go to DataDir/covers
	Workers int    // parallel file readers; default: number of CPUs, at least 4
	Log     *slog.Logger
	// Gate, if set, is held for reading during a scan, so that a format conversion swaps a file
	// only while no scan of its library is walking the folder.
	Gate *Gate

	nfoCache sync.Map // author.nfo path -> cachedAuthorNFO

	// The file system calls whose failures a test has to fake; nil means the real ones.
	walkDir   func(root string, fn fs.WalkDirFunc) error
	entryInfo func(d fs.DirEntry) (fs.FileInfo, error)
	readNames func(dir string) ([]string, error)

	// writeMu lets the scans of different libraries take turns for the database's write lock. Each holds it
	// only for one short batch, so they interleave, but none of them waits out its busy_timeout on another.
	writeMu sync.Mutex
}

type cachedAuthorNFO struct {
	mtime int64
	nfo   *nfo.Author
}

// ErrLibraryUnavailable means the library folder is missing or unreadable. The scan is aborted
// without touching the database, so an unmounted drive does not wipe the library.
var ErrLibraryUnavailable = errors.New("library folder is not available")

type existingBook struct {
	id    int64
	path  string
	size  int64
	mtime int64
	hash  string
	// fp is the fingerprint of the metadata Tsundoku wrote into the file last (see writeback).
	fp     string
	number sql.NullFloat64
	title  string
}

type job struct {
	path   string
	root   string // the library folder the file is in
	rel    string // slash-separated, relative to that folder
	format media.Format
	size   int64
	mtime  int64
	bookID int64  // existing row for this path, 0 if new
	prevFP string // fingerprint of Tsundoku's own last write into the file, "" if there is none
}

type item struct {
	job
	pi    pathInfo
	meta  *media.Meta
	hash  string
	thumb []byte // encoded JPEG thumbnail; nil if the file has no usable cover
	color string // dominant colour of the cover ("#rrggbb"), "" if none
	err   error
	// ownWrite: the file's metadata is exactly what Tsundoku wrote itself, so the database is
	// authoritative and only the file's size, modification time and hash are taken over.
	ownWrite bool
}

// BookCoverPath is where the thumbnail of a book is stored.
func BookCoverPath(dataDir string, bookID int64) string {
	return filepath.Join(dataDir, "covers", "books", fmt.Sprintf("%d.jpg", bookID))
}

// BookOriginalCoverPath is where the cover of a book is kept in its original resolution when it came
// from a provider or an upload (the thumbnail is for the UI). It is what gets written into EPUB files.
func BookOriginalCoverPath(dataDir string, bookID int64) string {
	return filepath.Join(dataDir, "covers", "original", "books", fmt.Sprintf("%d", bookID))
}

// SeriesBannerPath is where the series picture (banner) is stored: a JPEG scaled to BannerWidth.
func SeriesBannerPath(dataDir string, seriesID int64) string {
	return filepath.Join(dataDir, "covers", "banners", fmt.Sprintf("%d.jpg", seriesID))
}

// BannerWidth is the width series pictures are scaled down to.
const BannerWidth = 1600

// SeriesCoverPath is where the thumbnail of a series' own cover image (cover.jpg in its folder) is stored.
func SeriesCoverPath(dataDir string, seriesID int64) string {
	return filepath.Join(dataDir, "covers", "series", fmt.Sprintf("%d.jpg", seriesID))
}

func (s *Scanner) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Scan synchronizes one library with its folder, or with Options.SeriesID the folders of one series of it.
func (s *Scanner) Scan(ctx context.Context, lib Library, opt Options) (Result, error) {
	start := time.Now()
	r := &scanRun{s: s, lib: lib, opt: opt}

	roots, err := lib.roots()
	if err != nil {
		return r.res, err
	}
	if s.Gate != nil {
		mu := s.Gate.For(lib.ID)
		mu.RLock()
		defer mu.RUnlock()
	}
	if err := r.prepare(ctx, roots); err != nil {
		return r.res, err
	}

	// 1. Walk the folders and find new and changed files.
	jobs, numberFixes, err := r.walk(ctx)
	if err != nil {
		return r.res, err
	}
	if err := s.applyNumberFixes(ctx, numberFixes); err != nil {
		return r.res, err
	}
	missing, takeMoved := r.goneBooks()
	authorNFOs := s.readAuthorNFOs(r.authorDirs)

	// 2. Read new and changed files and write them.
	r.w = &writer{s: s, lib: lib, authorDirs: r.authorDirs, authorIDs: map[string]int64{}, seriesIDs: map[string]int64{}}
	if err := r.readAndStore(ctx, jobs, authorNFOs, takeMoved); err != nil {
		return r.res, err
	}

	// 3. Remove files that are gone (none in a series scan), then series and authors that became empty.
	if err := r.cleanup(ctx, missing); err != nil {
		return r.res, err
	}

	// 4. Series and author metadata from NFO files, series cover images.
	if err := r.applyFolderMetadata(ctx, authorNFOs); err != nil {
		return r.res, err
	}
	r.res.Duration = time.Since(start)
	return r.res, nil
}

// scanRun is the state the phases of one Scan share.
type scanRun struct {
	s   *Scanner
	lib Library
	opt Options
	res Result

	existing   map[string]*existingBook // the books of the library before the scan, by path
	excl       exclusions
	starts     []scanStart       // what to walk
	seen       map[string]bool   // the files the walk found
	statErrs   map[string]error  // the files the walk met but could not stat
	roots      []string          // all folders of the library
	authorDirs map[string]string // author folder (relative) -> root where it was found first
	w          *writer
}

func (r *scanRun) progress(phase string, total, done int) {
	if r.opt.Progress != nil {
		r.opt.Progress(Progress{Phase: phase, Total: total, Done: done})
	}
}

// prepare loads what the database knows about the library, checks that its folders are there and works
// out what to walk.
func (r *scanRun) prepare(ctx context.Context, roots []string) error {
	r.roots = roots
	var lastScan sql.NullString
	if err := r.s.DB.QueryRowContext(ctx, `SELECT last_scan_at FROM libraries WHERE id = ?`, r.lib.ID).Scan(&lastScan); err != nil {
		return err
	}
	r.res.Initial = !lastScan.Valid
	var err error
	r.existing, err = r.s.loadBooks(ctx, r.lib.ID)
	if err != nil {
		return err
	}
	// Any folder that is missing or unexpectedly empty aborts the scan before anything is touched.
	for _, root := range roots {
		if st, err := os.Stat(root); err != nil || !st.IsDir() {
			return fmt.Errorf("%w: %s", ErrLibraryUnavailable, root)
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrLibraryUnavailable, err)
		}
		if len(entries) == 0 {
			// An empty mount point looks exactly like an unmounted drive. Refuse to delete
			// everything; an intentionally emptied library can be removed instead.
			prefix := withSeparator(root)
			for p := range r.existing {
				if strings.HasPrefix(p, prefix) {
					return fmt.Errorf("%w: %s is empty", ErrLibraryUnavailable, root)
				}
			}
		}
	}

	r.excl, err = r.s.loadExclusions(ctx, r.lib.ID)
	if err != nil {
		return err
	}

	// What to walk: the whole library folders, or the folders of one series.
	if r.opt.SeriesID != 0 {
		if r.starts, err = r.s.seriesScope(ctx, r.lib, roots, r.opt.SeriesID); err != nil {
			return err
		}
	} else {
		for _, root := range roots {
			r.starts = append(r.starts, scanStart{root: root, dir: root, recursive: true})
		}
	}
	return nil
}

// walk walks the folders and returns the new and changed files, and the corrections for unchanged ones.
func (r *scanRun) walk(ctx context.Context) ([]job, []numberFix, error) {
	r.progress("walking", 0, 0)
	var jobs []job
	var numberFixes []numberFix
	r.seen = make(map[string]bool, len(r.existing))
	r.authorDirs = map[string]string{}
	r.statErrs = map[string]error{}
	walkDir, entryInfo := r.s.walkDir, r.s.entryInfo
	if walkDir == nil {
		walkDir = filepath.WalkDir
	}
	if entryInfo == nil {
		entryInfo = fs.DirEntry.Info
	}
	for _, start := range r.starts {
		root := start.root
		if r.opt.SeriesID != 0 {
			// A folder of the series that is not (or no longer) there, e.g. in another library folder.
			if _, err := os.Lstat(start.dir); os.IsNotExist(err) {
				continue
			}
		}
		walkErr := walkDir(start.dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if p == root {
					return err
				}
				r.s.log().Warn("scan: skipping unreadable path", "path", p, "err", err)
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			name := d.Name()
			if p != root && ignoredName(name) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				if !start.recursive && p != start.dir {
					return fs.SkipDir
				}
				if r.lib.Kind == KindBook && p != root && !strings.Contains(rel, "/") {
					if _, ok := r.authorDirs[rel]; !ok {
						r.authorDirs[rel] = root
					}
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			format := media.DetectFormat(name)
			if format == "" {
				return nil
			}
			info, err := entryInfo(d)
			if err != nil {
				if r.opt.SeriesID != 0 || r.existing[p] == nil { // else goneBooks reports it
					r.s.log().Warn("scan: skipping unreadable file", "path", p, "err", err)
				}
				if !r.excl.paths[p] {
					r.statErrs[p] = err
				}
				return nil
			}
			if r.seen[p] {
				return nil
			}
			if r.excl.paths[p] {
				return nil // deleted by hand from a read-only library: stays on disk, stays hidden
			}
			r.seen[p] = true
			if len(r.seen)%1000 == 0 {
				r.progress("walking", 0, len(r.seen))
			}
			j := job{path: p, root: root, rel: rel, format: format, size: info.Size(), mtime: info.ModTime().UnixNano()}
			if e, ok := r.existing[p]; ok {
				if !r.opt.Force && e.size == j.size && e.mtime == j.mtime {
					r.res.Unchanged++
					if r.lib.Kind != KindBook {
						// Cheap correction of numbers stored from a wrong embedded value, and of titles
						// that lost their punctuation (" - ") in an earlier scan.
						pi := parsePath(r.lib.Kind, rel)
						fix := numberFix{id: e.id, path: p, old: e.number}
						if pi.NumberExplicit && pi.Number != nil && (!e.number.Valid || e.number.Float64 != *pi.Number) {
							fix.number, fix.setNumber = *pi.Number, true
						}
						if pi.Title != "" && pi.Title != e.title && nameKey(pi.Title) == nameKey(e.title) {
							fix.title, fix.setTitle = pi.Title, true
						}
						if fix.setNumber || fix.setTitle {
							numberFixes = append(numberFixes, fix)
						}
					}
					return nil
				}
				j.bookID = e.id
				j.prevFP = e.fp
			}
			jobs = append(jobs, j)
			return nil
		})
		if walkErr != nil {
			return nil, nil, walkErr
		}
	}
	// Counted after the walk: a path two starts met counts once, and not at all if one of them could read it.
	for p := range r.statErrs {
		if !r.seen[p] {
			r.res.Unreadable++
		}
	}
	return jobs, numberFixes, nil
}

// goneBooks returns the books to remove because their files are gone (no longer listed, see dirLister), and
// takeMoved, which hands out the gone book with a given content and takes it off that list: it was moved.
func (r *scanRun) goneBooks() (map[string]*existingBook, func(hash string) *existingBook) {
	// Files that are gone. They may show up among the new files under another name (moved).
	missing := map[string]*existingBook{}
	missingByHash := map[string]*existingBook{}
	var takeMoved func(hash string) *existingBook // the gone book with this content, which is then used up
	files := r.s.newDirLister(r.roots, r.excl.paths)
	if r.opt.SeriesID == 0 {
		kept := 0
		for p, e := range r.existing {
			if r.seen[p] {
				continue
			}
			// Not seen is not the same as gone: on some mounts a file that is there cannot be stat'ed now and then.
			there, err := files.stillThere(p)
			if !there {
				missing[p] = e
				continue
			}
			if kept++; kept <= maxKeptWarnings {
				r.s.log().Warn("scan: file is listed but cannot be read, keeping the book",
					"path", p, "err", cmp.Or(r.statErrs[p], err))
			}
		}
		if kept > maxKeptWarnings {
			r.s.log().Warn("scan: more files are listed but cannot be read, keeping their books",
				"library", r.lib.ID, "total", kept, "not_logged", kept-maxKeptWarnings)
		}
		for _, e := range missing {
			if e.hash != "" {
				missingByHash[e.hash] = e
			}
		}
		takeMoved = func(hash string) *existingBook {
			m, ok := missingByHash[hash]
			if !ok {
				return nil
			}
			delete(missingByHash, hash)
			delete(missing, m.path)
			return m
		}
	} else {
		// A series scan has not seen most of the library, and it never removes a book: missing stays empty.
		takeMoved = movedFinder(r.existing, r.seen, files)
	}
	return missing, takeMoved
}

// readAndStore reads new and changed files in parallel and writes them from this goroutine in batches. A
// transaction is only open while a batch that is read already is written: the readers are slow, and a write
// transaction held meanwhile would lock out every other writer (other libraries' scans, metadata jobs) until
// their busy_timeout runs out.
func (r *scanRun) readAndStore(ctx context.Context, jobs []job, authorNFOs map[string]*nfo.Author, takeMoved func(hash string) *existingBook) error {
	r.progress("reading", len(jobs), 0)

	type entry struct {
		it           item
		moved, isNew bool
		hidden       bool // an excluded file under a new name: only remembered
		id           int64
	}
	var batch []entry
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := r.w.run(ctx, func() error {
			clear(r.w.authorIDs)
			for i := range batch {
				e := &batch[i]
				if e.hidden {
					// A hidden file that was renamed or moved: remember the new path, so later scans skip it unread.
					if _, err := r.w.tx.ExecContext(ctx, `
						INSERT OR IGNORE INTO book_exclusions (library_id, path, file_hash) VALUES (?, ?, ?)`,
						r.lib.ID, e.it.path, e.it.hash); err != nil {
						return err
					}
					continue
				}
				id, err := r.w.store(ctx, e.it)
				if err != nil {
					return fmt.Errorf("store %s: %w", e.it.path, err)
				}
				e.id = id
			}
			return nil
		})
		if err != nil {
			return err
		}
		// Counted only now that the batch is committed.
		for _, e := range batch {
			switch {
			case e.hidden:
			case e.moved:
				r.res.Moved++
			case e.isNew:
				r.res.Added++
				r.res.AddedIDs = append(r.res.AddedIDs, e.id)
			default:
				r.res.Updated++
			}
		}
		batch = batch[:0]
		return nil
	}

	// If writing fails, the readers still wait to hand over files: stop them, and wait until they are done
	// so that none reads on after the scan has returned.
	readCtx, stopReading := context.WithCancel(ctx)
	items := r.s.readAll(readCtx, r.lib.Kind, jobs, authorNFOs)
	defer func() {
		stopReading()
		for range items {
		}
	}()
	done := 0
	for it := range items {
		done++
		if done%50 == 0 || done == len(jobs) {
			r.progress("reading", len(jobs), done)
		}
		if it.err != nil {
			r.res.Failed++
			r.s.log().Warn("scan: could not read file", "path", it.path, "err", it.err)
		}
		e := entry{it: it}
		if it.bookID == 0 && it.hash != "" {
			if m := takeMoved(it.hash); m != nil {
				e.it.bookID = m.id
				e.moved = true
			}
		}
		e.isNew = e.it.bookID == 0
		e.hidden = e.isNew && it.hash != "" && r.excl.hashes[it.hash]
		batch = append(batch, e)
		if len(batch) >= batchSize {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return flush()
}

// cleanup removes the books whose files are gone, then series and authors that became empty.
func (r *scanRun) cleanup(ctx context.Context, missing map[string]*existingBook) error {
	r.progress("cleanup", len(missing), 0)
	gone := make([]*existingBook, 0, len(missing))
	for _, e := range missing {
		gone = append(gone, e)
	}
	for len(gone) > 0 {
		chunk := gone[:min(len(gone), batchSize)]
		gone = gone[len(chunk):]
		if err := r.w.run(ctx, func() error {
			for _, e := range chunk {
				if _, err := r.w.tx.ExecContext(ctx, `DELETE FROM books WHERE id = ?`, e.id); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		for _, e := range chunk {
			os.Remove(BookCoverPath(r.s.DataDir, e.id))
			os.Remove(BookOriginalCoverPath(r.s.DataDir, e.id))
			r.res.Removed++
		}
	}
	return r.w.run(ctx, func() error {
		// Series earlier scans made of author folders ("_oneshots/Author/Title") go, also when the files did
		// not change and so were not read again.
		if r.lib.Kind == KindBook {
			if n, rm, err := RepairAuthorSeries(ctx, r.w.tx, r.s.DataDir, r.lib.ID); err != nil {
				return err
			} else if n > 0 {
				r.s.log().Info("scan: books taken out of author-named series", "library", r.lib.ID, "books", n, "series", rm)
			}
		}
		return r.w.removeOrphans(ctx)
	})
}

// applyFolderMetadata applies the NFO files and cover images of series and author folders, and records
// that the library was scanned.
func (r *scanRun) applyFolderMetadata(ctx context.Context, authorNFOs map[string]*nfo.Author) error {
	r.progress("metadata", 0, 0)
	var inScope func(folder string) bool // nil: every series folder
	if r.opt.SeriesID != 0 {
		inScope = func(folder string) bool { return inStarts(r.starts, folder) }
	}
	if err := r.w.applySeriesNFOs(ctx, r.opt.Force, inScope); err != nil {
		return err
	}
	if r.opt.SeriesID == 0 || r.res.Added+r.res.Updated+r.res.Moved > 0 {
		if err := r.w.generateBanners(ctx); err != nil {
			return err
		}
		if err := r.w.focusBanners(ctx); err != nil {
			return err
		}
	}
	// Portraits in the author folders are read and scaled outside the transaction.
	portraits, err := r.w.readAuthorPortraits(ctx, authorNFOs, r.opt.Force)
	if err != nil {
		return err
	}
	return r.w.run(ctx, func() error {
		if err := r.w.applyAuthorNFOs(ctx, authorNFOs, r.opt.Force); err != nil {
			return err
		}
		if err := r.w.applyAuthorPortraits(ctx, portraits); err != nil {
			return err
		}
		if r.opt.SeriesID != 0 {
			return nil // only a scan of the whole library counts
		}
		_, err := r.w.tx.ExecContext(ctx, `UPDATE libraries SET last_scan_at = datetime('now') WHERE id = ?`, r.lib.ID)
		return err
	})
}

// IgnoredName reports whether the scanner skips a file or folder of this name.
func IgnoredName(name string) bool { return ignoredName(name) }

func ignoredName(name string) bool {
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "._") {
		return true
	}
	switch name {
	case "@eaDir", "#recycle", "$RECYCLE.BIN", "System Volume Information", "lost+found", "__MACOSX":
		return true
	}
	return false
}

type numberFix struct {
	id        int64
	path      string
	old       sql.NullFloat64
	number    float64
	setNumber bool
	title     string
	setTitle  bool
}

// applyNumberFixes sets the number of unchanged files whose file name holds a clear number that
// differs from the stored one (a wrong embedded number was taken over by an earlier scan), and the
// title where the stored one only differs from the file name's in punctuation. Values that were
// edited by hand, locked, or written by a provider are left alone.
func (s *Scanner) applyNumberFixes(ctx context.Context, fixes []numberFix) error {
	const free = `
		  AND series_manual = 0
		  AND NOT EXISTS (SELECT 1 FROM book_locked_fields WHERE book_id = books.id AND field = ?)
		  AND NOT EXISTS (SELECT 1 FROM metadata_field_sources WHERE target_type = 'book' AND target_id = books.id AND field = ?)`
	for _, f := range fixes {
		if f.setNumber {
			res, err := s.execWrite(ctx, `
				UPDATE books SET number = ?, updated_at = datetime('now'), writeback_fp = NULL, writeback_spec = NULL
				WHERE id = ?`+free, f.number, f.id, "number", "number")
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				s.log().Info("scan: corrected number from the file name", "path", f.path, "stored", f.old.Float64, "file_name", f.number)
			}
		}
		if f.setTitle {
			res, err := s.execWrite(ctx, `
				UPDATE books SET title = ?, updated_at = datetime('now'), writeback_fp = NULL, writeback_spec = NULL
				WHERE id = ?`+free, f.title, f.id, "title", "title")
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				s.log().Info("scan: corrected title from the file name", "path", f.path, "title", f.title)
			}
		}
	}
	return nil
}

// execWrite runs one write statement, taking its turn among the scans and trying again when another
// writer holds the database for longer than busy_timeout.
func (s *Scanner) execWrite(ctx context.Context, q string, args ...any) (sql.Result, error) {
	for attempt := 0; ; attempt++ {
		s.writeMu.Lock()
		res, err := s.DB.ExecContext(ctx, q, args...)
		s.writeMu.Unlock()
		if err == nil || !isBusy(err) || attempt+1 >= writeAttempts {
			return res, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 100 * time.Millisecond):
		}
	}
}

// exclusions are the files of a library that a person deleted from Tsundoku (book_exclusions).
type exclusions struct {
	paths  map[string]bool
	hashes map[string]bool
}

func (s *Scanner) loadExclusions(ctx context.Context, libID int64) (exclusions, error) {
	ex := exclusions{paths: map[string]bool{}, hashes: map[string]bool{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT path, COALESCE(file_hash, '') FROM book_exclusions WHERE library_id = ?`, libID)
	if err != nil {
		return ex, err
	}
	defer rows.Close()
	for rows.Next() {
		var p, h string
		if err := rows.Scan(&p, &h); err != nil {
			return ex, err
		}
		ex.paths[p] = true
		if h != "" {
			ex.hashes[h] = true
		}
	}
	return ex, rows.Err()
}

func (s *Scanner) loadBooks(ctx context.Context, libID int64) (map[string]*existingBook, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, path, size_bytes, COALESCE(mtime, 0), COALESCE(file_hash, ''), COALESCE(writeback_fp, ''), number, title
		 FROM books WHERE library_id = ?`, libID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*existingBook{}
	for rows.Next() {
		e := &existingBook{}
		if err := rows.Scan(&e.id, &e.path, &e.size, &e.mtime, &e.hash, &e.fp, &e.number, &e.title); err != nil {
			return nil, err
		}
		out[e.path] = e
	}
	return out, rows.Err()
}

// readAuthorNFOs reads author.nfo from the author folders of a book library. Results are cached by
// modification time, so unchanged files are not parsed again on the next scan.
func (s *Scanner) readAuthorNFOs(dirs map[string]string) map[string]*nfo.Author {
	out := map[string]*nfo.Author{}
	for dir, root := range dirs {
		p := filepath.Join(root, filepath.FromSlash(dir), nfo.AuthorFile)
		st, err := os.Stat(p)
		if err != nil {
			s.nfoCache.Delete(p)
			continue
		}
		mt := st.ModTime().UnixNano()
		if c, ok := s.nfoCache.Load(p); ok && c.(cachedAuthorNFO).mtime == mt {
			out[dir] = c.(cachedAuthorNFO).nfo
			continue
		}
		a, err := nfo.ReadAuthor(filepath.Dir(p))
		if err != nil {
			s.log().Warn("scan: invalid author.nfo", "path", p, "err", err)
			continue
		}
		if a != nil {
			a.Name = strings.TrimSpace(a.Name)
		}
		s.nfoCache.Store(p, cachedAuthorNFO{mtime: mt, nfo: a})
		out[dir] = a
	}
	return out
}

// readAll reads files with a pool of workers. The returned channel is closed when all jobs are
// done or ctx is cancelled.
func (s *Scanner) readAll(ctx context.Context, kind Kind, jobs []job, authorNFOs map[string]*nfo.Author) <-chan item {
	workers := s.Workers
	if workers <= 0 {
		workers = max(runtime.NumCPU(), 4)
	}
	in := make(chan job)
	out := make(chan item, workers*2)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range in {
				it := readItem(kind, j, authorNFOs)
				select {
				case out <- it:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(in)
		for _, j := range jobs {
			select {
			case in <- j:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(out)
	}()
	return out
}

func readItem(kind Kind, j job, authorNFOs map[string]*nfo.Author) item {
	it := item{job: j, pi: parsePath(kind, j.rel)}
	it.hash, _ = quickHash(j.path, j.size)
	it.meta, it.err = media.Read(j.path, j.format)
	if it.meta != nil {
		it.pi.reconcileAuthors(kind, it.meta.Authors)
	}
	if a := authorNFOs[it.pi.AuthorDir]; a != nil && a.Name != "" {
		it.pi.Author = a.Name
	}
	if it.err == nil && j.prevFP != "" && media.Fingerprint(it.meta) == j.prevFP {
		it.ownWrite = true
	}
	if len(it.meta.Cover) > 0 {
		it.thumb, _ = media.Thumbnail(it.meta.Cover)
		if it.thumb != nil {
			it.color = media.DominantColor(it.thumb)
		}
		it.meta.Cover = nil // free memory early
	}
	return it
}

// QuickHash fingerprints a file by its size and its first and last 64 KiB; see the scanner. Writers
// that change a file call it to keep the stored fingerprint current.
func QuickHash(p string, size int64) (string, error) { return quickHash(p, size) }

// quickHash fingerprints a file by its size and its first and last 64 KiB. It is cheap even for
// huge files and good enough to recognize a moved file.
func quickHash(p string, size int64) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	var sz [8]byte
	binary.LittleEndian.PutUint64(sz[:], uint64(size))
	h.Write(sz[:])
	const chunk = 64 << 10
	if _, err := io.Copy(h, io.LimitReader(f, chunk)); err != nil {
		return "", err
	}
	if size > 2*chunk {
		if _, err := f.Seek(-chunk, io.SeekEnd); err != nil {
			return "", err
		}
		if _, err := io.Copy(h, f); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
