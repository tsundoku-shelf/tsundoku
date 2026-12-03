package server

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Jeansy91/tsundoku/internal/auth"
	"github.com/Jeansy91/tsundoku/internal/library"
)

// libraryAPI serves libraries, series, books and covers. Every handler only returns what the
// signed-in user may see (see access.go); anything else answers 404, as if it did not exist.
type libraryAPI struct {
	db      *sql.DB
	scans   *library.Manager
	dataDir string
}

func (a *libraryAPI) routes(r chi.Router) {
	r.With(requireRole(auth.RoleAdmin)).Post("/libraries", a.createLibrary)
	r.With(requireRole(auth.RoleAdmin)).Patch("/libraries/{id}", a.updateLibrary)
	r.With(requireRole(auth.RoleAdmin)).Delete("/libraries/{id}", a.deleteLibrary)
	r.With(requireRole(auth.RoleLibrarian)).Post("/libraries/{id}/scan", a.startScan)
	r.Get("/libraries", a.listLibraries)
	r.Get("/libraries/{id}", a.getLibrary)
	r.Get("/libraries/{id}/scan", a.scanStatus)
	r.Get("/libraries/{id}/series", a.listSeries)
	r.Get("/series/{id}", a.getSeries)
	r.Get("/series/{id}/cover", a.seriesCover)
	r.Get("/libraries/{id}/books", a.listBooks)
	r.Get("/books/recent", a.recentBooks)
	r.Get("/books/continue", a.continueBooks)
	r.Get("/books/spotlight", a.spotlight)
	r.Get("/books/new-volumes", a.newVolumes)
	r.Get("/books/{id}", a.getBook)
	r.Get("/books/{id}/cover", a.bookCover)
}

type libraryJSON struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	RootPath string `json:"root_path,omitempty"` // admins only
	Kind     string `json:"kind"`
	Mode     string `json:"mode"`
	// Writeback: metadata is written into the files (managed libraries only; read-only ones never are).
	Writeback    bool           `json:"writeback"`
	TargetFormat *string        `json:"target_format"`
	LastScanAt   *string        `json:"last_scan_at"`
	SeriesCount  int            `json:"series_count"`
	BookCount    int            `json:"book_count"`
	Scan         library.Status `json:"scan"`
}

// librarySelect returns the query for the libraries u may see, with counts of what u may see in
// them, followed by "WHERE <visible>"; callers append "AND ..." conditions.
func librarySelect(u *auth.User) (string, []any) {
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	lv, largs := libraryVisible(u, "l.id")
	q := `
	SELECT l.id, l.name, l.root_path, l.kind, l.mode, l.target_format, l.last_scan_at, l.writeback,
	       (SELECT COUNT(*) FROM series s WHERE s.library_id = l.id AND ` + sv + `),
	       (SELECT COUNT(*) FROM books b WHERE b.library_id = l.id AND ` + bv + `)
	FROM libraries l WHERE ` + lv
	return q, append(append(sargs, bargs...), largs...)
}

func (a *libraryAPI) scanLibrary(u *auth.User, row interface{ Scan(...any) error }) (libraryJSON, error) {
	var l libraryJSON
	err := row.Scan(&l.ID, &l.Name, &l.RootPath, &l.Kind, &l.Mode, &l.TargetFormat, &l.LastScanAt, &l.Writeback,
		&l.SeriesCount, &l.BookCount)
	if err == nil {
		l.Scan = a.scans.Status(l.ID)
	}
	if !u.IsAdmin() {
		l.RootPath = "" // server paths are none of a reader's business
	}
	return l, err
}

// queryLibrary loads one library if u may see it.
func (a *libraryAPI) queryLibrary(r *http.Request, id int64) (libraryJSON, error) {
	u := currentUser(r)
	q, args := librarySelect(u)
	return a.scanLibrary(u, a.db.QueryRowContext(r.Context(), q+` AND l.id = ?`, append(args, id)...))
}

