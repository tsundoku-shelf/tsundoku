package requests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Importing a finished download into a managed library. See docs/requests.md, "Stage 4".

// Details the importer writes; the web UI shows translations for the first parts.
const (
	DetailImportedInto    = "Imported into "
	DetailAlreadyInLib    = "already in library"
	DetailNoImportLibrary = "No library to import into for "
	DetailImportRetry     = "import postponed, trying again"
)

const (
	importEvery     = 30 * time.Second // how often the worker looks for downloads to import
	importRetryWait = time.Minute      // wait after a failure that may pass
	importMaxTries  = 5                // transient failures before the request fails
)

// maxExtract is the largest file streamed out of a ZIP, RAR or 7z onto disk. The data is never held in
// memory, so the bound only protects the disk (a bomb with a fake size): 4 GiB leaves room for large
// comic or audio-free ebook releases. Variable so that tests can lower it.
var maxExtract int64 = 4 << 30

// linkFile creates a hard link; replaced in tests.
var linkFile = os.Link

// importError is a failure with a text for people. Transient ones may pass and are retried.
type importError struct {
	msg       string
	transient bool
}

func (e *importError) Error() string { return e.msg }

func fail(format string, args ...any) error { return &importError{msg: fmt.Sprintf(format, args...)} }
func transient(format string, args ...any) error {
	return &importError{msg: fmt.Sprintf(format, args...), transient: true}
}

const mappingHint = "Check the path mapping of the download client (Settings, Downloads): the client's folder must be mapped to the same folder as Tsundoku sees it."

// importer state of the Service.
type importState struct {
	mu      sync.Mutex
	running map[int64]bool
	tries   map[int64]int
	notYet  map[int64]time.Time
	kick    chan struct{}
	// beforeClaim, if set, runs after the files are placed and right before the request is claimed (tests).
	beforeClaim func(r *Request)
}

// errNotImporting says the request left "importing" while the importer was at it (cancelled, removed,
// reset); the importer then leaves it alone.
var errNotImporting = errors.New("request is no longer importing")

// stillImporting re-reads the request and reports errNotImporting if it is not "importing" anymore.
func (s *Service) stillImporting(ctx context.Context, id int64) error {
	cur, err := s.Store.Request(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return errNotImporting
	}
	if err != nil {
		return transient("reading the request failed: %v", err)
	}
	if cur.Status != StatusImporting {
		return errNotImporting
	}
	return nil
}

func (s *Service) importWake() chan struct{} { return s.wake(&s.imp.kick) }

// KickImport wakes the import worker, for instance after a retry was asked for. Safe on a nil Service.
func (s *Service) KickImport() {
	if s == nil {
		return
	}
	signal(s.importWake())
}

func (s *Service) importLoop(ctx context.Context) {
	for ctx.Err() == nil {
		s.ImportDue(ctx)
		sleep(ctx, importEvery, s.importWake())
	}
}

// ImportDue imports every request whose download is complete, one after the other.
func (s *Service) ImportDue(ctx context.Context) {
	list, err := s.Store.Importing(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("requests: listing imports failed", "err", err)
		}
		return
	}
	slices.Reverse(list) // oldest first
	for _, r := range list {
		if ctx.Err() != nil {
			return
		}
		s.imp.mu.Lock()
		wait := s.imp.notYet[r.ID]
		s.imp.mu.Unlock()
		if s.now().Before(wait) {
			continue
		}
		s.ImportOne(ctx, r)
	}
}

