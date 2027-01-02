package server

import (
	"database/sql"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// itemJSON is an entry of a library shelf: a series bundle or a standalone volume.
type itemJSON struct {
	Type   string      `json:"type"` // "series" or "book"
	Series *seriesJSON `json:"series,omitempty"`
	Book   *bookJSON   `json:"book,omitempty"`
	key    string
	id     int64
	val    sortValue // what a sort other than title orders by
	// A volume of a series on a board sorts by the series title (key) and then by its number.
	numbered bool
	number   float64
}

// itemKey is what the shelf sorts by: the sort title (leading articles moved to the end) without case.
func itemKey(title string, sortTitle *string) string {
	if sortTitle != nil && strings.TrimSpace(*sortTitle) != "" {
		return strings.ToLower(strings.TrimSpace(*sortTitle))
	}
	return strings.ToLower(strings.TrimSpace(library.SortTitle(title)))
}

// itemScope says which entries shelfItems builds: all of one library (libraryID), every work of one author across
// the libraries the user may see (authorID), or what is on a board (boardID). Exactly one is set.
type itemScope struct{ libraryID, authorID, boardID int64 }

const (
	boardSeriesIDs = `SELECT series_id FROM board_items WHERE board_id = ? AND series_id IS NOT NULL`
	boardBookIDs   = `SELECT book_id FROM board_items WHERE board_id = ? AND book_id IS NOT NULL`
)

// seriesCond returns the condition on a series aliased "s" for the scope.
func (sc itemScope) seriesCond() (string, []any) {
	switch {
	case sc.authorID != 0:
		return `s.id IN (` + authorSeriesIDs + `)`, []any{sc.authorID, sc.authorID, sc.authorID}
	case sc.boardID != 0:
		return `s.id IN (` + boardSeriesIDs + `)`, []any{sc.boardID}
	}
	return `s.library_id = ?`, []any{sc.libraryID}
}

// bookCond returns the condition on a book aliased "b" for the entries of the scope that are books. Only a
// board lists volumes of series this way.
func (sc itemScope) bookCond() (string, []any) {
	switch {
	case sc.authorID != 0:
		return `b.id IN (` + authorStandaloneIDs + `)`, []any{sc.authorID}
	case sc.boardID != 0:
		return `b.id IN (` + boardBookIDs + `)`, []any{sc.boardID}
	}
	return `b.library_id = ? AND b.series_id IS NULL`, []any{sc.libraryID}
}

// authorSeriesIDs selects the series an author is attached to: filed under them, credited on the series, or
// containing a volume they are credited on. It takes the author id three times.
const authorSeriesIDs = `
	SELECT id FROM series WHERE author_id = ?
	UNION SELECT series_id FROM series_authors WHERE author_id = ?
	UNION SELECT b2.series_id FROM book_authors ba2 JOIN books b2 ON b2.id = ba2.book_id WHERE ba2.author_id = ? AND b2.series_id IS NOT NULL`

// authorStandaloneIDs selects the standalone volumes an author is credited on. It takes the author id once.
const authorStandaloneIDs = `
	SELECT ba3.book_id FROM book_authors ba3 JOIN books b3 ON b3.id = ba3.book_id WHERE ba3.author_id = ? AND b3.series_id IS NULL`

// shelfItems builds the shelf entries of a scope: series (with the covers and colours of their first volumes and the
// picture version) and standalone volumes (with the reader's progress), mixed and sorted like a shelf. Only what the
// user may see; the caller checks access to the library itself.
func (a *libraryAPI) shelfItems(r *http.Request, sc itemScope) ([]itemJSON, error) {
	ctx := r.Context()
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	cond, cargs := sc.seriesCond()
	rows, err := a.db.QueryContext(ctx, seriesSelect+` WHERE `+cond+` AND `+sv, append(cargs, sargs...)...)
	if err != nil {
		return nil, err
	}
	items := []itemJSON{}
	for rows.Next() {
		s, err := scanSeries(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		s.Summary = nil
		items = append(items, itemJSON{Type: "series", Series: &s, key: itemKey(s.Title, s.SortTitle), id: s.ID})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var covers map[int64][]volumeCover
	switch {
	case sc.libraryID != 0:
		covers, err = a.libraryVolumeCovers(r, sc.libraryID)
	case sc.boardID != 0:
		covers, err = a.volumeCoversWhere(r, `b.series_id IN (`+boardSeriesIDs+`)`, []any{sc.boardID})
	default:
		ids := make([]int64, len(items))
		for i, it := range items {
			ids[i] = it.id
		}
		covers, err = a.volumeCovers(r, ids)
	}
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].Series.setVolumeCovers(covers[items[i].id])
	}

	if err := a.attachOneShots(r, items); err != nil {
		return nil, err
	}

	bv, bargs := bookVisible(u)
	bcond, bcargs := sc.bookCond()
	books, err := a.queryBooks(r, ` WHERE `+bcond+` AND `+bv, append(bcargs, bargs...))
	if err != nil {
		return nil, err
	}
	prog, err := a.standaloneProgress(r, u.ID, sc, books)
	if err != nil {
		return nil, err
	}
	for i := range books {
		b := &books[i]
		if p, ok := prog[b.ID]; ok {
			b.Progress = &p
		}
		items = append(items, itemJSON{Type: "book", Book: b, key: itemKey(b.Title, nil), id: b.ID})
	}
	if sc.boardID != 0 {
		if err := a.keyBoardVolumes(r, sc.boardID, items); err != nil {
			return nil, err
		}
	}
	sortItemsBy(items, sortTitle, orderAsc)
	return items, nil
}

// isOneShotFile is library.IsOneShot for a book given by its path.
func isOneShotFile(books int, status string, total int, path, series string) bool {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return library.IsOneShot(books, status, total, stem, series)
}

// attachOneShots sets the volume of every series that is a one-shot (see library.IsOneShot), with the reader's
// progress, so the shelf can show it like a standalone volume. The file name is looked up for all candidates in
// chunks, to stay below SQLite's variable limit.
func (a *libraryAPI) attachOneShots(r *http.Request, items []itemJSON) error {
	var cand []int // indexes of series with a single book
	for i, it := range items {
		if it.Type == "series" && it.Series.BookCount == 1 {
			cand = append(cand, i)
		}
	}
	if len(cand) == 0 {
		return nil
	}
	u := currentUser(r)
	const chunk = 500
	oneShotOf := map[int64]int{} // book id -> item index
	for start := 0; start < len(cand); start += chunk {
		part := cand[start:min(start+chunk, len(cand))]
		args := make([]any, len(part))
		bySeries := map[int64]int{}
		for k, i := range part {
			args[k] = items[i].id
			bySeries[items[i].id] = i
		}
		rows, err := a.db.QueryContext(r.Context(), `SELECT id, series_id, path FROM books WHERE series_id IN (`+
			strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+`)`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var bid, sid int64
			var path string
			if err := rows.Scan(&bid, &sid, &path); err != nil {
				rows.Close()
				return err
			}
			i, ok := bySeries[sid]
			if !ok {
				continue
			}
			s := items[i].Series
			total := 0
			if s.TotalVolumes != nil {
				total = *s.TotalVolumes
			}
			if isOneShotFile(s.BookCount, derefString(s.Status), total, path, s.Title) {
				oneShotOf[bid] = i
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if len(oneShotOf) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(oneShotOf))
	for bid := range oneShotOf {
		ids = append(ids, bid)
	}
	for start := 0; start < len(ids); start += chunk {
		part := ids[start:min(start+chunk, len(ids))]
		args := make([]any, len(part))
		for k, id := range part {
			args[k] = id
		}
		bv, bargs := bookVisible(u)
		books, err := a.queryBooks(r, ` WHERE b.id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+`) AND `+bv,
			append(args, bargs...))
		if err != nil {
			return err
		}
		// An author scope makes standaloneProgress look the given books up by id, which is what is wanted here.
		prog, err := a.standaloneProgress(r, u.ID, itemScope{authorID: 1}, books)
		if err != nil {
			return err
		}
		for k := range books {
			b := &books[k]
			if p, ok := prog[b.ID]; ok {
				b.Progress = &p
			}
			items[oneShotOf[b.ID]].Series.OneShot = b
		}
	}
	return nil
}

// standaloneProgress returns the user's progress in the books a scope lists as entries, by book id.
func (a *libraryAPI) standaloneProgress(r *http.Request, userID int64, sc itemScope, books []bookJSON) (map[int64]progressJSON, error) {
	prog := map[int64]progressJSON{}
	collect := func(rows *sql.Rows, err error) error {
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var bid int64
			var p progressJSON
			if err := rows.Scan(&bid, &p.Percent, &p.UpdatedAt); err != nil {
				return err
			}
			prog[bid] = p
		}
		return rows.Err()
	}
	if sc.libraryID != 0 {
		err := collect(a.db.QueryContext(r.Context(), `
			SELECT rp.book_id, rp.percent, rp.updated_at FROM read_progress rp JOIN books b ON b.id = rp.book_id
			WHERE rp.user_id = ? AND b.library_id = ? AND b.series_id IS NULL`, userID, sc.libraryID))
		return prog, err
	}
	// The books of an author or a board are few; in chunks all the same, to stay below SQLite's variable limit.
	const chunk = 500
	for start := 0; start < len(books); start += chunk {
		part := books[start:min(start+chunk, len(books))]
		args := []any{userID}
		for _, b := range part {
			args = append(args, b.ID)
		}
		err := collect(a.db.QueryContext(r.Context(), `
			SELECT book_id, percent, updated_at FROM read_progress
			WHERE user_id = ? AND book_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+`)`, args...))
		if err != nil {
			return nil, err
		}
	}
	return prog, nil
}

// listItems returns everything a library shows on its shelves in one list: series (with the covers and colours of
// their first volumes and the picture version) and standalone volumes (with the reader's progress), mixed and sorted
// by title or by the requested ?sort= and ?order= (see parseSort). It replaces two requests and a merge in the browser.
func (a *libraryAPI) listItems(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	sortBy, order := parseSort(r.URL.Query().Get("sort"), r.URL.Query().Get("order"))
	items, err := a.shelfItems(r, itemScope{libraryID: id})
	if err != nil {
		serverError(w, err)
		return
	}
	if sortBy != sortTitle {
		if err := a.setSortValues(r, itemScope{libraryID: id}, sortBy, items); err != nil {
			serverError(w, err)
			return
		}
	}
	sortItemsBy(items, sortBy, order)
	writeJSON(w, http.StatusOK, map[string]any{"total": len(items), "sort": sortBy, "order": order, "items": items})
}

// setSortValues fills in what the entries of a library or board are ordered by (see sortValues).
func (a *libraryAPI) setSortValues(r *http.Request, sc itemScope, sortBy string, items []itemJSON) error {
	sv, bv, err := a.sortValues(r, sc, sortBy)
	if err != nil {
		return err
	}
	for i := range items {
		if items[i].Type == "series" {
			items[i].val = sv[items[i].id]
		} else {
			items[i].val = bv[items[i].id]
		}
	}
	return nil
}
