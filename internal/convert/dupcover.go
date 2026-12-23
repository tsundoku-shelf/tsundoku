package convert

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// Duplicate covers: finding them (books.duplicate_cover) and, in managed libraries and on request only,
// removing them. A removal is recorded in the conversion history (kind "cover"), the original is
// kept as for a conversion and can be restored there. See docs/scanning.md#duplicate-covers.

// DupStatus is the progress of the background work of one library.
type DupStatus struct {
	Task    string `json:"task"` // "check", "remove" or "" if nothing ran yet
	Running bool   `json:"running"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Failed  int    `json:"failed"`
	Error   string `json:"error,omitempty"`
}

type dupRun struct {
	mu sync.Mutex
	st DupStatus
}

func (r *dupRun) update(f func(st *DupStatus)) {
	r.mu.Lock()
	f(&r.st)
	r.mu.Unlock()
}

func (r *dupRun) snapshot() DupStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st
}

func (s *Service) bgContext() context.Context {
	if s.runCtx != nil {
		return s.runCtx
	}
	return context.Background()
}

// DupStatus reports the background check or cleanup of a library.
func (s *Service) DupStatus(libID int64) DupStatus {
	s.dupMu.Lock()
	r := s.dups[libID]
	s.dupMu.Unlock()
	if r == nil {
		return DupStatus{}
	}
	return r.snapshot()
}

// dupStart runs fn in the background for a library unless something runs there already.
func (s *Service) dupStart(libID int64, task string, fn func(ctx context.Context, r *dupRun)) error {
	s.init()
	s.dupMu.Lock()
	if s.dups == nil {
		s.dups = map[int64]*dupRun{}
	}
	if old := s.dups[libID]; old != nil && old.snapshot().Running {
		s.dupMu.Unlock()
		return ErrDupRunning
	}
	r := &dupRun{st: DupStatus{Task: task, Running: true}}
	s.dups[libID] = r
	s.dupMu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer r.update(func(st *DupStatus) { st.Running = false })
		defer func() {
			if p := recover(); p != nil {
				r.update(func(st *DupStatus) { st.Error = fmt.Sprint("internal error: ", p) })
			}
		}()
		fn(s.bgContext(), r)
	}()
	return nil
}

// WaitDup blocks until the background work of a library is over (tests).
func (s *Service) WaitDup(libID int64) {
	for s.DupStatus(libID).Running {
		time.Sleep(5 * time.Millisecond)
	}
}

// ---- finding ----

func dupSupported(f media.Format) bool { return f == media.EPUB || f.IsComicArchive() }

// StartDuplicateCheck looks, in the background, at every file of a library that has not been checked
// (duplicate_cover is NULL); with all it first forgets earlier results. It reads files only. A running
// check gives ErrDupRunning.
func (s *Service) StartDuplicateCheck(libID int64, all bool) error {
	return s.dupStart(libID, "check", func(ctx context.Context, r *dupRun) {
		if all {
			if err := db.Exec(ctx, s.DB, `UPDATE books SET duplicate_cover = NULL WHERE library_id = ?`, libID); err != nil {
				r.update(func(st *DupStatus) { st.Error = err.Error() })
				return
			}
		}
		var total int
		_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM books WHERE library_id = ? AND duplicate_cover IS NULL`, libID).Scan(&total)
		r.update(func(st *DupStatus) { st.Total = total })
		var last int64
		for ctx.Err() == nil {
			rows, err := s.DB.QueryContext(ctx, `
				SELECT id, path, mtime FROM books WHERE library_id = ? AND duplicate_cover IS NULL AND mtime IS NOT NULL AND id > ?
				ORDER BY id LIMIT 50`, libID, last)
			if err != nil {
				r.update(func(st *DupStatus) { st.Error = err.Error() })
				return
			}
			type row struct {
				id    int64
				path  string
				mtime int64
			}
			var batch []row
			for rows.Next() {
				var b row
				if err := rows.Scan(&b.id, &b.path, &b.mtime); err != nil {
					rows.Close()
					r.update(func(st *DupStatus) { st.Error = err.Error() })
					return
				}
				batch = append(batch, b)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				r.update(func(st *DupStatus) { st.Error = err.Error() })
				return
			}
			if len(batch) == 0 {
				return
			}
			for _, b := range batch {
				if ctx.Err() != nil {
					return
				}
				last = b.id
				val := ""
				if d, err := detectSafely(b.path); err != nil {
					r.update(func(st *DupStatus) { st.Failed++ })
				} else if d != nil {
					j, _ := json.Marshal(d)
					val = string(j)
				}
				// Only if the file is still the one that was read; a rescan resets the column anyway.
				if err := db.Exec(ctx, s.DB, `UPDATE books SET duplicate_cover = ? WHERE id = ? AND mtime = ? AND duplicate_cover IS NULL`,
					val, b.id, b.mtime); err != nil {
					r.update(func(st *DupStatus) { st.Error = err.Error() })
					return
				}
				r.update(func(st *DupStatus) { st.Done++ })
			}
		}
	})
}

