package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

// Errors of BookService; the HTTP layer maps them to status codes.
var (
	ErrBookNotFound   = errors.New("book not found")
	ErrSeriesNotFound = errors.New("series not found in this library")
	ErrInvalid        = errors.New("invalid input")
	// ErrFileOutside: the book's file is not inside a folder of its library, so it is not touched.
	ErrFileOutside = errors.New("the file is not inside a library folder")
)

// BookService changes single books by hand: their series, and deleting them. Everything it does to
// files is limited to managed libraries; read-only libraries are never touched.
type BookService struct {
	DB      *sql.DB
	DataDir string // covers and the trash live here
	// Gate, if set, is held for writing while a file is moved or removed, so no scan sees it half way.
	Gate *Gate
	Log  *slog.Logger
	// Now replaces the clock in tests.
	Now func() time.Time
}

func (s *BookService) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func (s *BookService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// SeriesChange says where a book goes. SeriesID joins an existing series of the library, NewTitle a
// series of that title (created if the library has none of it); with neither the book leaves its series.
// Number is the volume number; nil means none.
type SeriesChange struct {
	SeriesID *int64
	NewTitle string
	Number   *float64
}

// SeriesResult is the state of the book after SetSeries.
type SeriesResult struct {
	BookID    int64
	LibraryID int64
	// SeriesID is nil if the book has no series now.
	SeriesID *int64
	Title    string
	Number   *float64
	// OldSeriesID is the series the book left, 0 if it had none or is still in it.
	OldSeriesID int64
	OldRemoved  bool // the old series had no other books and was removed
}

const maxSeriesTitle = 500

// SetSeries puts a book into a series, changes its number or takes it out of its series. The choice is
// remembered (books.series_manual), so scans, forced ones too, keep it. The old series is removed if
// it is empty now, like the scanner does.
func (s *BookService) SetSeries(ctx context.Context, bookID int64, in SeriesChange) (*SeriesResult, error) {
	in.NewTitle = strings.TrimSpace(in.NewTitle)
	if in.SeriesID != nil && in.NewTitle != "" {
		return nil, fmt.Errorf("%w: choose a series or a new title, not both", ErrInvalid)
	}
	if utf8.RuneCountInString(in.NewTitle) > maxSeriesTitle || !utf8.ValidString(in.NewTitle) {
		return nil, fmt.Errorf("%w: the series title is too long", ErrInvalid)
	}
	if in.Number != nil && (*in.Number < 0 || *in.Number > 100000 || *in.Number != *in.Number) {
		return nil, fmt.Errorf("%w: number must be between 0 and 100000", ErrInvalid)
	}
	var res *SeriesResult
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		r, err := s.setSeries(ctx, tx, bookID, in)
		res = r
		return err
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (s *BookService) setSeries(ctx context.Context, tx *sql.Tx, bookID int64, in SeriesChange) (*SeriesResult, error) {
	// The first statement of a transaction is a write, so a concurrent writer cannot break it half way.
	r, err := tx.ExecContext(ctx, `UPDATE books SET id = id WHERE id = ?`, bookID)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil, ErrBookNotFound
	}
	var libID int64
	var oldSeries sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT library_id, series_id FROM books WHERE id = ?`, bookID).Scan(&libID, &oldSeries); err != nil {
		return nil, err
	}

	var seriesID any
	var seriesTitle string
	switch {
	case in.SeriesID != nil:
		err := tx.QueryRowContext(ctx, `SELECT id, title FROM series WHERE id = ? AND library_id = ?`, *in.SeriesID, libID).
			Scan(new(int64), &seriesTitle)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrSeriesNotFound
		}
		if err != nil {
			return nil, err
		}
		seriesID = *in.SeriesID
	case in.NewTitle != "":
		id, title, err := s.seriesByTitle(ctx, tx, libID, bookID, in.NewTitle)
		if err != nil {
			return nil, err
		}
		seriesID, seriesTitle = id, title
	}

	var number any
	if seriesID != nil && in.Number != nil {
		number = *in.Number
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE books SET series_id = ?, number = ?, series_manual = 1, updated_at = datetime('now')
		WHERE id = ?`, seriesID, number, bookID); err != nil {
		return nil, err
	}
	// The number is a manual value now: providers do not replace it.
	if number != nil {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES ('book', ?, 'number', '', 'manual')
			ON CONFLICT (target_type, target_id, field) DO UPDATE SET provider = '', kind = 'manual'`, bookID)
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM metadata_field_sources WHERE target_type = 'book' AND target_id = ? AND field = 'number'`, bookID)
	}
	if err != nil {
		return nil, err
	}

	out := &SeriesResult{BookID: bookID, LibraryID: libID, Title: seriesTitle}
	if seriesID != nil {
		id := seriesID.(int64)
		out.SeriesID = &id
	}
	if in.Number != nil && seriesID != nil {
		n := *in.Number
		out.Number = &n
	}
	if oldSeries.Valid && (out.SeriesID == nil || *out.SeriesID != oldSeries.Int64) {
		out.OldSeriesID = oldSeries.Int64
		removed, err := removeSeriesIfUnused(ctx, tx, s.DataDir, oldSeries.Int64)
		if err != nil {
			return nil, err
		}
		out.OldRemoved = removed
	}
	return out, nil
}