// ImportOne imports one request that is "importing" and records the result: available, failed, or
// (for a failure that may pass) importing with a note until the next try.
func (s *Service) ImportOne(ctx context.Context, r *Request) {
	s.imp.mu.Lock()
	if s.imp.running == nil {
		s.imp.running, s.imp.tries, s.imp.notYet = map[int64]bool{}, map[int64]int{}, map[int64]time.Time{}
	}
	if s.imp.running[r.ID] {
		s.imp.mu.Unlock()
		return
	}
	s.imp.running[r.ID] = true
	s.imp.mu.Unlock()
	defer func() {
		s.imp.mu.Lock()
		delete(s.imp.running, r.ID)
		s.imp.mu.Unlock()
	}()

	res, err := s.doImport(ctx, r)
	if ctx.Err() != nil {
		return
	}
	if errors.Is(err, errNotImporting) {
		// Cancelled (or reset) before anything was placed: nothing to record, nothing to undo.
		slog.Info("requests: import skipped, the request is no longer importing", "request", r.ID)
		s.imp.mu.Lock()
		delete(s.imp.tries, r.ID)
		delete(s.imp.notYet, r.ID)
		s.imp.mu.Unlock()
		return
	}
	var ie *importError
	if err != nil && !errors.As(err, &ie) {
		ie = &importError{msg: err.Error(), transient: true}
	}
	s.imp.mu.Lock()
	defer s.imp.mu.Unlock()
	switch {
	case ie != nil && ie.transient && s.imp.tries[r.ID]+1 < importMaxTries:
		s.imp.tries[r.ID]++
		s.imp.notYet[r.ID] = s.now().Add(importRetryWait)
		_ = s.Store.SetImportDetail(ctx, r.ID, DetailImportRetry+": "+ie.msg)
		slog.Warn("requests: import postponed", "request", r.ID, "err", ie.msg)
	case ie != nil:
		delete(s.imp.tries, r.ID)
		delete(s.imp.notYet, r.ID)
		slog.Warn("requests: import failed", "request", r.ID, "err", ie.msg)
		_ = s.Store.Fail(ctx, r.ID, ie.msg)
	default:
		delete(s.imp.tries, r.ID)
		delete(s.imp.notYet, r.ID)
		if s.imp.beforeClaim != nil {
			s.imp.beforeClaim(r)
		}
		// Claim the request first: only if it is still "importing" does the import count.
		if err := s.Store.Imported(ctx, r.ID, res.seriesID, res.bookID, res.detail); err != nil {
			if errors.Is(err, ErrConflict) {
				s.undoImport(ctx, r, res)
			} else {
				slog.Warn("requests: recording an import failed", "request", r.ID, "err", err)
			}
			return
		}
		// The import is ours now: metadata lookup and conversion only for a request that stays imported.
		// The names of the placed files are settled once the metadata is known (organise.Settle).
		for _, b := range res.placed {
			if _, err := s.Store.DB.ExecContext(ctx, `UPDATE books SET named_path = path, naming_since = ? WHERE id = ?`, s.now().Unix(), b.id); err != nil {
				slog.Warn("requests: noting the name of an imported file failed", "request", r.ID, "book", b.id, "err", err)
			}
		}
		for _, b := range res.placed {
			s.pinMetadata(ctx, r, b.id, b.series)
		}
		// Convert what was placed into the library's target format, in the background: the import is done
		// now and does not wait for it. The book keeps its ID, so the request stays linked to it.
		if s.Convert != nil && len(res.placed) > 0 {
			ids := make([]int64, 0, len(res.placed))
			for _, b := range res.placed {
				ids = append(ids, b.id)
			}
			if _, err := s.Convert.EnqueueBooks(ctx, ids); err != nil && ctx.Err() == nil {
				slog.Warn("requests: queueing the conversion of imported books failed", "request", r.ID, "err", err)
			}
		}
		if s.KickNaming != nil && len(res.placed) > 0 {
			s.KickNaming() // after the lookup and the conversion are queued, which hold it back
		}
		s.afterImport(ctx, r)
		s.cleanupDownload(ctx, r)
	}
}

// RetryImport puts a request whose import failed back to "importing" for the retry endpoint; the
// worker takes it from there.
func (s *Service) RetryImport(ctx context.Context, id int64) (*Request, error) {
	r, err := s.Store.RetryImport(ctx, id)
	if err != nil {
		return nil, err
	}
	s.imp.mu.Lock()
	delete(s.imp.tries, id)
	delete(s.imp.notYet, id)
	s.imp.mu.Unlock()
	s.KickImport()
	return r, nil
}

type importResult struct {
	seriesID, bookID *int64
	detail           string
	placed           []placedBook // books this import put into the library (not those that were there already)
}

type placedBook struct {
	id     int64
	series sql.NullInt64
}

