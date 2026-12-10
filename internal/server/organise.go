package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/organise"
)

// organiseAPI previews and applies the organisation of managed libraries (librarians and admins; a
// librarian only reaches the libraries assigned to them) and previews naming templates for the
// library settings (admins).
type organiseAPI struct {
	svc  *organise.Service
	libs *libraryAPI
}

func (a *organiseAPI) routes(r chi.Router) {
	lib := r.With(requireRole(auth.RoleLibrarian))
	lib.Get("/libraries/{id}/organise", a.plan)
	lib.Post("/libraries/{id}/organise", a.start)
	lib.Delete("/libraries/{id}/organise", a.cancel)
	lib.Get("/libraries/{id}/organise/status", a.status)
	r.With(requireRole(auth.RoleAdmin)).Post("/libraries/{id}/naming/preview", a.preview)
}

func organiseError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, organise.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, organise.ErrReadOnly):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, organise.ErrRunning):
		writeError(w, http.StatusConflict, err.Error())
	default:
		serverError(w, err)
	}
}

// libraryID reads the id and answers 404 if the user cannot see the library.
func (a *organiseAPI) libraryID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := pathID(w, r)
	if !ok || !a.libs.canSeeLibrary(w, r, id) {
		return 0, false
	}
	return id, true
}

const (
	defaultOrganiseLimit = 100
	maxOrganiseLimit     = 500
)

func (a *organiseAPI) plan(w http.ResponseWriter, r *http.Request) {
	id, ok := a.libraryID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	filter := q.Get("filter")
	switch filter {
	case "", "all", "rename", "convert", "conflict":
	default:
		writeError(w, http.StatusBadRequest, "filter must be all, rename, convert or conflict")
		return
	}
	limit, cursor := defaultOrganiseLimit, 0
	var err error
	if v := q.Get("limit"); v != "" {
		if limit, err = strconv.Atoi(v); err != nil || limit <= 0 {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = min(limit, maxOrganiseLimit)
	}
	if v := q.Get("cursor"); v != "" {
		if cursor, err = strconv.Atoi(v); err != nil || cursor < 0 {
			writeError(w, http.StatusBadRequest, "invalid cursor")
			return
		}
	}
	p, err := a.svc.Plan(r.Context(), id)
	if err != nil {
		organiseError(w, err)
		return
	}
	items := p.Filter(filter)
	cursor = min(cursor, len(items))
	end := min(cursor+limit, len(items))
	page := items[cursor:end]
	if page == nil {
		page = []organise.Item{}
	}
	var next *int
	if end < len(items) {
		next = &end
	}
	writeJSON(w, http.StatusOK, map[string]any{"counts": p.Counts, "items": page, "next_cursor": next})
}

func (a *organiseAPI) start(w http.ResponseWriter, r *http.Request) {
	id, ok := a.libraryID(w, r)
	if !ok {
		return
	}
	st, err := a.svc.Start(r.Context(), id)
	if err != nil {
		organiseError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, st)
}

func (a *organiseAPI) status(w http.ResponseWriter, r *http.Request) {
	id, ok := a.libraryID(w, r)
	if !ok {
		return
	}
	st, err := a.svc.Progress(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *organiseAPI) cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := a.libraryID(w, r)
	if !ok {
		return
	}
	if !a.svc.Cancel(id) {
		writeError(w, http.StatusConflict, "nothing is being organised")
		return
	}
	writeJSON(w, http.StatusAccepted, a.svc.Status(id))
}

func (a *organiseAPI) preview(w http.ResponseWriter, r *http.Request) {
	id, ok := a.libraryID(w, r)
	if !ok {
		return
	}
	var in struct {
		With    string `json:"naming_template"`
		Without string `json:"naming_template_noseries"`
		Author  string `json:"naming_author"` // "" = as saved
	}
	if !decode(w, r, &in) {
		return
	}
	if !library.ValidAuthorOrder(in.Author) {
		writeError(w, http.StatusBadRequest, "naming_author must be natural or sorted")
		return
	}
	res, err := a.svc.Preview(r.Context(), id, in.With, in.Without, in.Author)
	if err != nil {
		organiseError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
