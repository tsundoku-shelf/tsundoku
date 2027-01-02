package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

// Boards are a user's own shelves: series, single volumes and standalone books of any library, in an order
// of the user's choice. A board belongs to one user; to anybody else it does not exist. What the user may
// not see is left out of lists and counts, but stays on the board.

const (
	maxBoards         = 100
	maxBoardItems     = 2000
	maxBoardNameRunes = 60
)

var (
	errBoardName      = errors.New("a board with this name already exists")
	errTooManyBoards  = errors.New("you can have at most 100 boards")
	errBoardFull      = errors.New("a board can hold at most 2000 items")
	errBoardNotFound  = errors.New("board not found")
	errForeignBoardID = errors.New("unknown board id")
)

func writeBoardError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errBoardName):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, errTooManyBoards), errors.Is(err, errBoardFull), errors.Is(err, errForeignBoardID):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, errBoardNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		serverError(w, err)
	}
}

func (a *libraryAPI) boardRoutes(r chi.Router) {
	r.Get("/boards", a.listBoards)
	r.Post("/boards", a.createBoard)
	r.Put("/boards/order", a.orderBoards)
	r.Patch("/boards/{id}", a.renameBoard)
	r.Delete("/boards/{id}", a.deleteBoard)
	r.Get("/boards/{id}/items", a.listBoardItems)
	r.Put("/boards/{id}/items", a.addBoardItem)
	r.Put("/boards/{id}/items/order", a.orderBoardItems)
	r.Delete("/boards/{id}/items/series/{itemID}", a.removeBoardItem("series_id"))
	r.Delete("/boards/{id}/items/book/{itemID}", a.removeBoardItem("book_id"))
}

type boardJSON struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	ItemCount int    `json:"item_count"` // what the user may see
	// Contains says whether the item asked for with ?series= or ?book= is on the board.
	Contains *bool `json:"contains,omitempty"`
}

// boardItemRef names a series or a book in a request body.
type boardItemRef struct {
	SeriesID *int64 `json:"series_id"`
	BookID   *int64 `json:"book_id"`
}

// boardTarget is the item of a boardItemRef: its column in board_items and its id.
type boardTarget struct {
	col string // "series_id" or "book_id"
	id  int64
}

// canSeeTarget answers 404 and returns false if the user may not see the item.
func (a *libraryAPI) canSeeTarget(w http.ResponseWriter, r *http.Request, t boardTarget) bool {
	check, msg := canSeeSeries, "series not found"
	if t.col == "book_id" {
		check, msg = canSeeBook, "book not found"
	}
	found, err := check(r.Context(), a.db, currentUser(r), t.id)
	if err != nil {
		serverError(w, err)
		return false
	}
	if !found {
		writeError(w, http.StatusNotFound, msg)
		return false
	}
	return true
}

// ownBoard reads the board id of the path and answers 404 unless the board is the user's.
func (a *libraryAPI) ownBoard(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return 0, false
	}
	found, err := rowExists(r.Context(), a.db, `SELECT 1 FROM boards WHERE id = ? AND user_id = ?`, id, []any{currentUser(r).ID})
	if err != nil {
		serverError(w, err)
		return 0, false
	}
	if !found {
		writeBoardError(w, errBoardNotFound)
		return 0, false
	}
	return id, true
}

// boardName returns the trimmed name, or false if it is not a valid one.
func boardName(s string) (string, bool) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	return s, n >= 1 && n <= maxBoardNameRunes && !strings.ContainsFunc(s, unicode.IsControl)
}

// boardNameKey is what makes a name unique for a user: without case, and the same for composed and
// decomposed letters.
func boardNameKey(name string) string {
	return cases.Fold().String(norm.NFC.String(name))
}

