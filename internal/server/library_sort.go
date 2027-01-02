package server

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Shelf sorting: the order of GET /libraries/{id}/items and GET /boards/{id}/items, and the per-user saved
// choice (library_sort).

const (
	sortTitle  = "title"
	sortAuthor = "author"
	sortAdded  = "added"
	sortRead   = "read"
	sortYear   = "year"
	orderAsc   = "asc"
	orderDesc  = "desc"
	scopeAll   = "all"
	// sortOwn is the order the user gave a board; only boards know it.
	sortOwn     = "own"
	scopeBoards = "boards"
)

// defaultOrder is the direction a sort field starts with; "" for an unknown field.
func defaultOrder(sortBy string) string {
	switch sortBy {
	case sortTitle, sortAuthor:
		return orderAsc
	case sortAdded, sortRead, sortYear:
		return orderDesc
	}
	return ""
}

// parseSort returns the effective sort field and direction: an unknown field means title, an unknown or missing
// direction the field's default.
func parseSort(sortBy, order string) (string, string) {
	if defaultOrder(sortBy) == "" {
		sortBy = sortTitle
	}
	if order != orderAsc && order != orderDesc {
		order = defaultOrder(sortBy)
	}
	return sortBy, order
}

// sortValue is what a shelf entry is ordered by besides its title; has is false when the entry has no value.
type sortValue struct {
	has bool
	str string
	num int64
}

// sortItemsBy orders shelf entries by the given field. Entries without a value come last in both directions; ties
// go to the title, then series before volume, then id.
func sortItemsBy(items []itemJSON, sortBy, order string) {
	desc := order == orderDesc
	slices.SortStableFunc(items, func(a, b itemJSON) int {
		var c int
		switch sortBy {
		case sortTitle:
			c = compareTitle(a, b)
			if desc {
				c = -c
			}
		default:
			if a.val.has != b.val.has {
				if a.val.has {
					return -1
				}
				return 1
			}
			if a.val.has {
				if sortBy == sortYear || sortBy == sortOwn {
					c = cmpInt(a.val.num, b.val.num)
				} else {
					c = strings.Compare(a.val.str, b.val.str)
				}
				if desc {
					c = -c
				}
			}
		}
		if c != 0 {
			return c
		}
		if c = compareTitle(a, b); c != 0 {
			return c
		}
		if a.Type != b.Type {
			if a.Type == "series" {
				return -1
			}
			return 1
		}
		return cmpInt(a.id, b.id)
	})
}

// compareTitle orders by title key; entries with the same key that are volumes of a series go by number,
// after those without one.
func compareTitle(a, b itemJSON) int {
	if c := strings.Compare(a.key, b.key); c != 0 {
		return c
	}
	if a.numbered != b.numbered {
		if a.numbered {
			return 1
		}
		return -1
	}
	return cmp.Compare(a.number, b.number)
}

func cmpInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// ---- saved preference ----

type sortPref struct {
	Sort     string `json:"sort"`
	Order    string `json:"order"`
	HideRead bool   `json:"hide_read"`
}

// sortInput is the body of a PUT. Without hide_read the saved value is kept, so that a cached older web app
// does not switch the filter off when it changes the order.
type sortInput struct {
	Sort     string `json:"sort"`
	Order    string `json:"order"`
	HideRead *bool  `json:"hide_read"`
}