// seriesByTitle finds the series of the library with this title (any case), or creates it. A new one
// has no folder; it takes the first author of the book, like a series the scanner makes of its folder.
func (s *BookService) seriesByTitle(ctx context.Context, tx *sql.Tx, libID, bookID int64, title string) (int64, string, error) {
	var id int64
	var existing string
	err := tx.QueryRowContext(ctx, `
		SELECT id, title FROM series WHERE library_id = ? AND lower(title) = lower(?) ORDER BY id LIMIT 1`, libID, title).
		Scan(&id, &existing)
	if err == nil {
		return id, existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, "", err
	}
	var author sql.NullInt64
	_ = tx.QueryRowContext(ctx, `
		SELECT ba.author_id FROM book_authors ba WHERE ba.book_id = ?
		ORDER BY CASE ba.role WHEN 'author' THEN 0 WHEN 'writer' THEN 1 ELSE 2 END, ba.rowid LIMIT 1`, bookID).Scan(&author)
	err = tx.QueryRowContext(ctx, `
		INSERT INTO series (id, library_id, scan_key, title, sort_title, author_id)
		VALUES (`+db.NextSeriesID+`, ?, ?, ?, ?, ?)
		ON CONFLICT (library_id, scan_key) DO UPDATE SET title = series.title
		RETURNING id`, libID, "manual:"+strings.ToLower(title), title, sortTitle(title), author).Scan(&id)
	if err != nil {
		return 0, "", err
	}
	return id, title, nil
}

// inTx runs fn in a transaction, trying again when another writer holds the database (SQLITE_BUSY is
// returned at once in some cases and busy_timeout does not apply).
func (s *BookService) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	for attempt := 0; ; attempt++ {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err = fn(tx); err == nil {
			err = tx.Commit()
		} else {
			tx.Rollback()
		}
		if err == nil || attempt >= 6 || !strings.Contains(err.Error(), "SQLITE_BUSY") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 40 * time.Millisecond):
		}
	}
}

// FileOutcome says what happened to the file of a deleted book.
type FileOutcome string

const (
	FileTrashed FileOutcome = "trashed" // moved to the trash in the data folder; recoverable
	FileDeleted FileOutcome = "deleted" // removed for good (the library keeps no originals) or already gone
	FileKept    FileOutcome = "kept"    // read-only library: the file stays, the book is hidden
)

