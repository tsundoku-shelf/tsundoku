package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Jeansy91/tsundoku/internal/library"
)

// libraryAPI serves libraries, series, books and covers.
// TODO: restrict to logged-in users and their libraries once authentication exists.
type libraryAPI struct {
	db      *sql.DB
	scans   *library.Manager
	dataDir string
}

func (a *libraryAPI) routes(r chi.Router) {
	r.Get("/libraries", a.listLibraries)
	r.Post("/libraries", a.createLibrary)
	r.Get("/libraries/{id}", a.getLibrary)
	r.Delete("/libraries/{id}", a.deleteLibrary)
	r.Post("/libraries/{id}/scan", a.startScan)
	r.Get("/libraries/{id}/scan", a.scanStatus)
	r.Get("/libraries/{id}/series", a.listSeries)
	r.Get("/series/{id}", a.getSeries)
	r.Get("/series/{id}/cover", a.seriesCover)
	r.Get("/books/{id}", a.getBook)
	r.Get("/books/{id}/cover", a.bookCover)
}

type libraryJSON struct {
	ID           int64          `json:"id"`
	Name         string         `json:"name"`
	RootPath     string         `json:"root_path"`
	Kind         string         `json:"kind"`
	Mode         string         `json:"mode"`
	TargetFormat *string        `json:"target_format"`
	LastScanAt   *string        `json:"last_scan_at"`
	SeriesCount  int            `json:"series_count"`
	BookCount    int            `json:"book_count"`
	Scan         library.Status `json:"scan"`
}

const librarySelect = `
	SELECT l.id, l.name, l.root_path, l.kind, l.mode, l.target_format, l.last_scan_at,
	       (SELECT COUNT(*) FROM series s WHERE s.library_id = l.id),
	       (SELECT COUNT(*) FROM books b WHERE b.library_id = l.id)
	FROM libraries l`

func (a *libraryAPI) scanLibrary(row interface{ Scan(...any) error }) (libraryJSON, error) {
	var l libraryJSON
	err := row.Scan(&l.ID, &l.Name, &l.RootPath, &l.Kind, &l.Mode, &l.TargetFormat, &l.LastScanAt,
		&l.SeriesCount, &l.BookCount)
	if err == nil {
		l.Scan = a.scans.Status(l.ID)
	}
	return l, err
}

func (a *libraryAPI) listLibraries(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.QueryContext(r.Context(), librarySelect+` ORDER BY l.name COLLATE NOCASE`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []libraryJSON{}
	for rows.Next() {
		l, err := a.scanLibrary(rows)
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
	l, err := a.scanLibrary(a.db.QueryRowContext(r.Context(), librarySelect+` WHERE l.id = ?`, id))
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
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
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
	l, err := a.scanLibrary(a.db.QueryRowContext(r.Context(), librarySelect+` WHERE l.id = ?`, id))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, l)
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
	}
	for _, s := range seriesIDs {
		os.Remove(library.SeriesCoverPath(a.dataDir, s))
	}
	_, _ = a.db.ExecContext(r.Context(), `
		DELETE FROM authors
		WHERE NOT EXISTS (SELECT 1 FROM book_authors ba WHERE ba.author_id = authors.id)
		  AND NOT EXISTS (SELECT 1 FROM series s WHERE s.author_id = authors.id)`)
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
	limit, offset := paging(r)
	rows, err := a.db.QueryContext(r.Context(), seriesSelect+`
		WHERE s.library_id = ?
		ORDER BY COALESCE(s.sort_title, s.title) COLLATE NOCASE, s.id
		LIMIT ? OFFSET ?`, id, limit, offset)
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
	_ = a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM series WHERE library_id = ?`, id).Scan(&total)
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
	Path        string       `json:"path"`
	ScanError   *string      `json:"scan_error,omitempty"`
	CoverURL    string       `json:"cover_url"`
	Authors     []authorJSON `json:"authors"`
}

type authorJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

const bookSelect = `
	SELECT id, library_id, series_id, title, number, format, page_count, size_bytes, year, release_date,
	       publisher, language, isbn, summary, path, scan_error
	FROM books`

func scanBook(row interface{ Scan(...any) error }) (bookJSON, error) {
	var b bookJSON
	err := row.Scan(&b.ID, &b.LibraryID, &b.SeriesID, &b.Title, &b.Number, &b.Format, &b.PageCount,
		&b.SizeBytes, &b.Year, &b.ReleaseDate, &b.Publisher, &b.Language, &b.ISBN, &b.Summary, &b.Path,
		&b.ScanError)
	b.CoverURL = fmt.Sprintf("/api/v1/books/%d/cover", b.ID)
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
	s, err := scanSeries(a.db.QueryRowContext(r.Context(), seriesSelect+` WHERE s.id = ?`, id))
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

	rows, err := a.db.QueryContext(r.Context(), bookSelect+`
		WHERE series_id = ? ORDER BY number IS NULL, number, title COLLATE NOCASE`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	books := []bookJSON{}
	for rows.Next() {
		b, err := scanBook(rows)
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
	writeJSON(w, http.StatusOK, map[string]any{"series": s, "books": books})
}

func (a *libraryAPI) getBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	b, err := scanBook(a.db.QueryRowContext(r.Context(), bookSelect+` WHERE id = ?`, id))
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
	serveCover(w, r, library.BookCoverPath(a.dataDir, id))
}

// seriesCover serves cover.jpg from the series folder if there is one, else the cover of the
// first volume that has one.
func (a *libraryAPI) seriesCover(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p := library.SeriesCoverPath(a.dataDir, id)
	if _, err := os.Stat(p); err != nil {
		var bookID int64
		err := a.db.QueryRowContext(r.Context(), `
			SELECT id FROM books WHERE series_id = ? AND has_cover = 1
			ORDER BY number IS NULL, number, title COLLATE NOCASE LIMIT 1`, id).Scan(&bookID)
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

func serverError(w http.ResponseWriter, err error) {
	writeError(w, http.StatusInternalServerError, err.Error())
}
