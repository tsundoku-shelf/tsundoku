package convert

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// originalsDir is where the originals of converted files are kept.
func (s *Service) originalsDir() string { return filepath.Join(s.DataDir, "originals") }

// underOriginals reports whether p is inside the originals folder. Nothing outside it is ever deleted
// as a "backup".
func (s *Service) underOriginals(p string) bool {
	root := filepath.Clean(s.originalsDir()) + string(filepath.Separator)
	return strings.HasPrefix(filepath.Clean(p), root)
}

// prune removes empty folders above p up to the originals folder.
func (s *Service) prune(p string) {
	root := filepath.Clean(s.originalsDir())
	for d := filepath.Dir(p); strings.HasPrefix(d, root+string(filepath.Separator)); d = filepath.Dir(d) {
		if os.Remove(d) != nil {
			return
		}
	}
}

// sweepTemp removes working folders that an earlier run left in managed libraries.
func (s *Service) sweepTemp(ctx context.Context) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT root_path FROM libraries WHERE mode = 'managed'
		UNION SELECT p.path FROM library_paths p JOIN libraries l ON l.id = p.library_id WHERE l.mode = 'managed'`)
	if err != nil {
		return
	}
	var roots []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			rows.Close()
			s.log().Warn("convert: sweeping temporary files", "err", err)
			return
		}
		roots = append(roots, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		s.log().Warn("convert: sweeping temporary files", "err", err)
		return
	}
	for _, r := range roots {
		_ = os.RemoveAll(filepath.Join(r, tmpDirName))
	}
}

func (s *Service) cleanupLoop(ctx context.Context) {
	every := s.CleanupEvery
	if every <= 0 {
		every = time.Hour
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if n, err := s.Cleanup(ctx); err != nil && ctx.Err() == nil {
			s.log().Warn("convert: removing expired originals failed", "err", err)
		} else if n > 0 {
			s.log().Info("convert: expired originals removed", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Cleanup removes the originals whose retention (originals_keep_days of their library, counted from the
// end of the conversion) has run out. It returns how many it removed.
func (s *Service) Cleanup(ctx context.Context) (int, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT c.id, c.backup_path FROM conversions c JOIN libraries l ON l.id = c.library_id
		WHERE c.status = 'done' AND c.backup_path <> '' AND l.originals_keep_days >= 0
		  AND unixepoch(COALESCE(c.finished_at, c.created_at)) + l.originals_keep_days * 86400 <= ?`, s.now().Unix())
	if err != nil {
		return 0, err
	}
	type item struct {
		id   int64
		path string
	}
	var due []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.path); err != nil {
			rows.Close()
			return 0, err
		}
		due = append(due, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, it := range due {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		if s.underOriginals(it.path) {
			if err := os.Remove(it.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				s.log().Warn("convert: removing an expired original failed", "path", it.path, "err", err)
				continue
			}
			s.prune(it.path)
		}
		if err := db.Exec(ctx, s.DB, `UPDATE conversions SET backup_path = '' WHERE id = ?`, it.id); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Restore undoes a finished conversion: the original is put back where it was, the converted file is
// removed and the book points at the original again (same book ID, so progress and metadata stay). It
// fails with ErrNoBackup if the original is no longer kept, ErrReadOnly for a library that is no longer
// managed, and ErrConflict if something else sits where the original belongs. Reading positions and marks
// move back to where they were before pages were removed.
func (s *Service) Restore(ctx context.Context, id int64) (*Job, error) {
	s.init()
	j, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if j.Status != "done" {
		return nil, ErrNotRestored
	}
	if j.BackupPath == "" || !s.underOriginals(j.BackupPath) {
		return nil, ErrNoBackup
	}
	if j.BookID == nil {
		return nil, fmt.Errorf("%w: the book no longer exists", ErrNotFound)
	}
	var libID int64
	var curPath, mode string
	err = s.DB.QueryRowContext(ctx, `SELECT b.library_id, b.path, l.mode FROM books b JOIN libraries l ON l.id = b.library_id WHERE b.id = ?`, *j.BookID).
		Scan(&libID, &curPath, &mode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: the book no longer exists", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	if mode != "managed" {
		return nil, ErrReadOnly
	}
	if _, err := os.Stat(j.BackupPath); err != nil {
		_ = db.Exec(ctx, s.DB, `UPDATE conversions SET backup_path = '' WHERE id = ?`, id)
		return nil, ErrNoBackup
	}

	mu := s.gate.For(libID)
	mu.Lock()
	defer mu.Unlock()

	if curPath != j.OutputPath {
		return nil, fmt.Errorf("%w: the book's file is no longer the converted one", ErrConflict)
	}
	// A cleanup of a duplicate cover rewrote the file in place: the original replaces it.
	inPlace := j.SourcePath == j.OutputPath
	if _, err := os.Lstat(j.SourcePath); err == nil && !inPlace {
		return nil, fmt.Errorf("%w: %q exists", ErrConflict, filepath.Base(j.SourcePath))
	}
	// Put the original back as a link or a synced copy; the backup goes after the database is updated.
	if inPlace {
		if err := copyFileSync(j.BackupPath, j.SourcePath); err != nil {
			return nil, fmt.Errorf("putting the original back failed, nothing was changed: %w", err)
		}
	} else if err := os.Link(j.BackupPath, j.SourcePath); err != nil {
		if err := copyFileSync(j.BackupPath, j.SourcePath); err != nil {
			return nil, fmt.Errorf("putting the original back failed, nothing was changed: %w", err)
		}
	}
	committed := false
	defer func() {
		if !committed && !inPlace {
			os.Remove(j.SourcePath)
		}
	}()
	st, err := os.Stat(j.SourcePath)
	if err != nil {
		return nil, err
	}
	format := media.DetectFormat(j.SourcePath)
	pages, pagesSource := library.PageColumns(media.Read(j.SourcePath, format))
	hash, _ := hashOf(j.SourcePath, st.Size())

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	overtaken, err := s.unshiftRemoved(ctx, tx, *j.BookID, id)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE books SET named_path = CASE WHEN named_path = path THEN ? ELSE named_path END, path = ?, format = ?, size_bytes = ?, file_hash = ?, mtime = ?, page_count = ?, page_count_source = ?,
		       scan_error = NULL, writeback_spec = NULL, writeback_fp = NULL, duplicate_cover = NULL, updated_at = datetime('now')
		WHERE id = ?`, j.SourcePath, j.SourcePath, string(format), st.Size(), nullStr(hash), st.ModTime().UnixNano(), pages, pagesSource, *j.BookID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE conversions SET status = 'restored', backup_path = '', error = '' WHERE id = ?`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	committed = true
	for _, p := range overtaken {
		if s.underOriginals(p) {
			_ = os.Remove(p)
			s.prune(p)
		}
	}

	if !inPlace {
		if err := os.Remove(j.OutputPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.log().Warn("convert: removing the converted file failed", "path", j.OutputPath, "err", err)
		}
	}
	if err := os.Remove(j.BackupPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.log().Warn("convert: removing the backup failed", "path", j.BackupPath, "err", err)
	}
	s.prune(j.BackupPath)
	return s.Get(ctx, id)
}