// detectSafely detects a duplicate cover; a panic on a broken file is an error, not a crash.
func detectSafely(p string) (*media.DupCover, error) {
	return detectFormatSafely(p, media.DetectFormat(p))
}

// detectFormatSafely is detectSafely for a file whose name does not tell its format.
func detectFormatSafely(p string, f media.Format) (d *media.DupCover, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("internal error: %v", r)
		}
	}()
	if !dupSupported(f) {
		return nil, nil
	}
	return media.DetectDuplicateCover(p, f)
}

// CheckAfterScan starts the check of what a scan found new or changed. It does not wait and does not
// complain if a check is running (it picks up new rows as it goes).
func (s *Service) CheckAfterScan(_ context.Context, libID int64) {
	if err := s.StartDuplicateCheck(libID, false); err != nil && !errors.Is(err, ErrDupRunning) {
		s.log().Warn("duplicate covers: starting the check failed", "library", libID, "err", err)
	}
}

// DupBook is a book with a duplicate cover.
type DupBook struct {
	BookID      int64           `json:"book_id"`
	Title       string          `json:"title"`
	SeriesTitle *string         `json:"series_title"`
	Number      *float64        `json:"number"`
	Format      string          `json:"format"`
	FileName    string          `json:"file_name"`
	HasCover    bool            `json:"-"`
	CoverVer    int64           `json:"-"` // books.updated_at in unix seconds, the version of the cover URL
	Finding     *media.DupCover `json:"finding"`
}