func (a *libraryAPI) getLibrarySort(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT scope, sort, sort_order, hide_read FROM library_sort WHERE user_id = ?`,
		currentUser(r).ID)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := map[string]sortPref{}
	for rows.Next() {
		var scope string
		var p sortPref
		if err := rows.Scan(&scope, &p.Sort, &p.Order, &p.HideRead); err != nil {
			serverError(w, err)
			return
		}
		out[scope] = p
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// validScope reports whether scope is "all", "boards" or the text of a library id.
func validScope(scope string) bool {
	if scope == scopeAll || scope == scopeBoards {
		return true
	}
	id, err := strconv.ParseInt(scope, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == scope
}

func (a *libraryAPI) putLibrarySort(w http.ResponseWriter, r *http.Request) {
	scope := chi.URLParam(r, "scope")
	if !validScope(scope) {
		writeError(w, http.StatusBadRequest, "invalid scope")
		return
	}
	if scope != scopeAll && scope != scopeBoards {
		id, _ := strconv.ParseInt(scope, 10, 64)
		if !a.canSeeLibrary(w, r, id) {
			return
		}
	}
	var in sortInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	fallback := defaultOrder(in.Sort)
	if scope == scopeBoards && in.Sort == sortOwn {
		fallback = orderAsc
	}
	if fallback == "" {
		msg := "sort must be title, author, added, read or year"
		if scope == scopeBoards {
			msg = "sort must be own, title, author, added, read or year"
		}
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if in.Order == "" {
		in.Order = fallback
	}
	if in.Order != orderAsc && in.Order != orderDesc {
		writeError(w, http.StatusBadRequest, "order must be asc or desc")
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `INSERT INTO library_sort (user_id, scope, sort, sort_order, hide_read) VALUES (?, ?, ?, ?, COALESCE(?, 0))
		ON CONFLICT (user_id, scope) DO UPDATE SET sort = excluded.sort, sort_order = excluded.sort_order, hide_read = COALESCE(?, hide_read)`,
		currentUser(r).ID, scope, in.Sort, in.Order, in.HideRead, in.HideRead); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *libraryAPI) deleteLibrarySort(w http.ResponseWriter, r *http.Request) {
	scope := chi.URLParam(r, "scope")
	if !validScope(scope) {
		writeError(w, http.StatusBadRequest, "invalid scope")
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `DELETE FROM library_sort WHERE user_id = ? AND scope = ?`,
		currentUser(r).ID, scope); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- sort values ----

// seriesSortAuthor is the author a series aliased "s" is sorted by: the series author, else its first entry in
// series_authors ("author" role preferred, then the lowest author id).
const seriesSortAuthor = `COALESCE(s.author_id, (
	SELECT sa.author_id FROM series_authors sa WHERE sa.series_id = s.id ORDER BY (sa.role = 'author') DESC, sa.author_id LIMIT 1))`

// sortValues loads the value each series (by id) and book entry (by id) of a library or board is sorted by, with one
// or two queries per field. Entries missing from the maps have no value.
func (a *libraryAPI) sortValues(r *http.Request, sc itemScope, sortBy string) (series, books map[int64]sortValue, err error) {
	series, books = map[int64]sortValue{}, map[int64]sortValue{}
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	ctx := r.Context()
	scond, scargs := sc.seriesCond()
	bcond, bcargs := sc.bookCond()

	switch sortBy {
	case sortAuthor:
		// Series: see seriesSortAuthor. Volume: its first author, "author" role preferred, then the lowest author id.
		rows, err := a.db.QueryContext(ctx, `
			SELECT s.id, COALESCE(NULLIF(a.sort_name, ''), a.name) FROM series s
			JOIN authors a ON a.id = `+seriesSortAuthor+`
			WHERE `+scond+` AND `+sv, concatArgs(scargs, sargs)...)
		if err != nil {
			return nil, nil, err
		}
		if err := scanSortStrings(rows, series); err != nil {
			return nil, nil, err
		}
		rows, err = a.db.QueryContext(ctx, `
			SELECT ba.book_id, COALESCE(NULLIF(a.sort_name, ''), a.name)
			FROM book_authors ba JOIN authors a ON a.id = ba.author_id JOIN books b ON b.id = ba.book_id
			WHERE `+bcond+` AND `+bv+`
			ORDER BY ba.book_id, (ba.role = 'author') DESC, a.id`, concatArgs(bcargs, bargs)...)
		if err != nil {
			return nil, nil, err
		}
		if err := scanSortStrings(rows, books); err != nil { // the first row of a book wins
			return nil, nil, err
		}
		if sc.boardID != 0 {
			// A volume of a series without an author of its own goes by the author of the series.
			rows, err = a.db.QueryContext(ctx, `
				SELECT b.id, COALESCE(NULLIF(a.sort_name, ''), a.name) FROM books b
				JOIN series s ON s.id = b.series_id JOIN authors a ON a.id = `+seriesSortAuthor+`
				WHERE `+bcond+` AND `+bv, concatArgs(bcargs, bargs)...)
			if err != nil {
				return nil, nil, err
			}
			if err := scanSortStrings(rows, books); err != nil { // the volume's own author wins
				return nil, nil, err
			}
		}
	case sortAdded:
		// Series: its newest visible volume. Volume: when it was added.
		rows, err := a.db.QueryContext(ctx, `
			SELECT b.series_id, MAX(b.created_at) FROM books b JOIN series s ON s.id = b.series_id
			WHERE `+scond+` AND `+sv+` AND `+bv+` GROUP BY b.series_id`,
			concatArgs(scargs, sargs, bargs)...)
		if err != nil {
			return nil, nil, err
		}
		if err := scanSortStrings(rows, series); err != nil {
			return nil, nil, err
		}
		rows, err = a.db.QueryContext(ctx, `SELECT b.id, b.created_at FROM books b
			WHERE `+bcond+` AND `+bv, concatArgs(bcargs, bargs)...)
		if err != nil {
			return nil, nil, err
		}
		if err := scanSortStrings(rows, books); err != nil {
			return nil, nil, err
		}
	case sortRead:
		// The reader's last progress; a series counts its most recently read volume.
		if sc.boardID != 0 {
			// Two queries: a board may hold a series and one of its volumes.
			rows, err := a.db.QueryContext(ctx, `
				SELECT b.series_id, MAX(rp.updated_at) FROM read_progress rp JOIN books b ON b.id = rp.book_id
				WHERE rp.user_id = ? AND b.series_id IN (`+boardSeriesIDs+`) AND `+bv+` GROUP BY b.series_id`,
				concatArgs([]any{u.ID, sc.boardID}, bargs)...)
			if err != nil {
				return nil, nil, err
			}
			if err := scanSortStrings(rows, series); err != nil {
				return nil, nil, err
			}
			rows, err = a.db.QueryContext(ctx, `
				SELECT b.id, rp.updated_at FROM read_progress rp JOIN books b ON b.id = rp.book_id
				WHERE rp.user_id = ? AND `+bcond+` AND `+bv, concatArgs([]any{u.ID}, bcargs, bargs)...)
			if err != nil {
				return nil, nil, err
			}
			if err := scanSortStrings(rows, books); err != nil {
				return nil, nil, err
			}
			break
		}
		// One row per series or volume.
		rows, err := a.db.QueryContext(ctx, `
			SELECT b.series_id, CASE WHEN b.series_id IS NULL THEN b.id END, MAX(rp.updated_at)
			FROM read_progress rp JOIN books b ON b.id = rp.book_id
			WHERE rp.user_id = ? AND b.library_id = ? AND `+bv+`
			GROUP BY b.series_id, CASE WHEN b.series_id IS NULL THEN b.id END`,
			concatArgs([]any{u.ID, sc.libraryID}, bargs)...)
		if err != nil {
			return nil, nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var sid, bid *int64
			var at *string
			if err := rows.Scan(&sid, &bid, &at); err != nil {
				return nil, nil, err
			}
			if at == nil {
				continue
			}
			if sid != nil {
				series[*sid] = sortValue{has: true, str: *at}
			} else if bid != nil {
				books[*bid] = sortValue{has: true, str: *at}
			}
		}
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
	case sortYear:
		// Series: its own year, else its earliest volume. Volume: its year, else the year of its release date.
		const bookYear = `COALESCE(NULLIF(b.year, 0), NULLIF(CAST(substr(b.release_date, 1, 4) AS INTEGER), 0))`
		rows, err := a.db.QueryContext(ctx, `
			SELECT s.id, COALESCE(NULLIF(s.year, 0), (SELECT MIN(`+bookYear+`) FROM books b WHERE b.series_id = s.id AND `+bv+`))
			FROM series s WHERE `+scond+` AND `+sv,
			concatArgs(bargs, scargs, sargs)...)
		if err != nil {
			return nil, nil, err
		}
		if err := scanSortInts(rows, series); err != nil {
			return nil, nil, err
		}
		rows, err = a.db.QueryContext(ctx, `SELECT b.id, `+bookYear+` FROM books b
			WHERE `+bcond+` AND `+bv, concatArgs(bcargs, bargs)...)
		if err != nil {
			return nil, nil, err
		}
		if err := scanSortInts(rows, books); err != nil {
			return nil, nil, err
		}
	}
	return series, books, nil
}

func concatArgs(parts ...[]any) []any {
	var out []any
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// scanSortStrings reads (id, text) rows into m (lowercase; the first row of an id wins) and closes rows.
func scanSortStrings(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close() error
}, m map[int64]sortValue) error {
	defer rows.Close()
	for rows.Next() {
		var id int64
		var v *string
		if err := rows.Scan(&id, &v); err != nil {
			return err
		}
		if _, dup := m[id]; dup || v == nil || strings.TrimSpace(*v) == "" {
			continue
		}
		m[id] = sortValue{has: true, str: strings.ToLower(strings.TrimSpace(*v))}
	}
	return rows.Err()
}

// scanSortInts reads (id, number) rows into m and closes rows; NULL means no value.
func scanSortInts(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close() error
}, m map[int64]sortValue) error {
	defer rows.Close()
	for rows.Next() {
		var id int64
		var v *int64
		if err := rows.Scan(&id, &v); err != nil {
			return err
		}
		if v != nil && *v > 0 {
			m[id] = sortValue{has: true, num: *v}
		}
	}
	return rows.Err()
}