// undoImport takes back what an import placed after the request was cancelled or reset meanwhile: the
// books it placed are deleted again (never those that were in the library before). The download
// client is not touched; whoever changed the request dealt with it.
func (s *Service) undoImport(ctx context.Context, r *Request, res *importResult) {
	if len(res.placed) == 0 {
		slog.Info("requests: import dropped, the request changed meanwhile; nothing was placed", "request", r.ID)
		return
	}
	ids := make([]int64, 0, len(res.placed))
	for _, b := range res.placed {
		ids = append(ids, b.id)
	}
	if s.Books == nil {
		slog.Warn("requests: the request changed during its import and the placed books cannot be removed; they stay in the library", "request", r.ID, "books", ids)
		return
	}
	// The caller's context may be what ended the import; the cleanup must still run.
	dctx := context.WithoutCancel(ctx)
	var undone []int64
	for _, id := range ids {
		if _, err := s.Books.Delete(dctx, id); err != nil {
			slog.Warn("requests: removing a book of an import that lost against a cancel failed; it stays in the library", "request", r.ID, "book", id, "err", err)
			continue
		}
		undone = append(undone, id)
	}
	slog.Info("requests: the request changed during its import, placed books removed again", "request", r.ID, "books", undone)
}

// candidate is a file that may be imported.
type candidate struct {
	path   string // on disk, or the archive that holds it
	inside string // name inside the archive, "" for a plain file
	size   int64
	format media.Format
	number *float64
}

func (c candidate) name() string {
	if c.inside != "" {
		return path.Base(c.inside)
	}
	return filepath.Base(c.path)
}

func kindOf(mt metadata.MediaType) library.Kind {
	switch mt {
	case metadata.MediaManga:
		return library.KindManga
	case metadata.MediaComic:
		return library.KindComic
	}
	return library.KindBook
}

func (s *Service) doImport(ctx context.Context, r *Request) (*importResult, error) {
	// The list the worker got may be stale: a cancel wins over an import that did not start yet.
	if err := s.stillImporting(ctx, r.ID); err != nil {
		return nil, err
	}
	var si *seriesInfo // the series the request was made from, if it still exists
	if r.SeriesID != nil {
		var err error
		if si, err = s.Store.series(ctx, *r.SeriesID); err != nil {
			return nil, transient("%v", err)
		}
	}
	lib, err := s.Store.importLibrary(ctx, r.MediaType, si)
	if err != nil {
		return nil, transient("reading the libraries failed: %v", err)
	}
	if lib == nil {
		return nil, fail("%s%s. Choose a managed library in Settings, Downloads.", DetailNoImportLibrary, r.MediaType)
	}
	kind := kindOf(r.MediaType)
	src, err := s.checkDownload(ctx, r)
	if err != nil {
		return nil, err
	}
	root, folder, err := s.destination(ctx, lib, si)
	if err != nil {
		return nil, err
	}

	cands, err := findCandidates(src, r.MediaType)
	if err != nil {
		return nil, err
	}
	picked, err := pick(r, kind, cands)
	if err != nil {
		return nil, err
	}

	vol := volumeFor(r, si, kind)
	namer, err := library.NewNamer(kind, lib.Naming, lib.NamingNoSerie, lib.AuthorOrder)
	if err != nil {
		return nil, fail("the naming template of the library %s is not valid: %v", lib.Name, err)
	}
	move := r.ReleaseProtocol == string(Usenet)
	var titles map[float64]string // known volume titles of the series
	if si != nil {
		if si.LibraryID == lib.ID {
			if vol.SeriesBooks, err = s.seriesBooksAfter(ctx, *r.SeriesID, picked); err != nil {
				return nil, transient("%v", err)
			}
		}
		if kind != library.KindBook {
			known, err := s.Store.SeriesVolumes(ctx, *r.SeriesID)
			if err != nil {
				return nil, transient("%v", err)
			}
			titles = known.Info.Titles
		}
	}
	// Last look before the first change to the library.
	if err := s.stillImporting(ctx, r.ID); err != nil {
		return nil, err
	}
	placed, skipped, numbers, err := placeFiles(picked, namer, kind, vol, titles, root, folder, move)
	if err != nil {
		return nil, err
	}

	all := append(slices.Clone(placed), skipped...)
	rows, err := s.scanPlaced(ctx, lib.ID, all)
	if err != nil {
		return nil, err
	}

	// A name without the number (a one-shot) leaves the scan without one.
	for _, p := range placed {
		if x, ok := rows[p]; ok && numbers[p] != nil && x.series.Valid {
			if _, err := s.Store.DB.ExecContext(ctx, `UPDATE books SET number = ? WHERE id = ? AND number IS NULL`, *numbers[p], x.id); err != nil {
				return nil, transient("%v", err)
			}
		}
	}

	if si != nil && si.LibraryID == lib.ID {
		if err := s.keepInSeries(ctx, r, lib.ID, placed, skipped, numbers, rows); err != nil {
			return nil, err
		}
	}

	return linkImport(r, lib.Name, placed, all, rows)
}