// DuplicateCovers lists the flagged books of a library.
func (s *Service) DuplicateCovers(ctx context.Context, libID int64) ([]DupBook, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT b.id, b.title, sr.title, b.number, b.format, b.path, b.has_cover, b.duplicate_cover,
		       COALESCE(CAST(strftime('%s', b.updated_at) AS INTEGER), 0)
		FROM books b LEFT JOIN series sr ON sr.id = b.series_id
		WHERE b.library_id = ? AND b.duplicate_cover IS NOT NULL AND b.duplicate_cover <> ''
		ORDER BY COALESCE(sr.title, b.title) COLLATE NOCASE, b.number, b.id`, libID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DupBook{}
	for rows.Next() {
		var b DupBook
		var path, raw string
		if err := rows.Scan(&b.BookID, &b.Title, &b.SeriesTitle, &b.Number, &b.Format, &path, &b.HasCover, &raw, &b.CoverVer); err != nil {
			return nil, err
		}
		b.FileName = filepath.Base(path)
		var d media.DupCover
		if json.Unmarshal([]byte(raw), &d) != nil || len(d.Pages) == 0 {
			continue
		}
		b.Finding = &d
		out = append(out, b)
	}
	return out, rows.Err()
}

// DupCounts is what the library cards show.
type DupCounts struct {
	Flagged   int `json:"flagged"`   // books with a duplicate cover
	Same      int `json:"same"`      // of them, the ones a bulk cleanup removes
	Unchecked int `json:"unchecked"` // books not looked at yet
}

// DuplicateCounts counts per library, for the libraries in ids (all if empty).
func (s *Service) DuplicateCounts(ctx context.Context, libIDs ...int64) (map[int64]DupCounts, error) {
	q := `SELECT library_id,
		COALESCE(SUM(duplicate_cover IS NOT NULL AND duplicate_cover <> ''), 0),
		COALESCE(SUM(duplicate_cover LIKE '%"level":"same"%' AND duplicate_cover LIKE '%"action":"remove"%'), 0),
		COALESCE(SUM(duplicate_cover IS NULL AND format IN ('epub', 'cbz', 'cbr', 'cb7')), 0)
		FROM books`
	var args []any
	if len(libIDs) > 0 {
		q += ` WHERE library_id IN (` + strings.TrimSuffix(strings.Repeat("?,", len(libIDs)), ",") + `)`
		for _, id := range libIDs {
			args = append(args, id)
		}
	}
	rows, err := s.DB.QueryContext(ctx, q+` GROUP BY library_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]DupCounts{}
	for rows.Next() {
		var id int64
		var c DupCounts
		if err := rows.Scan(&id, &c.Flagged, &c.Same, &c.Unchecked); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

// DuplicateCover returns the finding stored for a book (nil if none), and its library and file.
func (s *Service) DuplicateCover(ctx context.Context, bookID int64) (*media.DupCover, int64, string, error) {
	var libID int64
	var path string
	var raw sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT library_id, path, duplicate_cover FROM books WHERE id = ?`, bookID).Scan(&libID, &path, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, "", ErrNotFound
	}
	if err != nil {
		return nil, 0, "", err
	}
	if !raw.Valid || raw.String == "" {
		return nil, libID, path, nil
	}
	var d media.DupCover
	if json.Unmarshal([]byte(raw.String), &d) != nil || len(d.Pages) == 0 {
		return nil, libID, path, nil
	}
	return &d, libID, path, nil
}

// ---- removing ----

// RemoveDuplicateCover removes the duplicate cover of one book, keeping candidate keep of the stored
// finding (a negative keep means the finding's own choice). Only managed libraries, only CBZ and EPUB.
// The original is kept like a converted one and the cleanup shows in the conversion history; the returned
// job is that entry. The file is checked again first: ErrDupChanged if it no longer shows the finding.
func (s *Service) RemoveDuplicateCover(ctx context.Context, bookID int64, keep int) (*Job, error) {
	return s.removeCover(ctx, bookID, func(path string, format media.Format) (*media.Prepared, any, error) {
		finding, _, _, err := s.DuplicateCover(ctx, bookID)
		if err != nil {
			return nil, nil, err
		}
		if finding == nil {
			return nil, nil, ErrNoDuplicate
		}
		k := keep
		if k < 0 {
			k = finding.Keep
		}
		if k >= len(finding.Pages) {
			return nil, nil, ErrBadKeep
		}
		pr, err := media.PrepareDuplicateCoverRemoval(path, format, finding, k)
		if errors.Is(err, media.ErrDupChanged) {
			_ = db.Exec(ctx, s.DB, `UPDATE books SET duplicate_cover = NULL WHERE id = ?`, bookID)
		}
		return pr, "", err
	})
}

// CoverPage names a page a person has seen to be a second cover: of a comic Page (only 2) and Pages, the
// page count they saw; of an EPUB Doc, the spine document.
type CoverPage struct {
	Page, Pages int
	Doc         string
}

// RemoveCoverPage removes a page chosen by hand, like RemoveDuplicateCover but without a finding.
// ErrDupChanged if the file is not what the caller saw.
func (s *Service) RemoveCoverPage(ctx context.Context, bookID int64, page CoverPage) (*Job, error) {
	return s.removeCover(ctx, bookID, func(path string, format media.Format) (pr *media.Prepared, finding any, err error) {
		if (format == media.EPUB) != (page.Doc != "") {
			return nil, nil, fmt.Errorf("%w: the request does not match the format of the file", ErrNotRewritten)
		}
		if format == media.EPUB {
			pr, err = media.PrepareEPUBPageRemoval(path, page.Doc)
		} else {
			pr, err = media.PrepareComicPageRemoval(path, page.Page, page.Pages)
		}
		if err != nil {
			return nil, nil, err
		}
		// What the new file shows; NULL (check again later) if it cannot be told.
		if d, err := detectFormatSafely(pr.Temp, format); err == nil {
			finding = ""
			if d != nil {
				j, _ := json.Marshal(d)
				finding = string(j)
			}
		}
		return pr, finding, nil
	})
}

// removeCover rewrites the file of a book without a page: claim, prepare, backup, swap, refresh. prepare
// writes the new file and says what to store as books.duplicate_cover.
func (s *Service) removeCover(ctx context.Context, bookID int64,
	prepare func(path string, format media.Format) (*media.Prepared, any, error)) (*Job, error) {
	s.init()
	var libID int64
	var path string
	var st os.FileInfo
	err := s.DB.QueryRowContext(ctx, `SELECT library_id, path FROM books WHERE id = ?`, bookID).Scan(&libID, &path)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	l, err := s.loadLibrary(ctx, s.DB, libID)
	if err != nil {
		return nil, err
	}
	if l.mode != "managed" {
		return nil, ErrReadOnly
	}
	format := media.DetectFormat(path)
	if format != media.EPUB && format != media.CBZ {
		return nil, fmt.Errorf("%w: only CBZ and EPUB files are rewritten", ErrNotRewritten)
	}
	root, ok := l.rootOf(path)
	if !ok {
		return nil, errors.New("the file is outside the folders of its library")
	}
	if st, err = os.Lstat(path); err != nil {
		return nil, fmt.Errorf("the file is not readable: %w", err)
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: not a regular file", ErrNotRewritten)
	}

	// The history entry is the claim on the book: a queued conversion of it blocks this (unique index).
	var jobID int64
	err = s.DB.QueryRowContext(ctx, `
		INSERT INTO conversions (book_id, library_id, source_path, source_format, target_format, status, kind, created_at, started_at)
		VALUES (?, ?, ?, ?, ?, 'running', 'cover', ?, ?)
		ON CONFLICT DO NOTHING RETURNING id`,
		bookID, libID, path, string(format), string(format), s.stamp(), s.stamp()).Scan(&jobID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrActive
	}
	if err != nil {
		return nil, err
	}
	done := false
	defer func() {
		if !done {
			_ = db.Exec(context.WithoutCancel(ctx), s.DB, `DELETE FROM conversions WHERE id = ?`, jobID)
		}
	}()

	pr, finding, err := prepare(path, format)
	if err != nil {
		switch {
		case errors.Is(err, media.ErrDupChanged):
			return nil, ErrDupChanged
		case media.IsSkip(err):
			return nil, fmt.Errorf("%w: %v", ErrNotRewritten, err)
		}
		return nil, err
	}
	prepared := true
	defer func() {
		if prepared {
			pr.Discard()
		}
	}()
	hash, _ := library.QuickHash(pr.Temp, pr.Info.Size())

	t := &task{job: &Job{ID: jobID}, lib: l, bookID: bookID, src: path, root: root, info: st}
	backup := ""
	if l.keepDays != 0 {
		if backup, err = s.backup(t); err != nil {
			return nil, fmt.Errorf("keeping the original failed, nothing was changed: %w", err)
		}
	}
	keepBackup := false
	defer func() {
		if backup != "" && !keepBackup {
			os.Remove(backup)
		}
	}()

	if err := s.swapDup(ctx, t, pr, format, finding, backup, hash, jobID); err != nil {
		return nil, err
	}
	prepared, keepBackup, done = false, true, true

	s.refreshAfterRewrite(ctx, bookID, path, format)
	if l.writeback && s.Writeback != nil {
		if err := s.Writeback(context.WithoutCancel(ctx), bookID); err != nil {
			s.log().Warn("duplicate covers: writing metadata into the file failed", "book", bookID, "err", err)
		}
	}
	return s.Get(ctx, jobID)
}

// swapDup replaces the file under the library lock and records the result.
func (s *Service) swapDup(ctx context.Context, t *task, pr *media.Prepared, format media.Format, finding any,
	backup, hash string, jobID int64) error {
	mu := s.gate.For(t.lib.id)
	mu.Lock()
	defer mu.Unlock()

	now, err := os.Lstat(t.src)
	if err != nil || now.Size() != t.info.Size() || !now.ModTime().Equal(t.info.ModTime()) {
		return errors.New("the file changed while it was being rewritten; try again")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var mode, curPath string
	if err := tx.QueryRowContext(ctx, `SELECT l.mode, b.path FROM books b JOIN libraries l ON l.id = b.library_id WHERE b.id = ?`, t.bookID).
		Scan(&mode, &curPath); err != nil {
		return fmt.Errorf("the book is gone: %w", err)
	}
	if mode != "managed" {
		return ErrReadOnly
	}
	if curPath != t.src {
		return errors.New("the book moved while it was being rewritten; try again")
	}
	// Positions first: the page count used for the percentages is the old one.
	if err := shiftPositions(ctx, tx, t.bookID, removal{comic: format != media.EPUB, removed: pr.Removed, total: pr.Total}); err != nil {
		return err
	}
	removed := ""
	if len(pr.Removed) > 0 {
		j, _ := json.Marshal(pr.Removed)
		removed = string(j)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE books SET size_bytes = ?, file_hash = ?, mtime = ?, scan_error = NULL, writeback_spec = NULL,
		       writeback_fp = NULL, duplicate_cover = ?, updated_at = datetime('now')
		WHERE id = ?`, pr.Info.Size(), nullStr(hash), pr.Info.ModTime().UnixNano(), finding, t.bookID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE conversions SET status = 'done', error = '', output_path = ?, backup_path = ?, finished_at = ?, removed_pages = ? WHERE id = ?`,
		t.src, backup, s.stamp(), removed, jobID); err != nil {
		return err
	}
	if err := pr.Commit(); err != nil {
		return fmt.Errorf("moving the new file into place: %w", err)
	}
	if err := tx.Commit(); err != nil {
		// The file is replaced but the database does not know: put the original back if it was kept.
		if backup != "" {
			_ = copyFileSync(backup, t.src)
		}
		return err
	}
	return nil
}

// refreshAfterRewrite updates what depends on the content: the page count and, if the cover comes from
// the file, the thumbnail and its colour.
func (s *Service) refreshAfterRewrite(ctx context.Context, bookID int64, path string, format media.Format) {
	ctx = context.WithoutCancel(ctx)
	m, err := media.Read(path, format)
	if m == nil {
		return
	}
	if pages, source := library.PageColumns(m, err); source != nil {
		_ = db.Exec(ctx, s.DB, `UPDATE books SET page_count = ?, page_count_source = ? WHERE id = ?`, pages, source, bookID)
	}
	var coverURL sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT cover_url FROM books WHERE id = ?`, bookID).Scan(&coverURL); err != nil || coverURL.Valid {
		return // a cover from a provider stays
	}
	if _, err := os.Stat(library.BookOriginalCoverPath(s.DataDir, bookID)); err == nil {
		return // so does an uploaded one
	}
	if len(m.Cover) == 0 {
		return
	}
	thumb, err := media.Thumbnail(m.Cover)
	if err != nil {
		return
	}
	if err := media.WriteFileAtomic(library.BookCoverPath(s.DataDir, bookID), thumb); err != nil {
		return
	}
	_ = db.Exec(ctx, s.DB, `UPDATE books SET has_cover = 1, cover_color = ?, updated_at = datetime('now') WHERE id = ?`, media.DominantColor(thumb), bookID)
}

