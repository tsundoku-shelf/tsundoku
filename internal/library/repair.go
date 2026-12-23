package library

import (
	"context"
	"database/sql"
	"os"
)

// execer is what *sql.DB and *sql.Tx have in common.
type execer interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

// RepairAuthorSeries finds series of a book library that are named like the author of every book in
// them ("Angie Thomas", "Tolkien, J.R.R."), takes the books out of them and removes the emptied
// series. Earlier scans made such series of "_oneshots/Author/Title" and "Author/Author/Title".
// A genuine series that only contains an author's name ("Rick Riordan's Percy Jackson") is not touched.
//
// A series somebody watches or put in a collection is left as it is, books included: deleting it
// would silently drop the watch or the collection entry.
// It returns the number of books detached and series removed. Only series whose title appears among
// the author names of its books are read, in one query, so it is cheap for large libraries.
func RepairAuthorSeries(ctx context.Context, db execer, dataDir string, libID int64) (books, removed int, err error) {
	rows, err := db.QueryContext(ctx, `
		SELECT s.id, s.title, b.id, a.name, COALESCE(a.sort_name, '')
		FROM series s
		JOIN libraries l ON l.id = s.library_id AND l.kind = 'book'
		JOIN books b ON b.series_id = s.id
		JOIN book_authors ba ON ba.book_id = b.id
		JOIN authors a ON a.id = ba.author_id
		WHERE s.library_id = ?
		ORDER BY s.id, b.id`, libID)
	if err != nil {
		return 0, 0, err
	}
	type cand struct {
		title   string
		matched map[int64]bool
	}
	cands := map[int64]*cand{}
	var order []int64
	for rows.Next() {
		var sid, bid int64
		var title, name, sortName string
		if err := rows.Scan(&sid, &title, &bid, &name, &sortName); err != nil {
			rows.Close()
			return 0, 0, err
		}
		c := cands[sid]
		if c == nil {
			c = &cand{title: title, matched: map[int64]bool{}}
			cands[sid] = c
			order = append(order, sid)
		}
		if !c.matched[bid] && IsAnyAuthorName(title, []string{name, sortName}) {
			c.matched[bid] = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, err
	}
	rows.Close()

	for _, sid := range order {
		c := cands[sid]
		if len(c.matched) == 0 {
			continue
		}
		var total int
		rows, err := db.QueryContext(ctx, `SELECT COUNT(*) FROM books WHERE series_id = ?`, sid)
		if err != nil {
			return books, removed, err
		}
		if rows.Next() {
			_ = rows.Scan(&total)
		}
		rows.Close()
		if total != len(c.matched) {
			continue // some book has other authors only: a real series that happens to match
		}
		var wanted int
		wr, err := db.QueryContext(ctx, `SELECT (SELECT COUNT(*) FROM series_watch WHERE series_id = ?) + (SELECT COUNT(*) FROM collection_series WHERE series_id = ?)`, sid, sid)
		if err != nil {
			return books, removed, err
		}
		// Not knowing is not "not wanted": the series would go, and a watch or collection entry with it.
		if wr.Next() {
			err = wr.Scan(&wanted)
		}
		wr.Close()
		if err == nil {
			err = wr.Err()
		}
		if err != nil {
			return books, removed, err
		}
		if wanted > 0 {
			continue
		}
		res, err := db.ExecContext(ctx, `UPDATE books SET series_id = NULL, number = NULL, updated_at = datetime('now') WHERE series_id = ?`, sid)
		if err != nil {
			return books, removed, err
		}
		n, _ := res.RowsAffected()
		books += int(n)
		ok, err := removeSeriesIfUnused(ctx, db, dataDir, sid)
		if err != nil {
			return books, removed, err
		}
		if ok {
			removed++
		}
	}
	return books, removed, nil
}

// RemoveEmptySeries removes the series of a library that have no books, except those a user cares
// about: a watched series or one in a collection. It returns how many were removed.
func RemoveEmptySeries(ctx context.Context, db execer, dataDir string, libID int64) (int, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id FROM series WHERE library_id = ? AND NOT EXISTS (SELECT 1 FROM books b WHERE b.series_id = series.id)`, libID)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		ok, err := removeSeriesIfUnused(ctx, db, dataDir, id)
		if err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	return n, nil
}

// removeSeriesIfUnused deletes a series that has no books, no watch or collection entry and is not wanted.
func removeSeriesIfUnused(ctx context.Context, db execer, dataDir string, id int64) (bool, error) {
	res, err := db.ExecContext(ctx, `
		DELETE FROM series WHERE id = ?
		  AND NOT EXISTS (SELECT 1 FROM books b WHERE b.series_id = series.id)
		  AND NOT EXISTS (SELECT 1 FROM series_watch w WHERE w.series_id = series.id)
		  AND NOT EXISTS (SELECT 1 FROM collection_series c WHERE c.series_id = series.id)
		  AND NOT `+keptWanted, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 && dataDir != "" {
		os.Remove(SeriesCoverPath(dataDir, id))
		os.Remove(SeriesBannerPath(dataDir, id))
	}
	return n > 0, nil
}
