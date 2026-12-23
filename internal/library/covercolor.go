package library

import (
	"context"
	"database/sql"
	"os"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// BackfillCoverColors computes the cover colour of books that have a cover but no colour yet (books scanned before
// colours existed, or covers that were replaced without one). It works in small batches so it never holds the
// database for long, and marks books whose cover cannot be read with ” so they are not tried again.
func BackfillCoverColors(ctx context.Context, db *sql.DB, dataDir string) (int, error) {
	done := 0
	for {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		rows, err := db.QueryContext(ctx, `SELECT id FROM books WHERE has_cover = 1 AND cover_color IS NULL LIMIT 200`)
		if err != nil {
			return done, err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return done, err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return done, err
		}
		if len(ids) == 0 {
			return done, nil
		}
		for _, id := range ids {
			color := ""
			if data, err := os.ReadFile(BookCoverPath(dataDir, id)); err == nil {
				color = media.DominantColor(data)
			}
			if _, err := db.ExecContext(ctx, `UPDATE books SET cover_color = ? WHERE id = ? AND cover_color IS NULL`, color, id); err != nil {
				return done, err
			}
			done++
		}
	}
}