// queryBoards returns the user's boards in their order, with one query. boardID limits it to one board
// (0: all); contains, if set, fills Contains.
func (a *libraryAPI) queryBoards(ctx context.Context, u *auth.User, boardID int64, contains *boardTarget) ([]boardJSON, error) {
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	has, hasArgs := `0`, []any(nil)
	if contains != nil {
		if contains.col == "series_id" {
			has = `EXISTS (SELECT 1 FROM board_items bi JOIN series s ON s.id = bi.series_id
				WHERE bi.board_id = bd.id AND bi.series_id = ? AND ` + sv + `)`
			hasArgs = concatArgs([]any{contains.id}, sargs)
		} else {
			has = `EXISTS (SELECT 1 FROM board_items bi JOIN books b ON b.id = bi.book_id
				WHERE bi.board_id = bd.id AND bi.book_id = ? AND ` + bv + `)`
			hasArgs = concatArgs([]any{contains.id}, bargs)
		}
	}
	cond, cargs := `bd.user_id = ?`, []any{u.ID}
	if boardID != 0 {
		cond, cargs = cond+` AND bd.id = ?`, append(cargs, boardID)
	}
	rows, err := a.db.QueryContext(ctx, `
		SELECT bd.id, bd.name,
		       (SELECT COUNT(*) FROM board_items bi JOIN series s ON s.id = bi.series_id WHERE bi.board_id = bd.id AND `+sv+`)
		     + (SELECT COUNT(*) FROM board_items bi JOIN books b ON b.id = bi.book_id WHERE bi.board_id = bd.id AND `+bv+`),
		       `+has+`
		FROM boards bd WHERE `+cond+` ORDER BY bd.position, bd.id`,
		concatArgs(sargs, bargs, hasArgs, cargs)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []boardJSON{}
	for rows.Next() {
		var b boardJSON
		var found bool
		if err := rows.Scan(&b.ID, &b.Name, &b.ItemCount, &found); err != nil {
			return nil, err
		}
		if contains != nil {
			b.Contains = &found
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (a *libraryAPI) writeBoard(w http.ResponseWriter, r *http.Request, status int, id int64) {
	list, err := a.queryBoards(r.Context(), currentUser(r), id, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(list) == 0 { // deleted in the meantime
		writeBoardError(w, errBoardNotFound)
		return
	}
	writeJSON(w, status, list[0])
}

func (a *libraryAPI) listBoards(w http.ResponseWriter, r *http.Request) {
	var contains *boardTarget
	q := r.URL.Query()
	if q.Has("series") && q.Has("book") {
		writeError(w, http.StatusBadRequest, "give series or book, not both")
		return
	}
	for param, col := range map[string]string{"series": "series_id", "book": "book_id"} {
		if !q.Has(param) {
			continue
		}
		id, err := strconv.ParseInt(q.Get(param), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "invalid id")
			return
		}
		contains = &boardTarget{col, id}
	}
	list, err := a.queryBoards(r.Context(), currentUser(r), 0, contains)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *libraryAPI) createBoard(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		boardItemRef
	}
	if !decode(w, r, &in) {
		return
	}
	name, ok := boardName(in.Name)
	if !ok {
		writeError(w, http.StatusBadRequest, "name must have 1 to 60 characters")
		return
	}
	var item *boardTarget
	switch {
	case in.SeriesID != nil && in.BookID != nil:
		writeError(w, http.StatusBadRequest, "give series_id or book_id, not both")
		return
	case in.SeriesID != nil:
		item = &boardTarget{"series_id", *in.SeriesID}
	case in.BookID != nil:
		item = &boardTarget{"book_id", *in.BookID}
	}
	if item != nil && !a.canSeeTarget(w, r, *item) {
		return
	}
	u := currentUser(r)
	ctx := r.Context()
	var id int64
	err := db.InTx(ctx, a.db, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM boards WHERE user_id = ?`, u.ID).Scan(&n); err != nil {
			return err
		}
		if err := boardNameFree(ctx, tx, u.ID, 0, name); err != nil {
			return err
		}
		if n >= maxBoards {
			return errTooManyBoards
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO boards (user_id, name, name_key, position)
			VALUES (?, ?, ?, (SELECT COALESCE(MAX(position), -1) + 1 FROM boards WHERE user_id = ?))
			RETURNING id`, u.ID, name, boardNameKey(name), u.ID).Scan(&id); err != nil {
			return err
		}
		if item == nil {
			return nil
		}
		return insertBoardItem(ctx, tx, id, *item)
	})
	if err != nil {
		writeBoardError(w, err)
		return
	}
	a.writeBoard(w, r, http.StatusCreated, id)
}

// boardNameFree returns errBoardName if another board of the user (other than self) has this name.
func boardNameFree(ctx context.Context, tx *sql.Tx, userID, self int64, name string) error {
	var taken bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM boards WHERE user_id = ? AND name_key = ? AND id <> ?)`,
		userID, boardNameKey(name), self).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return errBoardName
	}
	return nil
}

func (a *libraryAPI) renameBoard(w http.ResponseWriter, r *http.Request) {
	id, ok := a.ownBoard(w, r)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	name, ok := boardName(in.Name)
	if !ok {
		writeError(w, http.StatusBadRequest, "name must have 1 to 60 characters")
		return
	}
	u := currentUser(r)
	ctx := r.Context()
	err := db.InTx(ctx, a.db, func(tx *sql.Tx) error {
		if err := boardNameFree(ctx, tx, u.ID, id, name); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE boards SET name = ?, name_key = ? WHERE id = ? AND user_id = ?`,
			name, boardNameKey(name), id, u.ID)
		return err
	})
	if err != nil {
		writeBoardError(w, err)
		return
	}
	a.writeBoard(w, r, http.StatusOK, id)
}

