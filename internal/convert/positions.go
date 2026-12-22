package convert

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// shiftPositions moves every user's reading position and marks of a book after r was removed from its
// file. updated_at stays: marks are ordered and the Kobo sync cursor runs by it.
func shiftPositions(ctx context.Context, tx *sql.Tx, bookID int64, r removal) error {
	if len(r.removed) == 0 {
		return nil
	}
	return mapPositions(ctx, tx, bookID, func(loc string, p float64) (string, float64) {
		return r.shift(loc), r.shiftPercent(p, loc)
	})
}

// unshiftRemoved is the inverse for Restore of job id: it takes back the removals of that job and of
// every later cover cleanup of the book, newest first, since the original replaces them all. The later
// ones can no longer be restored; their backups are returned for deletion after the commit.
func (s *Service) unshiftRemoved(ctx context.Context, tx *sql.Tx, bookID, id int64) (overtaken []string, err error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT c.id, c.target_format, c.removed_pages, c.backup_path FROM conversions c JOIN conversions j ON j.id = ?
		WHERE c.book_id = ? AND c.status = 'done'
		  AND (c.id = j.id OR (c.kind = 'cover' AND c.id > j.id AND c.finished_at >= j.finished_at))
		ORDER BY c.id DESC`, id, bookID)
	if err != nil {
		return nil, err
	}
	type job struct {
		id                      int64
		format, removed, backup string
	}
	var jobs []job
	for rows.Next() {
		var c job
		if err := rows.Scan(&c.id, &c.format, &c.removed, &c.backup); err != nil {
			rows.Close()
			return nil, err
		}
		jobs = append(jobs, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var pages sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT page_count FROM books WHERE id = ?`, bookID).Scan(&pages); err != nil {
		return nil, err
	}
	count := int(pages.Int64) // of the file before the step being taken back; 0 if unknown
	for _, c := range jobs {
		var removed []int
		if c.removed != "" && json.Unmarshal([]byte(c.removed), &removed) != nil {
			removed = nil
		}
		if len(removed) > 0 {
			r := removal{comic: media.Format(c.format) != media.EPUB, removed: removed}
			if count > 0 {
				count += len(removed)
				r.total = count
			}
			if err := mapPositions(ctx, tx, bookID, func(loc string, p float64) (string, float64) {
				return r.unshift(loc), r.unshiftPercent(p, loc)
			}); err != nil {
				return nil, err
			}
		}
		if c.id != id {
			if _, err := tx.ExecContext(ctx, `UPDATE conversions SET backup_path = '', removed_pages = '' WHERE id = ?`, c.id); err != nil {
				return nil, err
			}
			if c.backup != "" {
				overtaken = append(overtaken, c.backup)
			}
		}
	}
	return overtaken, nil
}

// mapPositions rewrites locator and percent of read_progress and book_marks of a book. The percentage
// of a completed book is never lowered.
func mapPositions(ctx context.Context, tx *sql.Tx, bookID int64, f func(loc string, percent float64) (string, float64)) error {
	for _, q := range []struct{ read, write string }{
		{`SELECT rowid, locator, percent, completed FROM read_progress WHERE book_id = ?`,
			`UPDATE read_progress SET locator = ?, percent = ? WHERE rowid = ?`},
		{`SELECT rowid, locator, percent, 0 FROM book_marks WHERE book_id = ?`,
			`UPDATE book_marks SET locator = ?, percent = ? WHERE rowid = ?`},
	} {
		rows, err := tx.QueryContext(ctx, q.read, bookID)
		if err != nil {
			return err
		}
		type row struct {
			id      int64
			locator string
			percent float64
		}
		var changed []row
		for rows.Next() {
			var r row
			var completed bool
			if err := rows.Scan(&r.id, &r.locator, &r.percent, &completed); err != nil {
				rows.Close()
				return err
			}
			loc, p := f(r.locator, r.percent)
			if completed {
				p = max(p, r.percent)
			}
			if loc != r.locator || p != r.percent {
				changed = append(changed, row{r.id, loc, p})
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, r := range changed {
			if _, err := tx.ExecContext(ctx, q.write, r.locator, r.percent, r.id); err != nil {
				return err
			}
		}
	}
	return nil
}