// DeleteResult is what Delete did.
type DeleteResult struct {
	BookID    int64
	LibraryID int64
	Title     string
	// SeriesID is the series the book was in; SeriesRemoved says it was removed because it is empty now.
	SeriesID      int64
	SeriesRemoved bool
	File          FileOutcome
	// TrashPath is where a trashed file is.
	TrashPath string
}

// TrashDir is where deleted files of managed libraries are kept.
func TrashDir(dataDir string) string { return filepath.Join(dataDir, "trash") }

// Delete removes a book. In a managed library its file goes to the trash (DataDir/trash/<library>/...),
// or is removed for good if the library keeps no originals (originals_keep_days = 0); only files inside a
// folder of the library are touched, and a symbolic link is removed without touching what it points to. In
// a read-only library the file is never touched: the book is hidden instead, so the next scan does not add
// it again (book_exclusions). The database row goes with everything that hangs on it (progress, matches,
// search entry, covers); series and authors that are empty now go too.
func (s *BookService) Delete(ctx context.Context, bookID int64) (*DeleteResult, error) {
	var libID int64
	if err := s.DB.QueryRowContext(ctx, `SELECT library_id FROM books WHERE id = ?`, bookID).Scan(&libID); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBookNotFound
	} else if err != nil {
		return nil, err
	}
	if s.Gate != nil {
		mu := s.Gate.For(libID)
		mu.Lock()
		defer mu.Unlock()
	}

	var (
		path, title string
		hash        sql.NullString
		series      sql.NullInt64
		mode        string
		keepDays    int
	)
	err := s.DB.QueryRowContext(ctx, `
		SELECT b.path, b.title, b.file_hash, b.series_id, l.mode, l.originals_keep_days
		FROM books b JOIN libraries l ON l.id = b.library_id WHERE b.id = ?`, bookID).
		Scan(&path, &title, &hash, &series, &mode, &keepDays)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBookNotFound
	}
	if err != nil {
		return nil, err
	}
	res := &DeleteResult{BookID: bookID, LibraryID: libID, Title: title, File: FileKept}
	if series.Valid {
		res.SeriesID = series.Int64
	}

	var undo func()
	if mode == "managed" {
		roots, err := s.roots(ctx, libID)
		if err != nil {
			return nil, err
		}
		res.File, res.TrashPath, undo, err = s.removeFile(libID, bookID, path, roots, keepDays)
		if err != nil {
			return nil, err
		}
	}

	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if mode != "managed" {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO book_exclusions (library_id, path, file_hash, title) VALUES (?, ?, ?, ?)
				ON CONFLICT (library_id, path) DO UPDATE SET file_hash = excluded.file_hash, title = excluded.title`,
				libID, path, hash, title); err != nil {
				return err
			}
		}
		r, err := tx.ExecContext(ctx, `DELETE FROM books WHERE id = ?`, bookID)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrBookNotFound
		}
		if series.Valid {
			res.SeriesRemoved, err = removeSeriesIfUnused(ctx, tx, s.DataDir, series.Int64)
			if err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `
			DELETE FROM authors
			WHERE NOT EXISTS (SELECT 1 FROM book_authors ba WHERE ba.author_id = authors.id)
			  AND NOT EXISTS (SELECT 1 FROM series s WHERE s.author_id = authors.id)
			  AND NOT EXISTS (SELECT 1 FROM series_authors sa WHERE sa.author_id = authors.id)`)
		return err
	})
	if err != nil {
		if undo != nil {
			undo() // the book stays, so does its file
		}
		return nil, err
	}
	os.Remove(BookCoverPath(s.DataDir, bookID))
	os.Remove(BookOriginalCoverPath(s.DataDir, bookID))
	s.purgeTrash(ctx)
	return res, nil
}

func (s *BookService) roots(ctx context.Context, libID int64) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT path FROM library_paths WHERE library_id = ? ORDER BY position, id`, libID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		if abs, err := filepath.Abs(p); err == nil {
			out = append(out, abs)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		var p string
		if err := s.DB.QueryRowContext(ctx, `SELECT root_path FROM libraries WHERE id = ?`, libID).Scan(&p); err != nil {
			return nil, err
		}
		if abs, err := filepath.Abs(p); err == nil {
			out = append(out, abs)
		}
	}
	return out, nil
}

