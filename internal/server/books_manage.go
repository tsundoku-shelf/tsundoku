package server

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// bookManageAPI changes single books by hand: series membership and deleting. Librarians and admins
// only, for the books they may see (404 for the rest).
type bookManageAPI struct {
	db   *sql.DB
	svc  *library.BookService
	meta *metadata.Service
}

func (a *bookManageAPI) routes(r chi.Router) {
	lib := r.With(requireRole(auth.RoleLibrarian))
	lib.Get("/libraries/{id}/series-picker", a.seriesPicker)
	lib.Put("/books/{id}/series", a.putSeries)
	lib.Delete("/books/{id}", a.deleteBook)
}

// canSeeBook answers 404 and returns false if the book does not exist for the user.
func (a *bookManageAPI) canSeeBook(w http.ResponseWriter, r *http.Request, id int64) bool {
	cond, args := bookVisible(currentUser(r))
	var n int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM books b WHERE b.id = ? AND `+cond, append([]any{id}, args...)...).Scan(&n); err != nil {
		serverError(w, err)
		return false
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "book not found")
		return false
	}
	return true
}

type pickerSeries struct {
	ID        int64   `json:"id"`
	Title     string  `json:"title"`
	BookCount int     `json:"book_count"`
	Author    *string `json:"author"`
	// NextNumber is the number to suggest for a new volume: the highest whole number in use plus one.
	NextNumber int `json:"next_number"`
}

// seriesPicker lists series of a library by title for the "add to series" sheet: GET
// /libraries/{id}/series-picker?q=&limit=. Matching is by words of the title, case and accents aside.
func (a *bookManageAPI) seriesPicker(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var n int
	lv, largs := libraryVisible(currentUser(r), "id")
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM libraries WHERE id = ? AND `+lv, append([]any{id}, largs...)...).Scan(&n); err != nil {
		serverError(w, err)
		return
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	limit := limitParam(r, 30)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	sv, sargs := seriesVisible(currentUser(r))
	where := `s.library_id = ? AND ` + sv
	args := append([]any{id}, sargs...)
	for _, word := range strings.Fields(q) {
		where += ` AND (s.title LIKE ? ESCAPE '\' OR s.original_title LIKE ? ESCAPE '\')`
		like := "%" + likeEscaper.Replace(word) + "%"
		args = append(args, like, like)
	}
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT s.id, s.title, a.name,
		       (SELECT COUNT(*) FROM books b WHERE b.series_id = s.id),
		       (SELECT COALESCE(CAST(MAX(b.number) AS INTEGER), 0) + 1 FROM books b WHERE b.series_id = s.id)
		FROM series s LEFT JOIN authors a ON a.id = s.author_id
		WHERE `+where+`
		ORDER BY COALESCE(s.sort_title, s.title) COLLATE NOCASE, s.id LIMIT ?`, append(args, limit)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []pickerSeries{}
	for rows.Next() {
		var s pickerSeries
		if err := rows.Scan(&s.ID, &s.Title, &s.Author, &s.BookCount, &s.NextNumber); err != nil {
			serverError(w, err)
			return
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

type putSeriesBody struct {
	// SeriesID joins an existing series of the book's library; NewTitle makes (or finds) one by name. Neither
	// takes the book out of its series.
	SeriesID *int64   `json:"series_id"`
	NewTitle string   `json:"new_title"`
	Number   *float64 `json:"number"`
}

// putSeries sets the series and the number of a book. The result is kept by scans and is written into
// the file in managed libraries like any other metadata edit.
func (a *bookManageAPI) putSeries(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeBook(w, r, id) {
		return
	}
	var in putSeriesBody
	if !decode(w, r, &in) {
		return
	}
	if in.Number != nil && (math.IsNaN(*in.Number) || math.IsInf(*in.Number, 0)) {
		writeInvalid(w, &metadata.InvalidError{Msg: "number is not valid", Field: "number"})
		return
	}
	if in.SeriesID != nil {
		// A series the user may not see does not exist for them.
		sv, sargs := seriesVisible(currentUser(r))
		var n int
		if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM series s WHERE s.id = ? AND `+sv, append([]any{*in.SeriesID}, sargs...)...).Scan(&n); err != nil {
			serverError(w, err)
			return
		}
		if n == 0 {
			writeError(w, http.StatusNotFound, "series not found")
			return
		}
	}
	res, err := a.svc.SetSeries(r.Context(), id, library.SeriesChange{SeriesID: in.SeriesID, NewTitle: in.NewTitle, Number: in.Number})
	switch {
	case errors.Is(err, library.ErrBookNotFound):
		writeError(w, http.StatusNotFound, "book not found")
		return
	case errors.Is(err, library.ErrSeriesNotFound):
		writeError(w, http.StatusNotFound, "series not found")
		return
	case errors.Is(err, library.ErrInvalid):
		field := "series"
		if in.Number != nil && strings.Contains(err.Error(), "number") {
			field = "number"
		}
		writeInvalid(w, &metadata.InvalidError{Msg: strings.TrimPrefix(err.Error(), "invalid input: "), Field: field})
		return
	case err != nil:
		serverError(w, err)
		return
	}
	// Managed libraries get the series and number into the file after the usual delay.
	if a.meta != nil {
		if err := a.meta.QueueWriteback(r.Context(), metadata.Target{Type: metadata.TargetBook, ID: id}); err != nil {
			slog.Warn("queue write-back after a series change", "book", id, "err", err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"book_id": res.BookID, "library_id": res.LibraryID, "series_id": res.SeriesID,
		"series_title": nullIf(res.SeriesID != nil, res.Title), "number": res.Number,
		"old_series_id": nullIf(res.OldSeriesID != 0 && !res.OldRemoved, res.OldSeriesID),
	})
}

func nullIf(ok bool, v any) any {
	if !ok {
		return nil
	}
	return v
}

// deleteBook deletes a book. Managed libraries: the file goes to the trash in the data folder (or is
// removed, if the library keeps no originals). Read-only libraries: the file stays, the book is hidden
// from the library for good.
func (a *bookManageAPI) deleteBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeBook(w, r, id) {
		return
	}
	res, err := a.svc.Delete(r.Context(), id)
	switch {
	case errors.Is(err, library.ErrBookNotFound):
		writeError(w, http.StatusNotFound, "book not found")
		return
	case errors.Is(err, library.ErrFileOutside):
		writeError(w, http.StatusConflict, "the file is not inside a folder of its library, so it is left alone")
		return
	case err != nil:
		serverError(w, fmt.Errorf("delete book %d: %w", id, err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"book_id": res.BookID, "library_id": res.LibraryID, "title": res.Title,
		"series_id": nullIf(res.SeriesID != 0 && !res.SeriesRemoved, res.SeriesID), "file": res.File,
	})
}
