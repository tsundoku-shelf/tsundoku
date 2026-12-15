package convert

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// Job is a row of the conversions table.
type Job struct {
	ID           int64   `json:"id"`
	BookID       *int64  `json:"book_id"`
	BookTitle    string  `json:"book_title"`
	LibraryID    int64   `json:"library_id"`
	SourceName   string  `json:"source_name"`
	SourceFormat string  `json:"source_format"`
	TargetFormat string  `json:"target_format"`
	Status       string  `json:"status"`
	Error        string  `json:"error"`
	CreatedAt    string  `json:"created_at"`
	StartedAt    *string `json:"started_at"`
	FinishedAt   *string `json:"finished_at"`
	// CanRestore: the original is still kept, so the conversion can be undone. In List it also means the
	// backup file is still there.
	CanRestore bool `json:"can_restore"`
	// Kind is "convert" (a format conversion) or "cover" (a duplicate cover removed from the file; the
	// format stays, source and output are the same file).
	Kind string `json:"kind"`
	// SeriesTitle and Number come from the book (null if it is standalone, unnumbered or gone).
	SeriesTitle *string  `json:"series_title"`
	Number      *float64 `json:"number"`
	// HasCover: the book has a cover; the HTTP layer turns it into a URL.
	HasCover bool `json:"-"`
	// CoverVer is books.updated_at in unix seconds, the version of the cover URL.
	CoverVer int64 `json:"-"`
	// BackupUntil is when the kept original expires (finished_at + the library's originals_keep_days). Only
	// List sets it, and only while the original is kept and its file exists; null if it is kept for ever.
	BackupUntil *string `json:"backup_until"`
	keepDays    int

	// Server paths. The HTTP layer only shows them to admins.
	SourcePath string `json:"source_path,omitempty"`
	BackupPath string `json:"backup_path,omitempty"`
	OutputPath string `json:"output_path,omitempty"`
}

const jobColumns = `c.id, c.book_id, COALESCE(b.title, ''), c.library_id, c.source_path, c.source_format,
	c.target_format, c.status, c.error, c.backup_path, c.output_path, c.created_at, c.started_at, c.finished_at,
	sr.title, b.number, COALESCE(b.has_cover, 0), l.originals_keep_days, c.kind,
	COALESCE(CAST(strftime('%s', b.updated_at) AS INTEGER), 0)`

// jobFrom is the FROM clause of every job query.
const jobFrom = ` FROM conversions c JOIN libraries l ON l.id = c.library_id LEFT JOIN books b ON b.id = c.book_id
	LEFT JOIN series sr ON sr.id = b.series_id`

func scanJob(row interface{ Scan(...any) error }) (*Job, error) {
	var j Job
	var book sql.NullInt64
	if err := row.Scan(&j.ID, &book, &j.BookTitle, &j.LibraryID, &j.SourcePath, &j.SourceFormat, &j.TargetFormat,
		&j.Status, &j.Error, &j.BackupPath, &j.OutputPath, &j.CreatedAt, &j.StartedAt, &j.FinishedAt,
		&j.SeriesTitle, &j.Number, &j.HasCover, &j.keepDays, &j.Kind, &j.CoverVer); err != nil {
		return nil, err
	}
	if book.Valid {
		j.BookID = &book.Int64
	}
	j.SourceName = filepath.Base(j.SourcePath)
	j.CanRestore = j.Status == "done" && j.BackupPath != "" && j.BookID != nil
	return &j, nil
}

