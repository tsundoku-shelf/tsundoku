package server

import (
	"context"
	"database/sql"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
)

// SQL conditions for what a user may see. Admins see everything. Everyone else sees only the
// libraries assigned to them, and with an age limit only content rated at or below it; content
// without a rating counts as unsuitable unless the user's allow_unrated is set.

// libraryVisible returns a condition on a library id column, e.g. "l.id".
func libraryVisible(u *auth.User, col string) (string, []any) {
	if u.IsAdmin() {
		return "1", nil
	}
	return col + " IN (SELECT library_id FROM user_libraries WHERE user_id = ?)", []any{u.ID}
}

func ageVisible(u *auth.User, ageExpr string) (string, []any) {
	if u.IsAdmin() || u.MaxAgeRating == nil {
		return "1", nil
	}
	if u.AllowUnrated {
		return "COALESCE(" + ageExpr + ", 0) <= ?", []any{*u.MaxAgeRating}
	}
	return ageExpr + " <= ?", []any{*u.MaxAgeRating} // NULL <= n is not true, so unrated is hidden
}

// A series is rated by series.nfo, else by its highest-rated volume.
const seriesAge = `COALESCE(s.age_min, (SELECT MAX(ab.age_min) FROM books ab WHERE ab.series_id = s.id))`

// A volume is rated by its own metadata, else by its series.
const bookAge = `COALESCE(b.age_min, (SELECT asr.age_min FROM series asr WHERE asr.id = b.series_id))`

// seriesVisible returns a condition on a series aliased "s".
func seriesVisible(u *auth.User) (string, []any) {
	cond, args := and(libraryVisible(u, "s.library_id"))(ageVisible(u, seriesAge))
	if u.Role.AtLeast(auth.RoleLibrarian) {
		return cond, args
	}
	return and(cond, args)(wantedVisible, []any{u.ID})
}

// wantedVisible hides a series a reader wished for (wanted = 2) from other readers while it has no books
// and nobody has approved any of it.
const wantedVisible = `s.wanted <> 2 OR EXISTS (SELECT 1 FROM books wb WHERE wb.series_id = s.id)
	OR EXISTS (SELECT 1 FROM requests wr WHERE wr.series_id = s.id
		AND (wr.user_id = ? OR wr.status NOT IN ('pending', 'denied', 'cancelled')))`

// bookVisible returns a condition on a book aliased "b".
func bookVisible(u *auth.User) (string, []any) {
	return and(libraryVisible(u, "b.library_id"))(ageVisible(u, bookAge))
}

// canSeeLibrary reports whether the library exists and u may see it.
func canSeeLibrary(ctx context.Context, db *sql.DB, u *auth.User, id int64) (bool, error) {
	cond, args := libraryVisible(u, "id")
	return rowExists(ctx, db, `SELECT 1 FROM libraries WHERE id = ? AND `+cond, id, args)
}

// canSeeSeries reports whether the series exists and u may see it.
func canSeeSeries(ctx context.Context, db *sql.DB, u *auth.User, id int64) (bool, error) {
	cond, args := seriesVisible(u)
	return rowExists(ctx, db, `SELECT 1 FROM series s WHERE s.id = ? AND (`+cond+`)`, id, args)
}

// canSeeBook reports whether the book exists and u may see it.
func canSeeBook(ctx context.Context, db *sql.DB, u *auth.User, id int64) (bool, error) {
	cond, args := bookVisible(u)
	return rowExists(ctx, db, `SELECT 1 FROM books b WHERE b.id = ? AND (`+cond+`)`, id, args)
}

// rowExists reports whether query, which takes id and then args, returns a row.
func rowExists(ctx context.Context, db *sql.DB, query string, id int64, args []any) (bool, error) {
	var found bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (`+query+`)`, append([]any{id}, args...)...).Scan(&found)
	return found, err
}

func and(c1 string, a1 []any) func(string, []any) (string, []any) {
	return func(c2 string, a2 []any) (string, []any) {
		return "(" + c1 + ") AND (" + c2 + ")", append(append([]any{}, a1...), a2...)
	}
}
