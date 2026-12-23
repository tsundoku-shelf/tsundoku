package library

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// Values of books.page_count_source; NULL means the count was not read from the file yet.
const (
	pagesCounted   = "file"
	pagesEstimated = "estimate"
	pagesUnknown   = "" // the file was read, it has no count
)

// PageColumns returns the values of books.page_count and books.page_count_source for what reading a
// file found. A file that could not be read and gave no count leaves both NULL, so it is tried again.
func PageColumns(m *media.Meta, readErr error) (pages, source any) {
	switch {
	case m != nil && m.PageCount > 0 && m.PagesEstimated:
		return m.PageCount, pagesEstimated
	case m != nil && m.PageCount > 0:
		return m.PageCount, pagesCounted
	case m == nil || readErr != nil:
		return nil, nil
	}
	return nil, pagesUnknown
}

// BackfillPageCounts reads the page count of the books that do not have one from their file yet (books
// scanned before the count was derived from the file). It reads one file at a time and holds no query
// open meanwhile. Files that cannot be read (or are not mounted) or changed since the last scan are
// skipped and tried again at the next start. It changes neither updated_at nor the write-back state:
// the book itself did not change.
func BackfillPageCounts(ctx context.Context, db *sql.DB, log *slog.Logger) (done, skipped int, err error) {
	type book struct {
		id, mtime    int64
		path, format string
	}
	for last := int64(0); ; {
		rows, err := db.QueryContext(ctx, `SELECT id, path, format, COALESCE(mtime, 0) FROM books
			WHERE page_count_source IS NULL AND id > ? ORDER BY id LIMIT 200`, last)
		if err != nil {
			return done, skipped, err
		}
		var books []book
		for rows.Next() {
			var b book
			if err := rows.Scan(&b.id, &b.path, &b.format, &b.mtime); err != nil {
				rows.Close()
				return done, skipped, err
			}
			books = append(books, b)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return done, skipped, err
		}
		if len(books) == 0 {
			return done, skipped, nil
		}
		for _, b := range books {
			if err := ctx.Err(); err != nil {
				return done, skipped, err
			}
			last = b.id
			unchanged := func() bool {
				st, err := os.Stat(b.path)
				return err == nil && st.Mode().IsRegular() && st.ModTime().UnixNano() == b.mtime
			}
			if !unchanged() {
				skipped++
				continue
			}
			m, readErr := media.ReadPages(ctx, b.path, media.Format(b.format))
			pages, source := PageColumns(m, readErr)
			if source == nil || !unchanged() {
				if readErr != nil && log != nil {
					log.Debug("page counts: could not read file", "path", b.path, "err", readErr)
				}
				skipped++
				continue
			}
			for attempt := 0; ; attempt++ {
				res, err := db.ExecContext(ctx, `UPDATE books SET page_count = ?, page_count_source = ?
					WHERE id = ? AND page_count_source IS NULL AND path = ? AND COALESCE(mtime, 0) = ?`,
					pages, source, b.id, b.path, b.mtime)
				if err == nil {
					if n, _ := res.RowsAffected(); n > 0 {
						done++
					}
					break
				}
				if !isBusy(err) || attempt+1 >= writeAttempts {
					return done, skipped, err
				}
				select {
				case <-ctx.Done():
					return done, skipped, ctx.Err()
				case <-time.After(time.Duration(attempt+1) * 100 * time.Millisecond):
				}
			}
		}
	}
}
