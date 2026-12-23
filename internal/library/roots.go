package library

import (
	"context"
	"database/sql"
)

// Roots returns the folders of a library in order, as stored in library_paths; nil if there are none. Callers
// that then fall back to libraries.root_path do so themselves.
func Roots(ctx context.Context, q interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, libraryID int64) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT path FROM library_paths WHERE library_id = ? ORDER BY position, id`, libraryID)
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
		out = append(out, p)
	}
	return out, rows.Err()
}