// within reports whether p is strictly inside root.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// removeFile takes the file of a book out of its library folder. undo puts it back.
func (s *BookService) removeFile(libID, bookID int64, path string, roots []string, keepDays int) (out FileOutcome, trash string, undo func(), err error) {
	inside := false
	for _, r := range roots {
		if within(r, path) {
			inside = true
			break
		}
	}
	if !inside {
		return "", "", nil, ErrFileOutside
	}
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return FileDeleted, "", nil, nil // already gone
	}
	if err != nil {
		return "", "", nil, err
	}
	// A link is removed itself; what it points to may be anywhere and is not ours.
	if st.Mode()&os.ModeSymlink != 0 || keepDays == 0 {
		if err := os.Remove(path); err != nil {
			return "", "", nil, err
		}
		s.pruneDirs(path, roots)
		return FileDeleted, "", nil, nil
	}
	if !st.Mode().IsRegular() {
		return "", "", nil, fmt.Errorf("%w: not a regular file", ErrInvalid)
	}
	dir := filepath.Join(TrashDir(s.DataDir), fmt.Sprint(libID), fmt.Sprintf("%d-%d", bookID, s.now().Unix()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", nil, err
	}
	dst := filepath.Join(dir, filepath.Base(path))
	if err := moveFile(path, dst); err != nil {
		os.Remove(dir)
		return "", "", nil, fmt.Errorf("moving the file to the trash: %w", err)
	}
	// Where it came from, for putting it back by hand.
	_ = os.WriteFile(filepath.Join(dir, "ORIGIN.txt"), []byte(path+"\n"), 0o644)
	s.pruneDirs(path, roots)
	undo = func() {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			if err := moveFile(dst, path); err != nil {
				s.log().Error("books: could not put a file back", "path", path, "trash", dst, "err", err)
				return
			}
			os.RemoveAll(dir)
		}
	}
	return FileTrashed, dst, undo, nil
}

// pruneDirs removes the folders above path that are empty now, up to the library folder.
func (s *BookService) pruneDirs(path string, roots []string) {
	for _, r := range roots {
		if !within(r, path) {
			continue
		}
		for d := filepath.Dir(path); within(r, d); d = filepath.Dir(d) {
			if os.Remove(d) != nil { // fails for a folder that is not empty
				return
			}
		}
	}
}

// moveFile renames, or copies and removes across file systems.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	return os.Remove(src)
}

// purgeTrash removes trash entries older than the library's originals_keep_days (-1 keeps them for ever).
func (s *BookService) purgeTrash(ctx context.Context) {
	base := TrashDir(s.DataDir)
	libs, err := os.ReadDir(base)
	if err != nil {
		return
	}
	for _, l := range libs {
		var days int
		var id int64
		if _, err := fmt.Sscan(l.Name(), &id); err != nil {
			continue
		}
		if err := s.DB.QueryRowContext(ctx, `SELECT originals_keep_days FROM libraries WHERE id = ?`, id).Scan(&days); err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				continue
			}
			days = 30 // the library is gone
		}
		if days < 0 {
			continue
		}
		entries, _ := os.ReadDir(filepath.Join(base, l.Name()))
		for _, e := range entries {
			info, err := e.Info()
			if err != nil || s.now().Sub(info.ModTime()) < time.Duration(days)*24*time.Hour {
				continue
			}
			if err := os.RemoveAll(filepath.Join(base, l.Name(), e.Name())); err != nil {
				s.log().Warn("books: removing an expired trash entry failed", "entry", e.Name(), "err", err)
			}
		}
		os.Remove(filepath.Join(base, l.Name())) // only succeeds when empty
	}
}
