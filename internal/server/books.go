package server

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

type bookJSON struct {
	ID        int64    `json:"id"`
	LibraryID int64    `json:"library_id"`
	SeriesID  *int64   `json:"series_id"`
	Title     string   `json:"title"`
	Number    *float64 `json:"number"`
	Format    string   `json:"format"`
	PageCount *int     `json:"page_count"`
	// PageCountEstimated: page_count is an estimate, the e-book has no fixed pages.
	PageCountEstimated bool    `json:"page_count_estimated"`
	SizeBytes          int64   `json:"size_bytes"`
	Year               *int    `json:"year"`
	ReleaseDate        *string `json:"release_date"`
	Publisher          *string `json:"publisher"`
	Language           *string `json:"language"`
	ISBN               *string `json:"isbn"`
	Summary            *string `json:"summary,omitempty"`
	Path               string  `json:"path,omitempty"` // librarians and admins only
	ScanError          *string `json:"scan_error,omitempty"`
	CoverURL           string  `json:"cover_url"`
	// CoverColor is the dominant colour of the cover as "#rrggbb"; "" if there is no cover or no colour yet.
	CoverColor  string       `json:"cover_color"`
	Authors     []authorJSON `json:"authors"`
	SeriesTitle *string      `json:"series_title"` // null for standalone books
	// AgeRating and Genres are only set by GET /books/{id}; books have no genres of their own, so these are the series' ones.
	AgeRating   *string  `json:"age_rating,omitempty"`
	Genres      []string `json:"genres,omitempty"`
	LibraryKind string   `json:"library_kind"` // book, manga or comic
	// Progress is the user's; only some endpoints set it (see attachProgress and the shelf lists).
	Progress *progressJSON `json:"progress,omitempty"`
}

// progressJSON is the current user's reading progress in a book.
type progressJSON struct {
	Percent   float64 `json:"percent"` // 0..1, as stored in read_progress.percent
	UpdatedAt string  `json:"updated_at"`
}

type authorJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// DisplayName is the name as the library of the book writes author names (naming_author); Name is the stored one.
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
}

// unixUpdated is books.updated_at in unix seconds: the version of a book's cover URL (see bookCoverURL).
const unixUpdated = `COALESCE(CAST(strftime('%s', b.updated_at) AS INTEGER), 0)`

// bookCoverURL is the URL of a book's cover, versioned with the book's updated_at in unix seconds. Cover changes bump
// updated_at, and a book that reuses the id of a deleted one has a different one, so a browser or service worker
// never shows the old cover of an id. The handler ignores the query.
func bookCoverURL(id, version int64) string {
	return fmt.Sprintf("/api/v1/books/%d/cover?v=%d", id, version)
}

const bookSelect = `
	SELECT b.id, b.library_id, b.series_id, b.title, b.number, b.format, b.page_count, b.size_bytes, b.year,
	       b.release_date, b.publisher, b.language, b.isbn, b.summary, b.path, b.scan_error,
	       sr.title, lb.kind, COALESCE(b.cover_color, ''), ` + unixUpdated + `,
	       COALESCE(b.page_count_source, '') = 'estimate'
	FROM books b
	LEFT JOIN series sr ON sr.id = b.series_id
	JOIN libraries lb ON lb.id = b.library_id`

func scanBook(u *auth.User, row interface{ Scan(...any) error }) (bookJSON, error) {
	var b bookJSON
	var version int64
	err := row.Scan(&b.ID, &b.LibraryID, &b.SeriesID, &b.Title, &b.Number, &b.Format, &b.PageCount,
		&b.SizeBytes, &b.Year, &b.ReleaseDate, &b.Publisher, &b.Language, &b.ISBN, &b.Summary, &b.Path,
		&b.ScanError, &b.SeriesTitle, &b.LibraryKind, &b.CoverColor, &version, &b.PageCountEstimated)
	b.CoverURL = bookCoverURL(b.ID, version)
	if !u.Role.AtLeast(auth.RoleLibrarian) {
		b.Path = ""
	}
	b.Authors = []authorJSON{}
	return b, err
}