func (a *libraryAPI) deleteBoard(w http.ResponseWriter, r *http.Request) {
	id, ok := a.ownBoard(w, r)
	if !ok {
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `DELETE FROM boards WHERE id = ? AND user_id = ?`, id, currentUser(r).ID); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// listedFirst returns the keys of current with the listed ones first, in the listed order, and the others
// after them in their old order. Listed keys that are not in current, and repeats, are ignored.
func listedFirst[K comparable](current, listed []K) []K {
	left := make(map[K]bool, len(current))
	for _, k := range current {
		left[k] = true
	}
	out := make([]K, 0, len(current))
	for _, k := range slices.Concat(listed, current) {
		if left[k] {
			out = append(out, k)
			delete(left, k)
		}
	}
	return out
}

// queryIDs reads the ids of a one-column query.
func queryIDs(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// setPositions numbers the rows of a table in the order of ids.
func setPositions(ctx context.Context, tx *sql.Tx, query string, ids []int64) error {
	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, id := range ids {
		if _, err := stmt.ExecContext(ctx, i, id); err != nil {
			return err
		}
	}
	return nil
}

func (a *libraryAPI) orderBoards(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !decode(w, r, &in) {
		return
	}
	u := currentUser(r)
	ctx := r.Context()
	err := db.InTx(ctx, a.db, func(tx *sql.Tx) error {
		ids, err := queryIDs(ctx, tx, `SELECT id FROM boards WHERE user_id = ? ORDER BY position, id`, u.ID)
		if err != nil {
			return err
		}
		own := make(map[int64]bool, len(ids))
		for _, id := range ids {
			own[id] = true
		}
		for _, id := range in.IDs {
			if !own[id] {
				return errForeignBoardID
			}
		}
		return setPositions(ctx, tx, `UPDATE boards SET position = ? WHERE id = ?`, listedFirst(ids, in.IDs))
	})
	if err != nil {
		writeBoardError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// insertBoardItem appends an item to a board; one that is on it already stays where it is.
func insertBoardItem(ctx context.Context, tx *sql.Tx, boardID int64, t boardTarget) error {
	var there bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM board_items WHERE board_id = ? AND `+t.col+` = ?)`,
		boardID, t.id).Scan(&there); err != nil || there {
		return err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM board_items WHERE board_id = ?`, boardID).Scan(&n); err != nil {
		return err
	}
	if n >= maxBoardItems {
		return errBoardFull
	}
	table := "series"
	if t.col == "book_id" {
		table = "books"
	}
	// Selected from its table, so that an item deleted in the meantime is left out instead of failing.
	_, err := tx.ExecContext(ctx, `INSERT INTO board_items (board_id, `+t.col+`, position)
		SELECT ?, id, (SELECT COALESCE(MAX(position), -1) + 1 FROM board_items WHERE board_id = ?)
		FROM `+table+` WHERE id = ?`, boardID, boardID, t.id)
	return err
}

func (a *libraryAPI) addBoardItem(w http.ResponseWriter, r *http.Request) {
	id, ok := a.ownBoard(w, r)
	if !ok {
		return
	}
	var in boardItemRef
	if !decode(w, r, &in) {
		return
	}
	if (in.SeriesID == nil) == (in.BookID == nil) {
		writeError(w, http.StatusBadRequest, "give either series_id or book_id")
		return
	}
	var item boardTarget
	if in.SeriesID != nil {
		item = boardTarget{"series_id", *in.SeriesID}
	} else {
		item = boardTarget{"book_id", *in.BookID}
	}
	if !a.canSeeTarget(w, r, item) {
		return
	}
	if err := db.InTx(r.Context(), a.db, func(tx *sql.Tx) error {
		return insertBoardItem(r.Context(), tx, id, item)
	}); err != nil {
		writeBoardError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// removeBoardItem takes the series or book (by column) of the path off the board.
func (a *libraryAPI) removeBoardItem(col string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := a.ownBoard(w, r)
		if !ok {
			return
		}
		item, err := strconv.ParseInt(chi.URLParam(r, "itemID"), 10, 64)
		if err != nil || item <= 0 {
			writeError(w, http.StatusBadRequest, "invalid id")
			return
		}
		if _, err := a.db.ExecContext(r.Context(), `DELETE FROM board_items WHERE board_id = ? AND `+col+` = ?`, id, item); err != nil {
			serverError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// itemRef identifies a shelf entry as board_items does: type "series" or "book" and the id.
type itemRef struct {
	Type string `json:"type"`
	ID   int64  `json:"id"`
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// boardEntries returns the entries of a board in its own order, with their row ids in board_items.
func boardEntries(ctx context.Context, q querier, boardID int64) ([]itemRef, map[itemRef]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, series_id, book_id FROM board_items WHERE board_id = ? ORDER BY position, id`, boardID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var refs []itemRef
	ids := map[itemRef]int64{}
	for rows.Next() {
		var row int64
		var series, book sql.NullInt64
		if err := rows.Scan(&row, &series, &book); err != nil {
			return nil, nil, err
		}
		ref := itemRef{"series", series.Int64}
		if book.Valid {
			ref = itemRef{"book", book.Int64}
		}
		refs = append(refs, ref)
		ids[ref] = row
	}
	return refs, ids, rows.Err()
}

func (a *libraryAPI) orderBoardItems(w http.ResponseWriter, r *http.Request) {
	id, ok := a.ownBoard(w, r)
	if !ok {
		return
	}
	// A full board does not fit into the 64 KiB of decode.
	var in struct {
		Items []itemRef `json:"items"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	ctx := r.Context()
	err := db.InTx(ctx, a.db, func(tx *sql.Tx) error {
		refs, rowIDs, err := boardEntries(ctx, tx, id)
		if err != nil {
			return err
		}
		ids := make([]int64, 0, len(refs))
		for _, ref := range listedFirst(refs, in.Items) {
			ids = append(ids, rowIDs[ref])
		}
		return setPositions(ctx, tx, `UPDATE board_items SET position = ? WHERE id = ?`, ids)
	})
	if err != nil {
		writeBoardError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// keyBoardVolumes gives the volumes of a series on a board the title they sort by: "<series title> <number>",
// with the volumes of a series in numeric order.
func (a *libraryAPI) keyBoardVolumes(r *http.Request, boardID int64, items []itemJSON) error {
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT b.id, s.title, s.sort_title, b.number FROM board_items bi
		JOIN books b ON b.id = bi.book_id JOIN series s ON s.id = b.series_id
		WHERE bi.board_id = ?`, boardID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type volume struct {
		key    string
		number sql.NullFloat64
	}
	volumes := map[int64]volume{}
	for rows.Next() {
		var id int64
		var title string
		var sortTitle *string
		var v volume
		if err := rows.Scan(&id, &title, &sortTitle, &v.number); err != nil {
			return err
		}
		v.key = itemKey(title, sortTitle)
		volumes[id] = v
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		if v, ok := volumes[items[i].id]; ok && items[i].Type == "book" {
			items[i].key = v.key
			items[i].numbered, items[i].number = v.number.Valid, v.number.Float64
		}
	}
	return nil
}

// parseBoardSort is parseSort for a board, whose default is its own order.
func parseBoardSort(sortBy, order string) (string, string) {
	if defaultOrder(sortBy) == "" {
		sortBy = sortOwn
	}
	if order != orderAsc && order != orderDesc {
		order = orderAsc
		if sortBy != sortOwn {
			order = defaultOrder(sortBy)
		}
	}
	return sortBy, order
}

func (a *libraryAPI) listBoardItems(w http.ResponseWriter, r *http.Request) {
	id, ok := a.ownBoard(w, r)
	if !ok {
		return
	}
	sortBy, order := parseBoardSort(r.URL.Query().Get("sort"), r.URL.Query().Get("order"))
	sc := itemScope{boardID: id}
	items, err := a.shelfItems(r, sc)
	if err != nil {
		serverError(w, err)
		return
	}
	switch sortBy {
	case sortOwn:
		refs, _, err := boardEntries(r.Context(), a.db, id)
		if err != nil {
			serverError(w, err)
			return
		}
		pos := make(map[itemRef]int64, len(refs))
		for i, ref := range refs {
			pos[ref] = int64(i)
		}
		for i := range items {
			n, ok := pos[itemRef{items[i].Type, items[i].id}]
			items[i].val = sortValue{has: ok, num: n}
		}
	case sortTitle:
	default:
		if err := a.setSortValues(r, sc, sortBy, items); err != nil {
			serverError(w, err)
			return
		}
	}
	sortItemsBy(items, sortBy, order)
	writeJSON(w, http.StatusOK, map[string]any{"total": len(items), "sort": sortBy, "order": order, "items": items})
}