// Get returns one job.
func (s *Service) Get(ctx context.Context, id int64) (*Job, error) {
	j, err := scanJob(s.DB.QueryRowContext(ctx,
		`SELECT `+jobColumns+jobFrom+` WHERE c.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// ListFilter selects jobs for List and Counts.
type ListFilter struct {
	LibraryID int64    // 0: all
	Statuses  []string // empty: all
	Limit     int      // default 50, at most 200
	// Cursor is the opaque value List returned as next (0: from the start).
	Cursor int64
	// Visible is a condition on c.library_id that limits the result to what the caller may see, with its
	// arguments. It must be built from constant strings; "" means no limit.
	Visible     string
	VisibleArgs []any
}

// Jobs are listed in two groups: first the ones that need attention or are in progress (running, queued,
// failed), then the finished ones (done, restored); newest first within a group. The cursor is the group
// in the top bits and the last job ID of the page below it, so paging is a keyset walk over the ID in
// either group and never counts rows.
const (
	cursorShift = 48
	cursorMask  = 1<<cursorShift - 1
)

var (
	hotStatuses  = []string{"running", "queued", "failed"}
	coldStatuses = []string{"done", "restored"}
)

func encodeCursor(group int, id int64) int64 { return int64(group)<<cursorShift | id }

// ValidCursor reports whether c is a cursor List may have returned.
func ValidCursor(c int64) bool { return c > 0 && c>>cursorShift <= 1 && c&cursorMask > 0 }

func intersect(want, of []string) []string {
	var out []string
	for _, s := range of {
		if len(want) == 0 || slices.Contains(want, s) {
			out = append(out, s)
		}
	}
	return out
}

// where builds the conditions shared by List and Counts (everything but the status and the cursor).
func (f ListFilter) where() (string, []any) {
	q := ` WHERE 1 = 1`
	var args []any
	if f.LibraryID != 0 {
		q += ` AND c.library_id = ?`
		args = append(args, f.LibraryID)
	}
	if f.Visible != "" {
		q += ` AND (` + f.Visible + `)`
		args = append(args, f.VisibleArgs...)
	}
	return q, args
}

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// List returns jobs, in progress or failed ones first and then finished ones, newest first in each, and
// the cursor of the next page (0 if this was the last).
func (s *Service) List(ctx context.Context, f ListFilter) ([]*Job, int64, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	groups := [][]string{intersect(f.Statuses, hotStatuses), intersect(f.Statuses, coldStatuses)}
	group, before := 0, int64(0)
	if f.Cursor > 0 {
		group, before = int(f.Cursor>>cursorShift), f.Cursor&cursorMask
	}
	if group == 0 && len(groups[0]) == 0 {
		group = 1 // a plain job ID as the cursor, for a filter that has only finished jobs
	}
	base, baseArgs := f.where()
	var out []*Job
	var next int64
	for ; group < 2; group++ {
		st := groups[group]
		if len(st) == 0 {
			continue
		}
		want := limit - len(out)
		q := `SELECT ` + jobColumns + jobFrom + base + ` AND c.status IN (` + marks(len(st)) + `)`
		args := append([]any{}, baseArgs...)
		for _, x := range st {
			args = append(args, x)
		}
		if before > 0 {
			q += ` AND c.id < ?`
			args = append(args, before)
		}
		q += ` ORDER BY c.id DESC LIMIT ?`
		args = append(args, want+1)
		got, err := s.queryJobs(ctx, q, args)
		if err != nil {
			return nil, 0, err
		}
		before = 0
		if len(got) > want {
			got = got[:want]
			out = append(out, got...)
			if want > 0 {
				next = encodeCursor(group, got[len(got)-1].ID)
			} else {
				next = encodeCursor(group, cursorMask) // this group has more, none of it fits this page
			}
			break
		}
		out = append(out, got...)
	}
	for _, j := range out {
		s.finishJob(j)
	}
	return out, next, nil
}

func (s *Service) queryJobs(ctx context.Context, q string, args []any) ([]*Job, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// finishJob checks the backup of a finished job (one stat) and sets BackupUntil. A backup whose file is
// gone no longer counts, so the list does not offer a restore that would fail.
func (s *Service) finishJob(j *Job) {
	if j.Status != "done" || j.BackupPath == "" {
		return
	}
	if !s.underOriginals(j.BackupPath) {
		j.CanRestore = false
		return
	}
	if _, err := os.Stat(j.BackupPath); err != nil {
		j.CanRestore = false
		return
	}
	if j.keepDays < 0 {
		return
	}
	fin := j.CreatedAt
	if j.FinishedAt != nil {
		fin = *j.FinishedAt
	}
	if t, err := time.ParseInLocation(stampLayout, fin, time.UTC); err == nil {
		until := t.AddDate(0, 0, j.keepDays).Format(stampLayout)
		j.BackupUntil = &until
	}
}

// Counts returns how many jobs there are per status (all five keys are set), for the library and
// visibility of the filter; its statuses and cursor are ignored.
func (s *Service) Counts(ctx context.Context, f ListFilter) (map[string]int, error) {
	base, args := f.where()
	rows, err := s.DB.QueryContext(ctx, `SELECT c.status, COUNT(*) FROM conversions c`+base+` GROUP BY c.status`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{"queued": 0, "running": 0, "done": 0, "failed": 0, "restored": 0}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

// RetryFailed puts every failed job that matches the filter back in the queue. Jobs that cannot be retried
// (the book is gone, no longer needs converting, or is queued again, or the library is read-only) are
// skipped. It returns how many it retried and how many it skipped.
func (s *Service) RetryFailed(ctx context.Context, f ListFilter) (retried, skipped int, err error) {
	base, args := f.where()
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id FROM conversions c`+base+` AND c.status = 'failed' ORDER BY c.id`, args...)
	if err != nil {
		return 0, 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	for _, id := range ids {
		if _, err := s.Retry(ctx, id); err != nil {
			if errors.Is(err, ErrNotFound) || errors.Is(err, ErrReadOnly) || errors.Is(err, ErrNotNeeded) ||
				errors.Is(err, ErrActive) || errors.Is(err, ErrNotRetry) {
				skipped++
				continue
			}
			return retried, skipped, err
		}
		retried++
	}
	return retried, skipped, nil
}

// BookFile describes the file of a book for the edit sheet.
type BookFile struct {
	LibraryID int64  `json:"library_id"`
	Format    string `json:"format"` // as FormatOf sees it: epub, kepub, mobi, cbr ...
	// FileName is the file's name without folders.
	FileName     string `json:"file_name"`
	Managed      bool   `json:"managed"`
	TargetFormat string `json:"target_format"` // "" if the library has none
	// NeedsConversion: the library is managed and the file is not in the target format.
	NeedsConversion bool `json:"needs_conversion"`
	// KeepDays is how long the library keeps the original of a converted file (-1: for ever, 0: not at all).
	KeepDays int `json:"keep_days"`
	// Job is the latest conversion of the book, if any.
	Job *BookFileJob `json:"job"`
}

// BookFileJob is a conversion job in short.
type BookFileJob struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
	// ErrorHeadline is the first line of a failed job's error.
	ErrorHeadline string `json:"error_headline,omitempty"`
}

// BookFileInfo returns the file info of a book, ErrNotFound if there is no such book.
func (s *Service) BookFileInfo(ctx context.Context, bookID int64) (*BookFile, error) {
	b, err := scanBookRow(s.DB.QueryRowContext(ctx, bookSelect+` WHERE b.id = ?`, bookID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := &BookFile{LibraryID: b.libID, Format: FormatOf(b.path), FileName: filepath.Base(b.path), Managed: b.mode == "managed",
		TargetFormat: b.target, NeedsConversion: b.needs()}
	if err := s.DB.QueryRowContext(ctx, `SELECT originals_keep_days FROM libraries WHERE id = ?`, b.libID).Scan(&out.KeepDays); err != nil {
		return nil, err
	}
	var j BookFileJob
	var msg string
	err = s.DB.QueryRowContext(ctx, `SELECT id, status, error FROM conversions WHERE book_id = ? AND kind = 'convert' ORDER BY id DESC LIMIT 1`, bookID).
		Scan(&j.ID, &j.Status, &msg)
	if err == nil {
		if j.Status == "failed" {
			j.ErrorHeadline = headline(msg)
		}
		out.Job = &j
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return out, nil
}

// headline is the first non-empty line of an error text, cut to a sensible length.
func headline(msg string) string {
	for _, l := range strings.Split(msg, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			if r := []rune(l); len(r) > 200 {
				l = string(r[:200]) + "..."
			}
			return l
		}
	}
	return ""
}

// ValidStatus reports whether s is a job status.
func ValidStatus(s string) bool {
	switch s {
	case "queued", "running", "done", "failed", "restored":
		return true
	}
	return false
}

// bookRow is what a conversion needs to know about a book and its library.
type bookRow struct {
	id, libID  int64
	path       string
	kind       library.Kind
	mode       string
	target     string
	convertPDF bool
}

func (b bookRow) needs() bool {
	return b.mode == "managed" && Needs(b.kind, b.target, FormatOf(b.path), b.convertPDF)
}

const bookSelect = `SELECT b.id, b.library_id, b.path, l.kind, l.mode, COALESCE(l.target_format, ''), l.convert_pdf
	FROM books b JOIN libraries l ON l.id = b.library_id`

func scanBookRow(row interface{ Scan(...any) error }) (bookRow, error) {
	var b bookRow
	var kind string
	err := row.Scan(&b.id, &b.libID, &b.path, &kind, &b.mode, &b.target, &b.convertPDF)
	b.kind = library.Kind(kind)
	return b, err
}

// EnqueueBook queues the conversion of one book. It fails with ErrReadOnly for a library that is not
// managed, ErrNotNeeded if the file already has the target format, and ErrActive (with the existing
// job) if the book is already queued or running.
func (s *Service) EnqueueBook(ctx context.Context, bookID int64) (*Job, error) {
	b, err := scanBookRow(s.DB.QueryRowContext(ctx, bookSelect+` WHERE b.id = ?`, bookID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if b.mode != "managed" {
		return nil, ErrReadOnly
	}
	if !b.needs() {
		return nil, ErrNotNeeded
	}
	var id int64
	err = s.DB.QueryRowContext(ctx, `
		INSERT INTO conversions (book_id, library_id, source_path, source_format, target_format, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING RETURNING id`,
		b.id, b.libID, b.path, FormatOf(b.path), b.target, s.stamp()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		var active int64
		if e := s.DB.QueryRowContext(ctx, `SELECT id FROM conversions WHERE book_id = ? AND status IN ('queued', 'running')`, b.id).Scan(&active); e == nil {
			j, _ := s.Get(ctx, active)
			return j, ErrActive
		}
		return nil, ErrActive
	}
	if err != nil {
		return nil, err
	}
	s.kick()
	return s.Get(ctx, id)
}

// EnqueueBooks queues the books among ids that need conversion: those in managed libraries with a
// target format whose file is not in that format yet. Others, and books that are already queued, are
// skipped. It returns how many jobs it added. The scanner and the request importer call it for what
// they just added; it does not wait for the conversion.
func (s *Service) EnqueueBooks(ctx context.Context, ids []int64) (int, error) {
	total := 0
	for len(ids) > 0 {
		chunk := ids[:min(len(ids), 400)]
		ids = ids[len(chunk):]
		marks := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := s.DB.QueryContext(ctx, bookSelect+` WHERE b.id IN (`+marks+`)`, args...)
		if err != nil {
			return total, err
		}
		var todo []bookRow
		for rows.Next() {
			b, err := scanBookRow(rows)
			if err != nil {
				rows.Close()
				return total, err
			}
			if b.needs() {
				todo = append(todo, b)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return total, err
		}
		if len(todo) == 0 {
			continue
		}
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return total, err
		}
		stamp := s.stamp()
		for _, b := range todo {
			res, err := tx.ExecContext(ctx, `
				INSERT OR IGNORE INTO conversions (book_id, library_id, source_path, source_format, target_format, created_at)
				VALUES (?, ?, ?, ?, ?, ?)`, b.id, b.libID, b.path, FormatOf(b.path), b.target, stamp)
			if err != nil {
				tx.Rollback()
				return total, err
			}
			n, _ := res.RowsAffected()
			total += int(n)
		}
		if err := tx.Commit(); err != nil {
			return total, err
		}
	}
	if total > 0 {
		s.kick()
	}
	return total, nil
}

// EnqueueLibrary queues every book of a managed library that needs conversion, in a single SQL
// statement, so it scales to libraries of any size. It returns the number of jobs added. A read-only
// library, or one without a target format, queues nothing.
func (s *Service) EnqueueLibrary(ctx context.Context, libID int64) (int, error) {
	var kind, mode, target string
	var pdf bool
	err := s.DB.QueryRowContext(ctx, `SELECT kind, mode, COALESCE(target_format, ''), convert_pdf FROM libraries WHERE id = ?`, libID).
		Scan(&kind, &mode, &target, &pdf)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if mode != "managed" {
		return 0, ErrReadOnly
	}
	cond, args := sourceCondition(library.Kind(kind), target, pdf)
	if cond == "" {
		return 0, nil
	}
	res, err := s.DB.ExecContext(ctx, `
		INSERT OR IGNORE INTO conversions (book_id, library_id, source_path, source_format, target_format, created_at)
		SELECT b.id, b.library_id, b.path,
		       CASE WHEN `+kepubSQL+` THEN 'kepub' ELSE b.format END, ?, ?
		FROM books b WHERE b.library_id = ? AND `+cond,
		append([]any{target, s.stamp(), libID}, args...)...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		s.kick()
	}
	return int(n), nil
}

// kepubSQL is true for a book whose file is a Kobo EPUB. It mirrors FormatOf.
const kepubSQL = `(b.format = 'epub' AND (lower(b.path) LIKE '%.kepub.epub' OR lower(b.path) LIKE '%.kepub'))`

// sourceCondition is the SQL form of Needs for the books b of one library: the books whose format
// needs conversion. "" if none does.
func sourceCondition(kind library.Kind, target string, convertPDF bool) (string, []any) {
	var parts []string
	var args []any
	for _, f := range needed(kind, target, convertPDF) {
		switch f {
		case FormatKepub:
			parts = append(parts, kepubSQL)
		case "epub":
			parts = append(parts, `(b.format = 'epub' AND NOT `+kepubSQL+`)`)
		default:
			parts = append(parts, `b.format = ?`)
			args = append(args, f)
		}
	}
	if len(parts) == 0 {
		return "", nil
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

// Retry puts a failed job back in the queue, for the book's current file. It fails with ErrActive if
// the book has another job queued or running.
func (s *Service) Retry(ctx context.Context, id int64) (*Job, error) {
	j, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if j.Status != "failed" {
		return nil, ErrNotRetry
	}
	if j.BookID == nil {
		return nil, fmt.Errorf("%w: the book no longer exists", ErrNotFound)
	}
	b, err := scanBookRow(s.DB.QueryRowContext(ctx, bookSelect+` WHERE b.id = ?`, *j.BookID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: the book no longer exists", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	if b.mode != "managed" {
		return nil, ErrReadOnly
	}
	if !b.needs() {
		return nil, ErrNotNeeded
	}
	res, err := s.DB.ExecContext(ctx, `
		UPDATE conversions SET status = 'queued', error = '', source_path = ?, source_format = ?, target_format = ?,
		       started_at = NULL, finished_at = NULL
		WHERE id = ? AND status = 'failed'`, b.path, FormatOf(b.path), b.target, id)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrActive
		}
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotRetry
	}
	s.kick()
	return s.Get(ctx, id)
}
