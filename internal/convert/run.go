package convert

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// minOutputBytes is the smallest file accepted as the result of a conversion.
const minOutputBytes = 256

// lib is a library as a conversion sees it.
type lib struct {
	id         int64
	kind       library.Kind
	mode       string
	target     string
	convertPDF bool
	keepDays   int
	writeback  bool
	roots      []string
}

func (s *Service) loadLibrary(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, id int64) (*lib, error) {
	l := &lib{id: id}
	var kind, root string
	err := q.QueryRowContext(ctx, `
		SELECT kind, mode, COALESCE(target_format, ''), convert_pdf, originals_keep_days, writeback, root_path
		FROM libraries WHERE id = ?`, id).Scan(&kind, &l.mode, &l.target, &l.convertPDF, &l.keepDays, &l.writeback, &root)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("the library no longer exists")
	}
	if err != nil {
		return nil, err
	}
	l.kind = library.Kind(kind)
	rows, err := q.QueryContext(ctx, `SELECT path FROM library_paths WHERE library_id = ? ORDER BY position, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		l.roots = append(l.roots, p)
	}
	if len(l.roots) == 0 {
		l.roots = []string{root}
	}
	return l, rows.Err()
}

// rootOf returns the library folder that holds p.
func (l *lib) rootOf(p string) (string, bool) {
	best := ""
	for _, r := range l.roots {
		r = filepath.Clean(r)
		if strings.HasPrefix(p, r+string(filepath.Separator)) && len(r) > len(best) {
			best = r
		}
	}
	return best, best != ""
}

// task is one running conversion.
type task struct {
	job    *Job
	lib    *lib
	bookID int64
	src    string
	srcFmt string
	root   string
	info   os.FileInfo // of the source when the job began
	tmp    string
	// expectPages, if above 0, is the fewest pages the converted comic may have.
	expectPages int
}

// run converts the file of a job and swaps it in. Any error leaves the original in place.
func (s *Service) run(ctx context.Context, j *Job) error {
	if j.BookID == nil {
		return errors.New("the book no longer exists")
	}
	var libID int64
	var path string
	err := s.DB.QueryRowContext(ctx, `SELECT library_id, path FROM books WHERE id = ?`, *j.BookID).Scan(&libID, &path)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("the book no longer exists")
	}
	if err != nil {
		return err
	}
	l, err := s.loadLibrary(ctx, s.DB, libID)
	if err != nil {
		return err
	}
	// The one place that decides, whatever queued the job: read-only libraries are never touched.
	if l.mode != "managed" {
		return ErrReadOnly
	}
	srcFmt := FormatOf(path)
	if !Needs(l.kind, l.target, srcFmt, l.convertPDF) {
		return fmt.Errorf("%w (%s file, target %q)", ErrNotNeeded, srcFmt, l.target)
	}
	root, ok := l.rootOf(path)
	if !ok {
		return errors.New("the file is outside the folders of its library")
	}
	st, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("the file is not readable: %w", err)
	}
	if !st.Mode().IsRegular() {
		return errors.New("the file is not a regular file (symbolic links are not converted)")
	}
	_ = db.Exec(ctx, s.DB, `UPDATE conversions SET source_path = ?, source_format = ?, target_format = ?, library_id = ? WHERE id = ?`,
		path, srcFmt, l.target, libID, j.ID)

	tmpRoot := filepath.Join(root, tmpDirName)
	if err := os.MkdirAll(tmpRoot, 0o755); err != nil {
		return fmt.Errorf("cannot create a working folder in the library: %w", err)
	}
	tmp, err := os.MkdirTemp(tmpRoot, fmt.Sprintf("job-%d-", j.ID))
	if err != nil {
		return fmt.Errorf("cannot create a working folder in the library: %w", err)
	}
	defer func() {
		os.RemoveAll(tmp)
		os.Remove(tmpRoot) // only succeeds if empty
	}()

	t := &task{job: j, lib: l, bookID: *j.BookID, src: path, srcFmt: srcFmt, root: root, info: st, tmp: tmp}
	out, err := s.convertFile(ctx, t)
	if err != nil {
		return err
	}
	meta, err := validateOutput(out, l.target, t.expectPages)
	if err != nil {
		return fmt.Errorf("the converted file failed validation, the original is untouched: %w", err)
	}
	return s.swap(ctx, t, out, meta)
}

// convertFile produces the converted file in the task's temp folder and returns its path.
func (s *Service) convertFile(ctx context.Context, t *task) (string, error) {
	switch t.lib.kind {
	case library.KindBook:
		return s.convertBook(ctx, t)
	}
	return s.convertComic(ctx, t)
}

// runTool runs a tool with the service's time limit.
func (s *Service) runTool(ctx context.Context, tool string, args ...string) (Output, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	out, err := s.runner().Run(ctx, tool, args...)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return out, fmt.Errorf("%s did not finish within %s and was stopped", tool, s.timeout())
	}
	return out, err
}

// destPath is where the converted file goes: next to the original, same name, new extension.
func destPath(src, target string) string {
	return filepath.Join(filepath.Dir(src), library.Stem(filepath.Base(src))+outputExt(target))
}

// swap replaces the original with the converted file, keeps the original as the library asks, and
// updates the book row in place.
func (s *Service) swap(ctx context.Context, t *task, out string, meta *media.Meta) error {
	dest := destPath(t.src, t.lib.target)
	if dest == t.src {
		return errors.New("the converted file would replace itself")
	}
	if err := syncFile(out); err != nil {
		return fmt.Errorf("writing the converted file: %w", err)
	}
	_ = os.Chmod(out, t.info.Mode().Perm())
	outInfo, err := os.Stat(out)
	if err != nil {
		return err
	}
	hash, _ := library.QuickHash(out, outInfo.Size())

	// Keep the original first: copying can take long and must not happen while the swap holds the lock.
	backup := ""
	if t.lib.keepDays != 0 {
		var err error
		if backup, err = s.backup(t); err != nil {
			return fmt.Errorf("keeping the original failed, nothing was changed: %w", err)
		}
	}

	if err := s.swapLocked(ctx, t, out, dest, backup, outInfo, hash, meta); err != nil {
		if backup != "" {
			os.Remove(backup)
		}
		return err
	}
	if t.lib.writeback && s.Writeback != nil {
		// A failure here leaves a valid converted file; the metadata job of the library catches up later.
		if err := s.Writeback(context.WithoutCancel(ctx), t.bookID); err != nil {
			s.log().Warn("convert: writing metadata into the converted file failed", "book", t.bookID, "err", err)
		}
	}
	return nil
}

// swapLocked is the part of the swap that excludes scans of the library.
func (s *Service) swapLocked(ctx context.Context, t *task, out, dest, backup string, outInfo os.FileInfo, hash string, meta *media.Meta) error {
	mu := s.gate.For(t.lib.id)
	mu.Lock()
	defer mu.Unlock()

	// The file must be what we converted.
	now, err := os.Lstat(t.src)
	if err != nil || now.Size() != t.info.Size() || !now.ModTime().Equal(t.info.ModTime()) {
		return errors.New("the file changed while it was being converted; try again")
	}
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("a file named %q already exists in that folder", filepath.Base(dest))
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
		return errors.New("the book moved while it was being converted; try again")
	}
	if err := os.Rename(out, dest); err != nil {
		return fmt.Errorf("moving the converted file into place: %w", err)
	}
	undo := func() { _ = os.Rename(dest, out) }
	syncDir(filepath.Dir(dest))

	format := string(media.DetectFormat(dest))
	pages, pagesSource := library.PageColumns(meta, nil)
	if _, err := tx.ExecContext(ctx, `
		UPDATE books SET path = ?, format = ?, size_bytes = ?, file_hash = ?, mtime = ?, page_count = ?, page_count_source = ?,
		       scan_error = NULL, writeback_spec = NULL, writeback_fp = NULL, duplicate_cover = NULL, updated_at = datetime('now')
		WHERE id = ?`, dest, format, outInfo.Size(), nullStr(hash), outInfo.ModTime().UnixNano(), pages, pagesSource, t.bookID); err != nil {
		undo()
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE conversions SET status = 'done', error = '', output_path = ?, backup_path = ?, source_path = ?, finished_at = ?
		WHERE id = ?`, dest, backup, t.src, s.stamp(), t.job.ID); err != nil {
		undo()
		return err
	}
	if err := tx.Commit(); err != nil {
		undo()
		return err
	}

	// Committed. The original is safe in the backup (or not wanted); remove it from the library.
	if rmErr := os.Remove(t.src); rmErr != nil {
		s.log().Warn("convert: removing the original failed", "path", t.src, "err", rmErr)
		_ = db.Exec(context.WithoutCancel(ctx), s.DB, `UPDATE conversions SET error = ? WHERE id = ?`,
			"converted, but the original could not be removed: "+rmErr.Error(), t.job.ID)
	}
	syncDir(filepath.Dir(t.src))
	return nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// backup stores the original under DataDir/originals/<library id>/<path relative to the library folder>.
// A hard link is tried first (instant, same file system), else the file is copied and synced.
func (s *Service) backup(t *task) (string, error) {
	rel, err := filepath.Rel(t.root, t.src)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(s.DataDir, "originals", fmt.Sprint(t.lib.id), rel)
	if _, err := os.Lstat(dst); err == nil {
		dst = fmt.Sprintf("%s.%d", dst, t.job.ID) // an older backup of a file of the same name
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if err := os.Link(t.src, dst); err == nil {
		return dst, nil
	}
	if err := copyFileSync(t.src, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// copyFileSync copies src to dst (which must not exist) and syncs it before the name appears.
func copyFileSync(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".copy-*")
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		return err
	}
	if err := tmp.Chmod(st.Mode().Perm()); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chtimes(tmp.Name(), time.Now(), st.ModTime())
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return err
	}
	ok = true
	syncDir(filepath.Dir(dst))
	return nil
}

func syncFile(p string) error {
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// syncDir makes a rename or removal in dir durable; best effort.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}

func hashOf(p string, size int64) (string, error) { return library.QuickHash(p, size) }