// checkDownload returns the path of the finished download after checking that it may be imported from.
func (s *Service) checkDownload(ctx context.Context, r *Request) (string, error) {
	rec := s.clientRecord(ctx, r)
	dlRoot, err := downloadRoot(rec)
	if err != nil {
		return "", err
	}
	src, err := checkSource(r.DownloadPath)
	if err != nil {
		return "", err
	}
	if err := s.confine(ctx, src, dlRoot); err != nil {
		return "", err
	}
	return src, nil
}

// destination returns the folder of the library the files go into, and the folder of the series below it
// ("" if the naming template decides).
func (s *Service) destination(ctx context.Context, lib *LibraryRef, si *seriesInfo) (string, string, error) {
	root, err := filepath.Abs(lib.Root)
	if err != nil {
		return "", "", fail("the library folder %s is not usable: %v", lib.Root, err)
	}
	// New files go next to the series: into its folder, in whichever folder of the library that is.
	var folder string
	if si != nil && si.LibraryID == lib.ID && si.Folder != "" {
		paths, err := library.Roots(ctx, s.Store.DB, lib.ID)
		if err != nil {
			return "", "", transient("reading the libraries failed: %v", err)
		}
		for _, p := range append([]string{root}, paths...) {
			abs, err := filepath.Abs(p)
			if err != nil {
				continue
			}
			if rel, err := filepath.Rel(abs, si.Folder); err == nil && !strings.HasPrefix(rel, "..") && rel != "." {
				root, folder = abs, filepath.ToSlash(rel)
				break
			}
		}
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return "", "", transient("the library folder %s is not available", root)
	}
	return root, folder, nil
}