func (a *libraryAPI) authorsOf(r *http.Request, books []bookJSON) error {
	idx := map[int64]int{}
	for i, b := range books {
		idx[b.ID] = i
	}
	// In chunks, so a list of thousands of books stays below SQLite's variable limit.
	const chunk = 500
	for start := 0; start < len(books); start += chunk {
		part := books[start:min(start+chunk, len(books))]
		ph := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		args := make([]any, len(part))
		for i, b := range part {
			args[i] = b.ID
		}
		rows, err := a.db.QueryContext(r.Context(), `
		SELECT ba.book_id, a.id, a.name, ba.role, a.sort_name, (SELECT l.naming_author FROM books b JOIN libraries l ON l.id = b.library_id WHERE b.id = ba.book_id)
		FROM book_authors ba JOIN authors a ON a.id = ba.author_id
		WHERE ba.book_id IN (`+ph+`) ORDER BY ba.rowid`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var bookID int64
			var au authorJSON
			var sort, order sql.NullString
			if err := rows.Scan(&bookID, &au.ID, &au.Name, &au.Role, &sort, &order); err != nil {
				rows.Close()
				return err
			}
			au.DisplayName = library.AuthorName(au.Name, sort.String, order.String)
			i := idx[bookID]
			books[i].Authors = append(books[i].Authors, au)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// queryBooks runs bookSelect with extra joins/conditions and returns the books with authors.
// tail follows the select (joins, WHERE, ORDER BY, LIMIT).
func (a *libraryAPI) queryBooks(r *http.Request, tail string, args []any) ([]bookJSON, error) {
	u := currentUser(r)
	rows, err := a.db.QueryContext(r.Context(), bookSelect+tail, args...)
	if err != nil {
		return nil, err
	}
	books := []bookJSON{}
	for rows.Next() {
		b, err := scanBook(u, rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		b.Summary = nil
		books = append(books, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return books, a.authorsOf(r, books)
}

// listBooks lists the books of a library; standalone=1 limits it to books outside any series.
func (a *libraryAPI) listBooks(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	limit, offset := paging(r)
	bv, bargs := bookVisible(currentUser(r))
	cond := ` WHERE b.library_id = ? AND ` + bv
	if r.URL.Query().Get("standalone") == "1" {
		cond += ` AND b.series_id IS NULL`
	}
	args := append([]any{id}, bargs...)
	books, err := a.queryBooks(r, cond+` ORDER BY b.title COLLATE NOCASE, b.id LIMIT ? OFFSET ?`,
		append(append([]any{}, args...), limit, offset))
	if err != nil {
		serverError(w, err)
		return
	}
	var total int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM books b`+cond, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": books})
}

// recentBooks lists the newest books across all libraries the user may see.
func (a *libraryAPI) recentBooks(w http.ResponseWriter, r *http.Request) {
	bv, bargs := bookVisible(currentUser(r))
	books, err := a.queryBooks(r, ` WHERE `+bv+` ORDER BY b.created_at DESC, b.id DESC LIMIT ?`,
		append(bargs, limitParam(r, 12)))
	if err != nil {
		serverError(w, err)
		return
	}
	if err := a.attachProgress(r, currentUser(r).ID, books); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, books)
}

// continueBooks lists the books the user has started but not finished, most recently read first.
// read_progress.percent is a fraction from 0 to 1.
func (a *libraryAPI) continueBooks(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	bv, bargs := bookVisible(u)
	books, err := a.queryBooks(r, ` JOIN read_progress rp ON rp.book_id = b.id AND rp.user_id = ?
		WHERE rp.completed = 0 AND rp.percent > 0 AND `+bv+` ORDER BY rp.updated_at DESC, b.id DESC LIMIT ?`,
		append(append([]any{u.ID}, bargs...), limitParam(r, 6)))
	if err != nil {
		serverError(w, err)
		return
	}
	if err := a.attachProgress(r, u.ID, books); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, books)
}

// attachProgress fills in the user's reading progress of the given books.
func (a *libraryAPI) attachProgress(r *http.Request, userID int64, books []bookJSON) error {
	if len(books) == 0 {
		return nil
	}
	idx := map[int64]*bookJSON{}
	ph := make([]string, len(books))
	args := []any{userID}
	for i := range books {
		idx[books[i].ID] = &books[i]
		ph[i] = "?"
		args = append(args, books[i].ID)
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT book_id, percent, updated_at FROM read_progress
		WHERE user_id = ? AND book_id IN (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var p progressJSON
		if err := rows.Scan(&id, &p.Percent, &p.UpdatedAt); err != nil {
			return err
		}
		idx[id].Progress = &p
	}
	return rows.Err()
}

// newVolumes lists volumes that arrived in a series more than an hour after its earliest other
// volume, so the initial scan of a series does not count. Series the user is reading come first.
func (a *libraryAPI) newVolumes(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	bv, bargs := bookVisible(u)
	books, err := a.queryBooks(r, ` WHERE b.series_id IS NOT NULL AND `+bv+` AND b.created_at > datetime(
			(SELECT MIN(o.created_at) FROM books o WHERE o.series_id = b.series_id AND o.id <> b.id), '+1 hour')
		ORDER BY EXISTS (SELECT 1 FROM read_progress rp JOIN books pb ON pb.id = rp.book_id
			WHERE rp.user_id = ? AND pb.series_id = b.series_id AND (rp.percent > 0 OR rp.completed = 1)) DESC, b.created_at DESC, b.id DESC LIMIT ?`,
		append(append([]any{}, bargs...), u.ID, limitParam(r, 5)))
	if err != nil {
		serverError(w, err)
		return
	}
	if err := a.attachProgress(r, u.ID, books); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, books)
}

// spotlight picks one unread book for the home page: the first volume of a series the user has
// not started, or a standalone book without progress. The pick is deterministic in ?seed=.
// It answers 204 when nothing qualifies.
func (a *libraryAPI) spotlight(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	seed, _ := strconv.ParseInt(r.URL.Query().Get("seed"), 10, 64)
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	// Each candidate is a book id; series contribute their first visible volume (as in getSeries).
	cand := `
		SELECT fv AS id FROM (
			SELECT (SELECT b.id FROM books b WHERE b.series_id = s.id AND ` + bv + `
			        ORDER BY b.number IS NULL, b.number, b.title COLLATE NOCASE, b.id LIMIT 1) AS fv
			FROM series s
			WHERE ` + sv + ` AND NOT EXISTS (
				SELECT 1 FROM read_progress rp JOIN books pb ON pb.id = rp.book_id
				WHERE rp.user_id = ? AND pb.series_id = s.id AND (rp.percent > 0 OR rp.completed = 1))
		) WHERE fv IS NOT NULL
		UNION ALL
		SELECT b.id FROM books b
		WHERE b.series_id IS NULL AND ` + bv + ` AND NOT EXISTS (
			SELECT 1 FROM read_progress rp WHERE rp.user_id = ? AND rp.book_id = b.id
				AND (rp.percent > 0 OR rp.completed = 1))`
	args := slices.Concat(bargs, sargs, []any{u.ID}, bargs, []any{u.ID})

	var n int64
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM (`+cand+`)`, args...).Scan(&n); err != nil {
		serverError(w, err)
		return
	}
	if n == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	off := ((seed % n) + n) % n
	var id int64
	if err := a.db.QueryRowContext(r.Context(), `SELECT id FROM (`+cand+`) ORDER BY id LIMIT 1 OFFSET ?`,
		append(args, off)...).Scan(&id); errors.Is(err, sql.ErrNoRows) {
		w.WriteHeader(http.StatusNoContent) // changed between the queries
		return
	} else if err != nil {
		serverError(w, err)
		return
	}
	books := []bookJSON{}
	b, err := scanBook(u, a.db.QueryRowContext(r.Context(), bookSelect+` WHERE b.id = ?`, id))
	if err == nil {
		books = append(books, b)
		err = a.authorsOf(r, books)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	var series *seriesJSON
	if books[0].SeriesID != nil {
		s, err := scanSeries(a.db.QueryRowContext(r.Context(), seriesSelect+` WHERE s.id = ?`, *books[0].SeriesID))
		if err != nil {
			serverError(w, err)
			return
		}
		series = &s
	}
	writeJSON(w, http.StatusOK, map[string]any{"book": books[0], "series": series})
}

func (a *libraryAPI) getBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	bv, bargs := bookVisible(u)
	b, err := scanBook(u, a.db.QueryRowContext(r.Context(), bookSelect+` WHERE b.id = ? AND `+bv,
		append([]any{id}, bargs...)...))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "book not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	books := []bookJSON{b}
	if err := a.authorsOf(r, books); err != nil {
		serverError(w, err)
		return
	}
	if err := a.attachProgress(r, u.ID, books); err != nil {
		serverError(w, err)
		return
	}
	if err := a.db.QueryRowContext(r.Context(), `SELECT age_rating FROM books WHERE id = ?`, id).Scan(&books[0].AgeRating); err != nil {
		serverError(w, err)
		return
	}
	if books[0].SeriesID != nil {
		rows, err := a.db.QueryContext(r.Context(), `SELECT value FROM series_tags WHERE series_id = ? AND kind = 'genre' ORDER BY value`, *books[0].SeriesID)
		if err != nil {
			serverError(w, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var g string
			if err := rows.Scan(&g); err != nil {
				serverError(w, err)
				return
			}
			books[0].Genres = append(books[0].Genres, g)
		}
		if err := rows.Err(); err != nil {
			serverError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, books[0])
}
