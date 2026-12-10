package server

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/convert"
)

// conversionsAPI queues and lists format conversions (librarians and admins). Like everything else it
// only reaches the libraries the signed-in user may see. The conversion service itself refuses
// libraries that are read-only.
type conversionsAPI struct {
	db   *sql.DB
	svc  *convert.Service
	libs *libraryAPI
}

func (a *conversionsAPI) routes(r chi.Router) {
	lib := r.With(requireRole(auth.RoleLibrarian))
	lib.Post("/books/{id}/convert", a.convertBook)
	lib.Get("/books/{id}/conversion", a.bookFile)
	lib.Get("/conversions", a.list)
	lib.Post("/conversions/retry-failed", a.retryFailed)
	lib.Post("/conversions/{id}/retry", a.retry)
	lib.Post("/conversions/{id}/restore", a.restore)
}

// jobForUser hides server paths from everyone but admins.
func jobForUser(u *auth.User, j *convert.Job) *convert.Job {
	if j != nil && !u.IsAdmin() {
		c := *j
		c.SourcePath, c.BackupPath, c.OutputPath = "", "", ""
		return &c
	}
	return j
}

func conversionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, convert.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, convert.ErrReadOnly), errors.Is(err, convert.ErrNotNeeded):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, convert.ErrActive), errors.Is(err, convert.ErrNotRetry), errors.Is(err, convert.ErrNoBackup),
		errors.Is(err, convert.ErrNotRestored), errors.Is(err, convert.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	default:
		serverError(w, err)
	}
}

// canSeeBook answers 404 and returns false if the book does not exist for the user.
func (a *conversionsAPI) canSeeBook(w http.ResponseWriter, r *http.Request, id int64) bool {
	cond, args := bookVisible(currentUser(r))
	var n int
	err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM books b WHERE b.id = ? AND (`+cond+`)`,
		append([]any{id}, args...)...).Scan(&n)
	if err != nil {
		serverError(w, err)
		return false
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "book not found")
		return false
	}
	return true
}

// canSeeJob loads a job and answers 404 if its library is not visible to the user.
func (a *conversionsAPI) canSeeJob(w http.ResponseWriter, r *http.Request, id int64) bool {
	j, err := a.svc.Get(r.Context(), id)
	if err != nil {
		conversionError(w, err)
		return false
	}
	return a.libs.canSeeLibrary(w, r, j.LibraryID)
}

func (a *conversionsAPI) convertBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.canSeeBook(w, r, id) {
		return
	}
	j, err := a.svc.EnqueueBook(r.Context(), id)
	if err != nil {
		conversionError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, jobView(currentUser(r), j))
}

// jobJSON is a job as the API shows it: with the cover of its book as a URL.
type jobJSON struct {
	*convert.Job
	CoverURL string `json:"cover_url"`
}

func jobView(u *auth.User, j *convert.Job) jobJSON {
	j = jobForUser(u, j)
	v := jobJSON{Job: j}
	if j.BookID != nil && j.HasCover {
		v.CoverURL = fmt.Sprintf("/api/v1/books/%d/cover", *j.BookID)
	}
	return v
}

// listFilter reads the library filter and the visibility of the caller; ok is false after an answer.
func listFilter(w http.ResponseWriter, r *http.Request) (convert.ListFilter, bool) {
	u := currentUser(r)
	q := r.URL.Query()
	var f convert.ListFilter
	var err error
	if v := q.Get("library"); v != "" {
		if f.LibraryID, err = strconv.ParseInt(v, 10, 64); err != nil || f.LibraryID <= 0 {
			writeError(w, http.StatusBadRequest, "invalid library")
			return f, false
		}
	}
	f.Visible, f.VisibleArgs = libraryVisible(u, "c.library_id")
	return f, true
}

func (a *conversionsAPI) list(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	q := r.URL.Query()
	f, ok := listFilter(w, r)
	if !ok {
		return
	}
	if v := q.Get("status"); v != "" {
		for _, st := range strings.Split(v, ",") {
			if !convert.ValidStatus(st) {
				writeError(w, http.StatusBadRequest, "status must be queued, running, done, failed or restored, or several of them separated by commas")
				return
			}
			f.Statuses = append(f.Statuses, st)
		}
	}
	var err error
	if v := q.Get("limit"); v != "" {
		if f.Limit, err = strconv.Atoi(v); err != nil || f.Limit <= 0 {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
	}
	if v := q.Get("cursor"); v != "" {
		if f.Cursor, err = strconv.ParseInt(v, 10, 64); err != nil || !convert.ValidCursor(f.Cursor) {
			writeError(w, http.StatusBadRequest, "invalid cursor")
			return
		}
	}
	jobs, next, err := a.svc.List(r.Context(), f)
	if err != nil {
		serverError(w, err)
		return
	}
	counts, err := a.svc.Counts(r.Context(), f)
	if err != nil {
		serverError(w, err)
		return
	}
	items := make([]jobJSON, len(jobs))
	for i, j := range jobs {
		items[i] = jobView(u, j)
	}
	var cursor *int64
	if next != 0 {
		cursor = &next
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": cursor, "counts": counts})
}

// retryFailed retries every failed job the caller can see (optionally of one library).
func (a *conversionsAPI) retryFailed(w http.ResponseWriter, r *http.Request) {
	f, ok := listFilter(w, r)
	if !ok {
		return
	}
	retried, skipped, err := a.svc.RetryFailed(r.Context(), f)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"count": retried, "skipped": skipped})
}

// bookFile (GET /books/{id}/conversion; .../file is the download) tells the edit sheet about the file of a volume and its latest conversion.
func (a *conversionsAPI) bookFile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.canSeeBook(w, r, id) {
		return
	}
	info, err := a.svc.BookFileInfo(r.Context(), id)
	if err != nil {
		conversionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (a *conversionsAPI) retry(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.canSeeJob(w, r, id) {
		return
	}
	j, err := a.svc.Retry(r.Context(), id)
	if err != nil {
		conversionError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, jobView(currentUser(r), j))
}

func (a *conversionsAPI) restore(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.canSeeJob(w, r, id) {
		return
	}
	j, err := a.svc.Restore(r.Context(), id)
	if err != nil {
		conversionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jobView(currentUser(r), j))
}
