package convert

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Jeansy91/tsundoku/internal/library"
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
	// CanRestore: the original is still kept, so the conversion can be undone.
	CanRestore bool `json:"can_restore"`

	// Server paths. The HTTP layer only shows them to admins.
	SourcePath string `json:"source_path,omitempty"`
	BackupPath string `json:"backup_path,omitempty"`
	OutputPath string `json:"output_path,omitempty"`
}

const jobColumns = `c.id, c.book_id, COALESCE(b.title, ''), c.library_id, c.source_path, c.source_format,
	c.target_format, c.status, c.error, c.backup_path, c.output_path, c.created_at, c.started_at, c.finished_at`

func scanJob(row interface{ Scan(...any) error }) (*Job, error) {
	var j Job
	var book sql.NullInt64
	if err := row.Scan(&j.ID, &book, &j.BookTitle, &j.LibraryID, &j.SourcePath, &j.SourceFormat, &j.TargetFormat,
		&j.Status, &j.Error, &j.BackupPath, &j.OutputPath, &j.CreatedAt, &j.StartedAt, &j.FinishedAt); err != nil {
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
		`SELECT `+jobColumns+` FROM conversions c LEFT JOIN books b ON b.id = c.book_id WHERE c.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// ListFilter selects jobs for List.
type ListFilter struct {
	LibraryID int64  // 0: all
	Status    string // "": all
	Limit     int    // default 50, at most 200
	Cursor    int64  // return jobs with an ID below this one (0: from the newest)
	// Visible is a condition on c.library_id that limits the result to what the caller may see, with its
	// arguments. It must be built from constant strings; "" means no limit.
	Visible     string
	VisibleArgs []any
}

// List returns jobs, newest first, and the cursor of the next page (0 if this was the last).
func (s *Service) List(ctx context.Context, f ListFilter) ([]*Job, int64, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	q := `SELECT ` + jobColumns + ` FROM conversions c LEFT JOIN books b ON b.id = c.book_id WHERE 1 = 1`
	var args []any
	if f.LibraryID != 0 {
		q += ` AND c.library_id = ?`
		args = append(args, f.LibraryID)
	}
	if f.Status != "" {
		q += ` AND c.status = ?`
		args = append(args, f.Status)
	}
	if f.Cursor > 0 {
		q += ` AND c.id < ?`
		args = append(args, f.Cursor)
	}
	if f.Visible != "" {
		q += ` AND (` + f.Visible + `)`
		args = append(args, f.VisibleArgs...)
	}
	q += ` ORDER BY c.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var next int64
	if len(out) > limit {
		out = out[:limit]
		next = out[len(out)-1].ID
	}
	return out, next, nil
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