// StartRemoveSame removes, in the background, the duplicate covers of a managed library that are
// certain: level "same", removed by dropping pages, the default picture kept. Findings that need a
// decision ("different") are left for the person. A running job gives ErrDupRunning.
func (s *Service) StartRemoveSame(ctx context.Context, libID int64) error {
	l, err := s.loadLibrary(ctx, s.DB, libID)
	if err != nil {
		return err
	}
	if l.mode != "managed" {
		return ErrReadOnly
	}
	return s.dupStart(libID, "remove", func(ctx context.Context, r *dupRun) {
		books, err := s.DuplicateCovers(ctx, libID)
		if err != nil {
			r.update(func(st *DupStatus) { st.Error = err.Error() })
			return
		}
		var todo []DupBook
		for _, b := range books {
			if b.Finding.Level == media.DupSame && b.Finding.Action == media.DupRemove {
				todo = append(todo, b)
			}
		}
		r.update(func(st *DupStatus) { st.Total = len(todo) })
		for _, b := range todo {
			if ctx.Err() != nil {
				return
			}
			if _, err := s.RemoveDuplicateCover(ctx, b.BookID, -1); err != nil {
				s.log().Warn("duplicate covers: removal failed", "book", b.BookID, "err", err)
				r.update(func(st *DupStatus) { st.Failed++ })
			}
			r.update(func(st *DupStatus) { st.Done++ })
		}
	})
}