// canSeeLibrary answers 404 and returns false if the library does not exist for u.
func (a *libraryAPI) canSeeLibrary(w http.ResponseWriter, r *http.Request, id int64) bool {
	lv, args := libraryVisible(currentUser(r), "id")
	var n int
	err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM libraries WHERE id = ? AND `+lv,
		append([]any{id}, args...)...).Scan(&n)
	if err != nil {
		serverError(w, err)
		return false
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "library not found")
		return false
	}
	return true
}

func (a *libraryAPI) listLibraries(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	q, args := librarySelect(u)
	rows, err := a.db.QueryContext(r.Context(), q+` ORDER BY l.name COLLATE NOCASE`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []libraryJSON{}
	for rows.Next() {
		l, err := a.scanLibrary(u, rows)
		if err != nil {
			serverError(w, err)
			return
		}
		out = append(out, l)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *libraryAPI) getLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	l, err := a.queryLibrary(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (a *libraryAPI) createLibrary(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name         string `json:"name"`
		RootPath     string `json:"root_path"`
		Kind         string `json:"kind"`
		Mode         string `json:"mode"`
		TargetFormat string `json:"target_format"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Mode == "" {
		in.Mode = "readonly"
	}
	switch {
	case in.Name == "":
		writeError(w, http.StatusBadRequest, "name is required")
		return
	case in.Kind != "book" && in.Kind != "manga" && in.Kind != "comic":
		writeError(w, http.StatusBadRequest, "kind must be book, manga or comic")
		return
	case in.Mode != "readonly" && in.Mode != "managed":
		writeError(w, http.StatusBadRequest, "mode must be readonly or managed")
		return
	case !filepath.IsAbs(in.RootPath):
		writeError(w, http.StatusBadRequest, "root_path must be an absolute path")
		return
	}
	root := filepath.Clean(in.RootPath)
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		writeError(w, http.StatusBadRequest, "root_path is not a folder the server can read")
		return
	}
	// Nested libraries would list the same files twice.
	rows, err := a.db.QueryContext(r.Context(), `SELECT name, root_path FROM libraries`)
	if err != nil {
		serverError(w, err)
		return
	}
	for rows.Next() {
		var name, other string
		if rows.Scan(&name, &other) == nil && pathsOverlap(root, other) {
			rows.Close()
			writeError(w, http.StatusConflict, fmt.Sprintf("folder overlaps with library %q", name))
			return
		}
	}
	rows.Close()

	var target any
	if in.TargetFormat != "" {
		target = strings.ToLower(in.TargetFormat)
	}
	var id int64
	err = a.db.QueryRowContext(r.Context(),
		`INSERT INTO libraries (name, root_path, kind, mode, target_format) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		in.Name, root, in.Kind, in.Mode, target).Scan(&id)
	if err != nil {
		serverError(w, err)
		return
	}
	if err := a.scans.Start(id, false); err != nil {
		serverError(w, err)
		return
	}
	l, err := a.queryLibrary(r, id)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, l)
}

// updateLibrary changes settings of a library. Only the write-back switch can be changed so far.
func (a *libraryAPI) updateLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Writeback *bool `json:"writeback"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Writeback != nil {
		res, err := a.db.ExecContext(r.Context(), `UPDATE libraries SET writeback = ? WHERE id = ?`, *in.Writeback, id)
		if err != nil {
			serverError(w, err)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			writeError(w, http.StatusNotFound, "library not found")
			return
		}
	}
	l, err := a.queryLibrary(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func pathsOverlap(a, b string) bool {
	a, b = filepath.Clean(a)+string(filepath.Separator), filepath.Clean(b)+string(filepath.Separator)
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func (a *libraryAPI) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if a.scans.Status(id).Running {
		writeError(w, http.StatusConflict, library.ErrScanRunning.Error())
		return
	}
	bookIDs, _ := a.ids(r, `SELECT id FROM books WHERE library_id = ?`, id)
	seriesIDs, _ := a.ids(r, `SELECT id FROM series WHERE library_id = ?`, id)
	res, err := a.db.ExecContext(r.Context(), `DELETE FROM libraries WHERE id = ?`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	// Only Tsundoku's own data goes; the files in the library folder are never touched here.
	for _, b := range bookIDs {
		os.Remove(library.BookCoverPath(a.dataDir, b))
		os.Remove(library.BookOriginalCoverPath(a.dataDir, b))
	}
	for _, s := range seriesIDs {
		os.Remove(library.SeriesCoverPath(a.dataDir, s))
	}
	_, _ = a.db.ExecContext(r.Context(), `
		DELETE FROM authors
		WHERE NOT EXISTS (SELECT 1 FROM book_authors ba WHERE ba.author_id = authors.id)
		  AND NOT EXISTS (SELECT 1 FROM series s WHERE s.author_id = authors.id)
		  AND NOT EXISTS (SELECT 1 FROM series_authors sa WHERE sa.author_id = authors.id)`)
	w.WriteHeader(http.StatusNoContent)
}

func (a *libraryAPI) ids(r *http.Request, q string, args ...any) ([]int64, error) {
	rows, err := a.db.QueryContext(r.Context(), q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return out, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (a *libraryAPI) startScan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"
	switch err := a.scans.Start(id, force); {
	case errors.Is(err, library.ErrLibraryNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, library.ErrScanRunning):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusAccepted, a.scans.Status(id))
	}
}

func (a *libraryAPI) scanStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	writeJSON(w, http.StatusOK, a.scans.Status(id))
}

type seriesJSON struct {
	ID               int64    `json:"id"`
	LibraryID        int64    `json:"library_id"`
	Title            string   `json:"title"`
	SortTitle        *string  `json:"sort_title"`
	Author           *string  `json:"author"`
	Year             *int     `json:"year"`
	Publisher        *string  `json:"publisher"`
	Status           *string  `json:"status"`
	Language         *string  `json:"language"`
	ReadingDirection *string  `json:"reading_direction"`
	AgeRating        *string  `json:"age_rating"`
	TotalVolumes     *int     `json:"total_volumes"`
	Summary          *string  `json:"summary,omitempty"`
	BookCount        int      `json:"book_count"`
	CoverURL         string   `json:"cover_url"`
	Genres           []string `json:"genres,omitempty"`
	Tags             []string `json:"tags,omitempty"`
}

const seriesSelect = `
	SELECT s.id, s.library_id, s.title, s.sort_title, a.name, s.year, s.publisher, s.status, s.language,
	       s.reading_direction, s.age_rating, s.total_volumes, s.summary,
	       (SELECT COUNT(*) FROM books b WHERE b.series_id = s.id)
	FROM series s LEFT JOIN authors a ON a.id = s.author_id`

func scanSeries(row interface{ Scan(...any) error }) (seriesJSON, error) {
	var s seriesJSON
	err := row.Scan(&s.ID, &s.LibraryID, &s.Title, &s.SortTitle, &s.Author, &s.Year, &s.Publisher,
		&s.Status, &s.Language, &s.ReadingDirection, &s.AgeRating, &s.TotalVolumes, &s.Summary, &s.BookCount)
	s.CoverURL = fmt.Sprintf("/api/v1/series/%d/cover", s.ID)
	return s, err
}

func (a *libraryAPI) listSeries(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	limit, offset := paging(r)
	sv, sargs := seriesVisible(currentUser(r))
	rows, err := a.db.QueryContext(r.Context(), seriesSelect+`
		WHERE s.library_id = ? AND `+sv+`
		ORDER BY COALESCE(s.sort_title, s.title) COLLATE NOCASE, s.id
		LIMIT ? OFFSET ?`, append(append([]any{id}, sargs...), limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []seriesJSON{}
	for rows.Next() {
		s, err := scanSeries(rows)
		if err != nil {
			serverError(w, err)
			return
		}
		s.Summary = nil // keep list responses small
		out = append(out, s)
	}
	var total int
	_ = a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM series s WHERE s.library_id = ? AND `+sv,
		append([]any{id}, sargs...)...).Scan(&total)
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": out})
}

type bookJSON struct {
	ID          int64        `json:"id"`
	LibraryID   int64        `json:"library_id"`
	SeriesID    *int64       `json:"series_id"`
	Title       string       `json:"title"`
	Number      *float64     `json:"number"`
	Format      string       `json:"format"`
	PageCount   *int         `json:"page_count"`
	SizeBytes   int64        `json:"size_bytes"`
	Year        *int         `json:"year"`
	ReleaseDate *string      `json:"release_date"`
	Publisher   *string      `json:"publisher"`
	Language    *string      `json:"language"`
	ISBN        *string      `json:"isbn"`
	Summary     *string      `json:"summary,omitempty"`
	Path        string       `json:"path,omitempty"` // librarians and admins only
	ScanError   *string      `json:"scan_error,omitempty"`
	CoverURL    string       `json:"cover_url"`
	Authors     []authorJSON `json:"authors"`
	SeriesTitle *string      `json:"series_title"` // null for standalone books
	LibraryKind string       `json:"library_kind"` // book, manga or comic
	// Progress is only set by /books/continue.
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
	Role string `json:"role"`
}

const bookSelect = `
	SELECT b.id, b.library_id, b.series_id, b.title, b.number, b.format, b.page_count, b.size_bytes, b.year,
	       b.release_date, b.publisher, b.language, b.isbn, b.summary, b.path, b.scan_error,
	       sr.title, lb.kind
	FROM books b
	LEFT JOIN series sr ON sr.id = b.series_id
	JOIN libraries lb ON lb.id = b.library_id`

func scanBook(u *auth.User, row interface{ Scan(...any) error }) (bookJSON, error) {
	var b bookJSON
	err := row.Scan(&b.ID, &b.LibraryID, &b.SeriesID, &b.Title, &b.Number, &b.Format, &b.PageCount,
		&b.SizeBytes, &b.Year, &b.ReleaseDate, &b.Publisher, &b.Language, &b.ISBN, &b.Summary, &b.Path,
		&b.ScanError, &b.SeriesTitle, &b.LibraryKind)
	b.CoverURL = fmt.Sprintf("/api/v1/books/%d/cover", b.ID)
	if !u.Role.AtLeast(auth.RoleLibrarian) {
		b.Path = ""
	}
	b.Authors = []authorJSON{}
	return b, err
}

func (a *libraryAPI) authorsOf(r *http.Request, books []bookJSON) error {
	if len(books) == 0 {
		return nil
	}
	idx := map[int64]int{}
	ph := make([]string, len(books))
	args := make([]any, len(books))
	for i, b := range books {
		idx[b.ID] = i
		ph[i] = "?"
		args[i] = b.ID
	}
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT ba.book_id, a.id, a.name, ba.role FROM book_authors ba JOIN authors a ON a.id = ba.author_id
		WHERE ba.book_id IN (`+strings.Join(ph, ",")+`) ORDER BY ba.rowid`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var bookID int64
		var au authorJSON
		if err := rows.Scan(&bookID, &au.ID, &au.Name, &au.Role); err != nil {
			return err
		}
		i := idx[bookID]
		books[i].Authors = append(books[i].Authors, au)
	}
	return rows.Err()
}

func (a *libraryAPI) getSeries(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	s, err := scanSeries(a.db.QueryRowContext(r.Context(), seriesSelect+` WHERE s.id = ? AND `+sv,
		append([]any{id}, sargs...)...))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "series not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if rows, err := a.db.QueryContext(r.Context(), `SELECT kind, value FROM series_tags WHERE series_id = ? ORDER BY value`, id); err == nil {
		for rows.Next() {
			var kind, v string
			if rows.Scan(&kind, &v) == nil {
				if kind == "genre" {
					s.Genres = append(s.Genres, v)
				} else {
					s.Tags = append(s.Tags, v)
				}
			}
		}
		rows.Close()
	}

	bv, bargs := bookVisible(u)
	rows, err := a.db.QueryContext(r.Context(), bookSelect+`
		WHERE b.series_id = ? AND `+bv+` ORDER BY b.number IS NULL, b.number, b.title COLLATE NOCASE`,
		append([]any{id}, bargs...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	books := []bookJSON{}
	for rows.Next() {
		b, err := scanBook(u, rows)
		if err != nil {
			rows.Close()
			serverError(w, err)
			return
		}
		b.Summary = nil
		books = append(books, b)
	}
	rows.Close()
	if err := a.authorsOf(r, books); err != nil {
		serverError(w, err)
		return
	}
	if err := a.attachProgress(r, u.ID, books); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"series": s, "books": books})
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

// limitParam reads ?limit= with a default and a maximum of 50.
func limitParam(r *http.Request, def int) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if n <= 0 {
		return def
	}
	return min(n, 50)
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
	writeJSON(w, http.StatusOK, books)
}

// continueBooks lists the books the user has started but not finished, most recently read first.
// read_progress.percent is a fraction from 0 to 1.
func (a *libraryAPI) continueBooks(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	bv, bargs := bookVisible(u)
	books, err := a.queryBooks(r, ` JOIN read_progress rp ON rp.book_id = b.id AND rp.user_id = ?
		WHERE rp.completed = 0 AND `+bv+` ORDER BY rp.updated_at DESC, b.id DESC LIMIT ?`,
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
			WHERE rp.user_id = ? AND pb.series_id = b.series_id) DESC, b.created_at DESC, b.id DESC LIMIT ?`,
		append(append([]any{}, bargs...), u.ID, limitParam(r, 5)))
	if err != nil {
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
				WHERE rp.user_id = ? AND pb.series_id = s.id)
		) WHERE fv IS NOT NULL
		UNION ALL
		SELECT b.id FROM books b
		WHERE b.series_id IS NULL AND ` + bv + ` AND NOT EXISTS (
			SELECT 1 FROM read_progress rp WHERE rp.user_id = ? AND rp.book_id = b.id)`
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
	writeJSON(w, http.StatusOK, books[0])
}

func (a *libraryAPI) bookCover(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	bv, bargs := bookVisible(currentUser(r))
	var n int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM books b WHERE b.id = ? AND `+bv,
		append([]any{id}, bargs...)...).Scan(&n); err != nil || n == 0 {
		http.NotFound(w, r)
		return
	}
	serveCover(w, r, library.BookCoverPath(a.dataDir, id))
}

// seriesCover serves cover.jpg from the series folder if there is one, else the cover of the
// first volume that has one.
func (a *libraryAPI) seriesCover(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	var n int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM series s WHERE s.id = ? AND `+sv,
		append([]any{id}, sargs...)...).Scan(&n); err != nil || n == 0 {
		http.NotFound(w, r)
		return
	}
	p := library.SeriesCoverPath(a.dataDir, id)
	if _, err := os.Stat(p); err != nil {
		var bookID int64
		bv, bargs := bookVisible(u)
		err := a.db.QueryRowContext(r.Context(), `
			SELECT b.id FROM books b WHERE b.series_id = ? AND b.has_cover = 1 AND `+bv+`
			ORDER BY b.number IS NULL, b.number, b.title COLLATE NOCASE LIMIT 1`,
			append([]any{id}, bargs...)...).Scan(&bookID)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		p = library.BookCoverPath(a.dataDir, bookID)
	}
	serveCover(w, r, p)
}

func serveCover(w http.ResponseWriter, r *http.Request, p string) {
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	// Clients revalidate with If-Modified-Since, which ServeContent answers with 304.
	w.Header().Set("Cache-Control", "private, max-age=3600, stale-while-revalidate=86400")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}

func paging(r *http.Request) (limit, offset int) {
	limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 {
		limit = 100
	}
	return min(limit, 500), max(offset, 0)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// serverError logs err and answers 500 without details, which could reveal paths or SQL.
func serverError(w http.ResponseWriter, err error) {
	slog.Error("request failed", "err", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}
