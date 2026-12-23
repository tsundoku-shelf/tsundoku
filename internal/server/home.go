package server

import (
	"cmp"
	"database/sql"
	"net/http"
	"slices"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// Sections of the home page.

// booksByIDs loads books in the order of ids. The caller has checked that the user may see them.
func (a *libraryAPI) booksByIDs(r *http.Request, ids []int64) ([]bookJSON, error) {
	if len(ids) == 0 {
		return []bookJSON{}, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	books, err := a.queryBooks(r, ` WHERE b.id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`)`, args)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(books, func(x, y bookJSON) int { return cmp.Compare(slices.Index(ids, x.ID), slices.Index(ids, y.ID)) })
	return books, nil
}

// nextBooks lists "up next": for every series in which the user has completed a volume and has none
// in progress, the first unread volume after the last one read. Most recently read series come first.
func (a *libraryAPI) nextBooks(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	bv, bargs := bookVisible(u)
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT b.series_id, b.id, b.number, COALESCE(rp.percent, 0), COALESCE(rp.completed, 0), COALESCE(rp.updated_at, '')
		FROM books b LEFT JOIN read_progress rp ON rp.book_id = b.id AND rp.user_id = ?
		WHERE b.series_id IN (SELECT pb.series_id FROM read_progress p JOIN books pb ON pb.id = p.book_id
			WHERE p.user_id = ? AND p.completed = 1) AND `+bv+`
		ORDER BY b.series_id, b.number, b.title COLLATE NOCASE, b.id`,
		append([]any{u.ID, u.ID}, bargs...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	type volume struct {
		id     int64
		number float64
	}
	type state struct {
		series  int64
		reading bool     // a volume is in progress
		readAt  string   // when the last volume was completed
		read    float64  // the highest number completed at that time
		unread  []volume // by number
	}
	var series []*state
	for rows.Next() {
		var sid, id int64
		var number sql.NullFloat64
		var percent float64
		var completed bool
		var at string
		if err := rows.Scan(&sid, &id, &number, &percent, &completed, &at); err != nil {
			serverError(w, err)
			return
		}
		if len(series) == 0 || series[len(series)-1].series != sid {
			series = append(series, &state{series: sid})
		}
		s := series[len(series)-1]
		switch {
		case !completed && percent > 0:
			s.reading = true
		case !number.Valid:
		case !completed:
			s.unread = append(s.unread, volume{id, number.Float64})
		case at > s.readAt || at == s.readAt && number.Float64 > s.read:
			s.readAt, s.read = at, number.Float64
		}
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	rows.Close()
	slices.SortStableFunc(series, func(x, y *state) int { return strings.Compare(y.readAt, x.readAt) })
	limit := limitParam(r, 6)
	ids := []int64{}
	for _, s := range series {
		if len(ids) == limit {
			break
		}
		if s.reading || s.readAt == "" {
			continue
		}
		if i := slices.IndexFunc(s.unread, func(v volume) bool { return v.number > s.read }); i >= 0 {
			ids = append(ids, s.unread[i].id)
		}
	}
	books, err := a.booksByIDs(r, ids)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, books)
}

// writerRoles are the credits that make a work "by" an author.
const writerRoles = `('author', 'writer')`

// maxAuthorsTried bounds how far back booksByAuthor looks for an author with something left to read.
const maxAuthorsTried = 10

// booksByAuthor suggests unread works of the author of the most recently read books: standalone books
// and the first volume of series the user has not started. It answers 204 if no recent author has any.
func (a *libraryAPI) booksByAuthor(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	bv, bargs := bookVisible(u)
	rows, err := a.db.QueryContext(r.Context(), `
		WITH seen AS (
			SELECT b.id, b.series_id, rp.updated_at AS at FROM read_progress rp JOIN books b ON b.id = rp.book_id
			WHERE rp.user_id = ? AND (rp.percent > 0 OR rp.completed = 1) AND `+bv+`)
		SELECT author_id FROM (
			SELECT ba.author_id, seen.at, seen.id FROM seen JOIN book_authors ba ON ba.book_id = seen.id AND ba.role IN `+writerRoles+`
			UNION ALL SELECT sa.author_id, seen.at, seen.id FROM seen JOIN series_authors sa ON sa.series_id = seen.series_id AND sa.role IN `+writerRoles+`
			UNION ALL SELECT s.author_id, seen.at, seen.id FROM seen JOIN series s ON s.id = seen.series_id WHERE s.author_id IS NOT NULL
		) GROUP BY author_id ORDER BY MAX(at) DESC, MAX(id) DESC, author_id LIMIT ?`,
		append(append([]any{u.ID}, bargs...), maxAuthorsTried)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	var authors []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			serverError(w, err)
			return
		}
		authors = append(authors, id)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	rows.Close()
	for _, author := range authors {
		ids, err := a.unreadWorks(r, author)
		if err != nil {
			serverError(w, err)
			return
		}
		if len(ids) == 0 {
			continue
		}
		books, err := a.booksByIDs(r, ids[:min(len(ids), limitParam(r, 12))])
		if err != nil {
			serverError(w, err)
			return
		}
		name, err := a.authorNameFor(r, author, books)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"author": map[string]any{"id": author, "name": name}, "items": books})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// unreadWorks are the books booksByAuthor offers for an author, sorted like a shelf.
func (a *libraryAPI) unreadWorks(r *http.Request, author int64) ([]int64, error) {
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	credited := `EXISTS (SELECT 1 FROM book_authors ba WHERE ba.book_id = b.id AND ba.author_id = ? AND ba.role IN ` + writerRoles + `)`
	args := slices.Concat(
		bargs, sargs, []any{author, author, author}, bargs, []any{u.ID},
		[]any{author}, bargs, []any{u.ID})
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT fv, title, sort_title FROM (
			SELECT (SELECT b.id FROM books b WHERE b.series_id = s.id AND `+bv+`
			        ORDER BY b.number IS NULL, b.number, b.title COLLATE NOCASE, b.id LIMIT 1) AS fv, s.title, s.sort_title
			FROM series s
			WHERE `+sv+` AND (s.author_id = ?
				OR EXISTS (SELECT 1 FROM series_authors sa WHERE sa.series_id = s.id AND sa.author_id = ? AND sa.role IN `+writerRoles+`)
				OR EXISTS (SELECT 1 FROM books b WHERE b.series_id = s.id AND `+credited+` AND `+bv+`))
			AND NOT EXISTS (
				SELECT 1 FROM read_progress rp JOIN books pb ON pb.id = rp.book_id
				WHERE rp.user_id = ? AND pb.series_id = s.id AND (rp.percent > 0 OR rp.completed = 1))
		) WHERE fv IS NOT NULL
		UNION ALL
		SELECT b.id, b.title, NULL FROM books b
		WHERE b.series_id IS NULL AND `+credited+` AND `+bv+` AND NOT EXISTS (
			SELECT 1 FROM read_progress rp WHERE rp.user_id = ? AND rp.book_id = b.id
				AND (rp.percent > 0 OR rp.completed = 1))`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type work struct {
		id  int64
		key string
	}
	var works []work
	for rows.Next() {
		var id int64
		var title string
		var sortTitle *string
		if err := rows.Scan(&id, &title, &sortTitle); err != nil {
			return nil, err
		}
		works = append(works, work{id, itemKey(title, sortTitle)})
	}
	slices.SortFunc(works, func(x, y work) int { return cmp.Or(strings.Compare(x.key, y.key), cmp.Compare(x.id, y.id)) })
	ids := make([]int64, len(works))
	for i, w := range works {
		ids[i] = w.id
	}
	return ids, rows.Err()
}

// authorNameFor writes an author's name the way the libraries of the books do; "Last, First" only if
// all of them say so (as on the author page).
func (a *libraryAPI) authorNameFor(r *http.Request, author int64, books []bookJSON) (string, error) {
	var name string
	var sortName sql.NullString
	if err := a.db.QueryRowContext(r.Context(), `SELECT name, sort_name FROM authors WHERE id = ?`, author).Scan(&name, &sortName); err != nil {
		return "", err
	}
	natural := false
	for _, b := range books {
		var order string
		if err := a.db.QueryRowContext(r.Context(), `SELECT naming_author FROM libraries WHERE id = ?`, b.LibraryID).Scan(&order); err != nil {
			return "", err
		}
		natural = natural || order != library.AuthorSorted
	}
	return library.AuthorName(name, sortName.String, orderOf(natural)), nil
}