// seriesBooksAfter is the number of books the series has once the picked files are in it.
func (s *Service) seriesBooksAfter(ctx context.Context, seriesID int64, picked []candidate) (int, error) {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT number FROM books WHERE series_id = ?`, seriesID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	have := map[float64]bool{}
	for rows.Next() {
		var num sql.NullFloat64
		if err := rows.Scan(&num); err != nil {
			return 0, err
		}
		n++
		if num.Valid {
			have[num.Float64] = true
		}
	}
	for _, c := range picked {
		if c.number == nil || !have[*c.number] {
			n++
		}
	}
	return n, rows.Err()
}

// volumeFor is what the request says about the file names of its volumes.
func volumeFor(r *Request, si *seriesInfo, kind library.Kind) library.Volume {
	vol := library.Volume{Title: r.Title, Year: r.Year}
	if r.MediaType == metadata.MediaBook {
		vol.Author = firstAuthor(r.Author)
	}
	if si != nil {
		vol.Series = si.Title
		vol.SeriesYear, vol.Publisher, vol.Language = si.Year, si.Publisher, si.Language
		vol.SeriesStatus, vol.SeriesTotal = si.Status, si.Total
		if r.MediaType != metadata.MediaBook {
			vol.Title = si.Title
		}
	}

	if kind != library.KindBook && vol.Series == "" {
		vol.Series = vol.Title // manga and comics of an unknown series are volumes of a series named like them
	}
	return vol
}

// placeFiles puts the picked files into the library. placed are the absolute paths of the new files, skipped
// those of files that were there already; numbers holds the volume number of each. On an error, what was
// placed before stays.
func placeFiles(picked []candidate, namer library.Namer, kind library.Kind, vol library.Volume, titles map[float64]string, root, folder string, move bool) (placed, skipped []string, numbers map[string]*float64, err error) {
	numbers = map[string]*float64{}
	for _, c := range picked {
		v := vol
		v.Number = c.number
		if c.number != nil && titles[*c.number] != "" {
			v.Title = titles[*c.number]
		}
		pl := namer.Place(v)
		if folder != "" {
			pl.Dir = folder
		}
		if c.number == nil && len(picked) > 1 {
			pl.Name = library.SafeName(strings.TrimSuffix(c.name(), filepath.Ext(c.name())))
		}
		if pl.Name == "" {
			return nil, nil, nil, fail("the title of the request gives no usable file name")
		}
		if old := library.FindExisting(kind, root, pl, v); old != "" {
			skipped = append(skipped, old)
			numbers[old] = c.number
			continue
		}
		dest := filepath.Join(root, filepath.FromSlash(pl.Path("."+string(c.format))))
		if _, err := os.Lstat(dest); err == nil {
			skipped = append(skipped, dest)
			numbers[dest] = c.number
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return nil, nil, nil, writeError(root, err)
		}
		if err := place(c, dest, move); err != nil {
			return nil, nil, nil, err
		}
		placed = append(placed, dest)
		numbers[dest] = c.number
	}
	return placed, skipped, numbers, nil
}

// scanPlaced returns the books at the paths, scanning the library first if not all of them are listed.
func (s *Service) scanPlaced(ctx context.Context, libID int64, all []string) (map[string]bookRow, error) {
	lookup := func() (map[string]bookRow, error) {
		out := map[string]bookRow{}
		for _, p := range all {
			var x bookRow
			err := s.Store.DB.QueryRowContext(ctx, `SELECT id, series_id FROM books WHERE path = ? AND library_id = ?`, p, libID).Scan(&x.id, &x.series)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, transient("%v", err)
			}
			out[p] = x
		}
		return out, nil
	}
	rows, err := lookup()
	if err != nil {
		return nil, err
	}
	if len(rows) < len(all) { // new files, or an earlier import that did not get as far as the scan
		if s.Scans == nil {
			return nil, transient("scanning the library is not available")
		}
		if err := s.Scans.ScanNow(ctx, libID); err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			return nil, transient("scanning the library failed: %v", err)
		}
		if rows, err = lookup(); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// linkImport works out what the request is linked to and what the import added. all are the placed and the
// skipped paths.
func linkImport(r *Request, libName string, placed, all []string, rows map[string]bookRow) (*importResult, error) {
	// Link the request to what is in the library now.
	var seriesID, bookID *int64
	for _, x := range rows {
		if r.SeriesID != nil && x.series.Valid && x.series.Int64 == *r.SeriesID {
			v := x.series.Int64
			seriesID = &v
			break
		}
	}
	var placedBooks []placedBook
	for _, p := range all {
		x, ok := rows[p]
		if !ok {
			if slices.Contains(placed, p) {
				return nil, transient("the file %s is in the library folder but the scan did not list it", p)
			}
			continue
		}
		if bookID == nil {
			id := x.id
			bookID = &id
		}
		if seriesID == nil && x.series.Valid {
			v := x.series.Int64
			seriesID = &v
		}
		if slices.Contains(placed, p) {
			placedBooks = append(placedBooks, placedBook{id: x.id, series: x.series})
		}
	}
	// Metadata and conversion are queued by ImportOne once the request is claimed.
	res := &importResult{seriesID: seriesID, bookID: bookID, placed: placedBooks}
	if len(placed) == 0 {
		res.detail = DetailAlreadyInLib
	} else {
		res.detail = DetailImportedInto + libName
	}
	return res, nil
}

// bookRow is what the importer reads of a book in the library.
type bookRow struct {
	id     int64
	series sql.NullInt64
}

// keepInSeries puts the books of an import into the series the request was made from, if the scan put
// them into another one or none: every placed book, and a book that was there already only if nobody
// chose its series and it has none or sits in a series of the same name (a retry of a half-finished
// import). It updates rows.
func (s *Service) keepInSeries(ctx context.Context, r *Request, libID int64, placed, skipped []string, numbers map[string]*float64, rows map[string]bookRow) error {
	want := *r.SeriesID
	si, err := s.Store.series(ctx, want) // the scan may have removed it
	if err != nil {
		return transient("%v", err)
	}
	if si == nil || si.LibraryID != libID {
		return nil
	}
	for _, p := range append(slices.Clone(placed), skipped...) {
		x, ok := rows[p]
		if !ok || (x.series.Valid && x.series.Int64 == want) {
			continue
		}
		var pinned bool
		var title string
		var stored sql.NullFloat64
		if err := s.Store.DB.QueryRowContext(ctx, `
			SELECT b.series_manual, COALESCE(s.title, ''), b.number FROM books b LEFT JOIN series s ON s.id = b.series_id
			WHERE b.id = ?`, x.id).Scan(&pinned, &title, &stored); err != nil {
			return transient("%v", err)
		}
		if !slices.Contains(placed, p) && (pinned || (x.series.Valid && !library.SameName(title, si.Title))) {
			continue
		}
		if s.Books == nil {
			slog.Warn("requests: an imported book is not in the series of the request and cannot be moved", "request", r.ID, "book", x.id, "series", want)
			continue
		}
		number := numbers[p]
		if number == nil && stored.Valid {
			number = &stored.Float64
		}
		if _, err := s.Books.SetSeries(ctx, x.id, library.SeriesChange{SeriesID: &want, Number: number}); err != nil {
			return transient("putting the book into the series %s failed: %v", si.Title, err)
		}
		x.series = sql.NullInt64{Int64: want, Valid: true}
		rows[p] = x
	}
	return nil
}

// pinMetadata hands the provider and ID of the request to the metadata job as its starting point and
// asks for a lookup: manga and comics get it on the series, books on the volume.
func (s *Service) pinMetadata(ctx context.Context, r *Request, bookID int64, seriesID sql.NullInt64) {
	if r.Provider == "" || r.ProviderID == "" {
		return
	}
	t := metadata.Target{Type: metadata.TargetBook, ID: bookID}
	q := `INSERT OR IGNORE INTO book_provider_ids (book_id, provider, value) VALUES (?, ?, ?)`
	id := bookID
	if r.MediaType != metadata.MediaBook {
		if !seriesID.Valid {
			return
		}
		t = metadata.Target{Type: metadata.TargetSeries, ID: seriesID.Int64}
		q = `INSERT OR IGNORE INTO series_provider_ids (series_id, provider, value) VALUES (?, ?, ?)`
		id = seriesID.Int64
	}
	if _, err := s.Store.DB.ExecContext(ctx, q, id, strings.ToLower(r.Provider), r.ProviderID); err != nil {
		slog.Warn("requests: storing the provider ID failed", "request", r.ID, "err", err)
		return
	}
	if s.Meta != nil {
		if err := s.Meta.Refresh(ctx, t); err != nil && !errors.Is(err, metadata.ErrNoProviders) {
			slog.Warn("requests: queueing the metadata lookup failed", "request", r.ID, "err", err)
		}
	}
}

// afterImport takes the download out of its client if the client is set up to.
func (s *Service) afterImport(ctx context.Context, r *Request) {
	if r.ClientID == nil || r.ClientItemID == "" {
		return
	}
	rec, c, id, err := s.item(ctx, r)
	if err != nil || !rec.RemoveAfterImport {
		return
	}
	if err := c.Remove(ctx, id, true); err != nil {
		slog.Warn("requests: removing an imported download failed", "request", r.ID, "client", rec.Name, "err", err)
	}
}

func checkSource(p string) (string, error) {
	if p == "" {
		return "", fail("the download client did not tell where the files are. %s", mappingHint)
	}
	if hasDotDot(p) || !filepath.IsAbs(p) {
		return "", fail("The download path %q is not an absolute path without \"..\". %s", p, mappingHint)
	}
	p = filepath.Clean(p)
	resolved, err := filepath.EvalSymlinks(p)
	if err == nil {
		_, err = os.Stat(resolved)
	}
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "", fail("The downloaded files are not at %s. %s", p, mappingHint)
		case errors.Is(err, fs.ErrPermission):
			return "", fail("Permission denied reading %s. Tsundoku needs read access to the download folder; %s", p, mappingHint)
		}
		return "", fail("The downloaded files at %s cannot be read: %v. %s", p, err, mappingHint)
	}
	return resolved, nil
}

func writeError(root string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fail("Permission denied writing into %s. Tsundoku needs write access to the library folder.", root)
	}
	return transient("writing into %s failed: %v", root, err)
}

// ---- finding and picking files ----

// allowedFormat tells whether a format may be imported for a media type: those a release is scored for.
func allowedFormat(mt metadata.MediaType, f media.Format) bool {
	_, ok := formatPoints[mt][string(f)]
	return ok
}

var archiveExts = map[string]bool{".zip": true, ".rar": true, ".7z": true}

func isSample(p string) bool {
	for _, w := range fold(filepath.Base(p)) {
		if w == "sample" || w == "samples" {
			return true
		}
	}
	return false
}

// findCandidates lists what can be imported in a file or folder: ebooks or comic archives. If there
// is none, a single ZIP, RAR or 7z that holds exactly one such file counts instead.
func findCandidates(src string, mt metadata.MediaType) ([]candidate, error) {
	var files []candidate
	var archives []string
	add := func(p string, size int64) {
		if f := media.DetectFormat(p); f != "" && allowedFormat(mt, f) {
			if !isSample(p) {
				files = append(files, candidate{path: p, size: size, format: f})
			}
		} else if archiveExts[strings.ToLower(filepath.Ext(p))] && !isSample(p) {
			archives = append(archives, p)
		}
	}
	st, err := os.Stat(src)
	if err != nil {
		return nil, checkSourceErr(src, err)
	}
	if st.IsDir() {
		err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if p != src && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() {
				if info, err := d.Info(); err == nil {
					add(p, info.Size())
				}
			}
			return nil
		})
		if err != nil {
			return nil, checkSourceErr(src, err)
		}
	} else {
		add(src, st.Size())
	}
	if len(files) > 0 {
		return files, nil
	}
	if len(archives) == 1 {
		c, err := fromArchive(archives[0], mt)
		if err != nil {
			return nil, err
		}
		return []candidate{c}, nil
	}
	if len(archives) > 1 {
		return nil, fail("%s holds %d archives and no book; Tsundoku only unpacks a single archive. Import the file by hand.", src, len(archives))
	}
	return nil, fail("No importable file found in %s (looking for %s).", src, formatNames(mt))
}

func checkSourceErr(src string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fail("Permission denied reading %s. %s", src, mappingHint)
	}
	return fail("The downloaded files at %s cannot be read: %v. %s", src, err, mappingHint)
}

func formatNames(mt metadata.MediaType) string {
	var n []string
	for f := range formatPoints[mt] {
		n = append(n, strings.ToUpper(f))
	}
	slices.Sort(n)
	return strings.Join(n, ", ")
}

// fromArchive finds the one book or comic file inside a ZIP, RAR or 7z.
func fromArchive(p string, mt metadata.MediaType) (candidate, error) {
	a, err := media.OpenArchive(p, media.CBZ)
	if err != nil {
		return candidate{}, fail("%s is not an archive Tsundoku can open: %v", p, err)
	}
	defer a.Close()
	var found []string
	for _, n := range a.Names() {
		if f := media.DetectFormat(n); f != "" && allowedFormat(mt, f) && !isSample(n) {
			found = append(found, n)
		}
	}
	switch len(found) {
	case 0:
		return candidate{}, fail("No importable file found inside %s (looking for %s).", p, formatNames(mt))
	case 1:
		return candidate{path: p, inside: found[0], format: media.DetectFormat(found[0])}, nil
	}
	return candidate{}, fail("%s holds %d books; Tsundoku only unpacks an archive with one. Import the files by hand.", p, len(found))
}

// pick chooses what to import. A book: the one best file (format preference of the release score,
// then how well the name fits the title, then size). Manga and comics: for a wanted volume, the best
// file of that volume; without one, the best file of every volume in the download.
func pick(r *Request, kind library.Kind, cands []candidate) ([]candidate, error) {
	for i := range cands {
		cands[i].number = library.NumberOf(kind, cands[i].name())
	}
	words := contentWords(r.Title)
	rank := func(c candidate) float64 {
		pts := formatPoints[r.MediaType][string(c.format)]
		cover := 0.0
		if len(words) > 0 {
			have := map[string]bool{}
			for _, w := range fold(c.name()) {
				have[w] = true
			}
			n := 0
			for _, w := range words {
				if have[w] {
					n++
				}
			}
			cover = float64(n) / float64(len(words))
		}
		return pts + 20*cover
	}
	best := func(list []candidate) candidate {
		b := list[0]
		for _, c := range list[1:] {
			if rc, rb := rank(c), rank(b); rc > rb || (rc == rb && c.size > b.size) {
				b = c
			}
		}
		return b
	}
	switch {
	case r.MediaType == metadata.MediaBook:
		c := best(cands)
		c.number = r.Volume
		return []candidate{c}, nil
	case r.Volume != nil:
		var match []candidate
		for _, c := range cands {
			if c.number != nil && *c.number == *r.Volume {
				match = append(match, c)
			}
		}
		if len(match) == 0 && len(cands) == 1 && cands[0].number == nil {
			c := cands[0]
			c.number = r.Volume
			return []candidate{c}, nil
		}
		if len(match) == 0 {
			names := make([]string, 0, len(cands))
			for _, c := range cands {
				names = append(names, c.name())
			}
			if len(names) > 5 {
				names = append(names[:5], "...")
			}
			return nil, fail("No file for volume %s in the download (found: %s).", library.FormatNumber(*r.Volume, 1), strings.Join(names, ", "))
		}
		c := best(match)
		c.number = r.Volume
		return []candidate{c}, nil
	}
	// Every volume of the download, the best format of each.
	var out []candidate
	var order []string
	groups := map[string][]candidate{}
	for _, c := range cands {
		key := "?" + c.name()
		if c.number != nil {
			key = library.FormatNumber(*c.number, 3)
		}
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], c)
	}
	for _, k := range order {
		out = append(out, best(groups[k]))
	}
	return out, nil
}

// ---- placing ----

// place puts a file at dest, which must not exist. Torrents (move false) are hard linked when the
// file systems allow it, else copied, so the client keeps seeding; usenet downloads are moved.
// A file inside an archive is unpacked.
func place(c candidate, dest string, move bool) error {
	dir := filepath.Dir(dest)
	if c.inside != "" {
		return extract(c, dest)
	}
	if !move {
		err := linkFile(c.path, dest)
		if err == nil {
			return nil
		}
		if errors.Is(err, fs.ErrExist) {
			return fail("%s already exists", dest)
		}
		// Another file system, a file system without links, a folder that does not allow it: copy.
	} else {
		if err := linkFile(c.path, dest); err == nil {
			if err := os.Remove(c.path); err != nil {
				slog.Warn("requests: removing the moved file failed", "path", c.path, "err", err)
			}
			return nil
		} else if errors.Is(err, fs.ErrExist) {
			return fail("%s already exists", dest)
		}
	}
	if err := copyFile(c.path, dest, dir); err != nil {
		return err
	}
	if move {
		if err := os.Remove(c.path); err != nil {
			slog.Warn("requests: removing the moved file failed", "path", c.path, "err", err)
		}
	}
	return nil
}

func copyFile(src, dest, dir string) error {
	in, err := os.Open(src)
	if err != nil {
		return checkSourceErr(src, err)
	}
	defer in.Close()
	tmp, err := os.CreateTemp(dir, ".tsundoku-import-*")
	if err != nil {
		return writeError(dir, err)
	}
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		return writeError(dir, err)
	}
	if err := tmp.Close(); err != nil {
		return writeError(dir, err)
	}
	_ = os.Chmod(tmp.Name(), 0o644)
	if err := finish(tmp.Name(), dest); err != nil {
		return err
	}
	ok = true
	return nil
}

// finish moves a finished temp file to its name without ever replacing a file.
func finish(tmp, dest string) error {
	if err := os.Link(tmp, dest); err != nil {
		if errors.Is(err, fs.ErrExist) {
			os.Remove(tmp)
			return fail("%s already exists", dest)
		}
		// No links here: a plain rename after checking again.
		if _, err := os.Lstat(dest); err == nil {
			os.Remove(tmp)
			return fail("%s already exists", dest)
		}
		if err := os.Rename(tmp, dest); err != nil {
			return writeError(filepath.Dir(dest), err)
		}
		return nil
	}
	os.Remove(tmp)
	return nil
}

func extract(c candidate, dest string) error {
	a, err := media.OpenArchive(c.path, media.CBZ)
	if err != nil {
		return fail("%s is not an archive Tsundoku can open: %v", c.path, err)
	}
	defer a.Close()
	dir := filepath.Dir(dest)
	tmp, err := os.CreateTemp(dir, ".tsundoku-import-*")
	if err != nil {
		return writeError(dir, err)
	}
	done := false
	defer func() {
		if !done {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err := a.ExtractTo(c.inside, tmp, maxExtract); err != nil {
		switch {
		case errors.Is(err, media.ErrEntryTooLarge):
			return fail("%s inside %s is larger than %d MiB", c.inside, c.path, maxExtract>>20)
		case errors.Is(err, media.ErrEntryNotFound):
			return fail("%s inside %s is empty or larger than %d MiB", c.inside, c.path, maxExtract>>20)
		case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.ENOSPC):
			return writeError(dir, err)
		}
		return fail("Unpacking %s failed: %v", c.path, err)
	}
	if err := tmp.Close(); err != nil {
		return writeError(dir, err)
	}
	_ = os.Chmod(tmp.Name(), 0o644)
	if err := finish(tmp.Name(), dest); err != nil {
		return err
	}
	done = true
	return nil
}
