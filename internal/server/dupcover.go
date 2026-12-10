package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// dupCoverAPI shows and cleans up duplicate covers inside files (librarians and admins; a librarian only
// reaches the libraries assigned to them). Removing is never automatic and only works in managed
// libraries; the conversion service refuses the rest.
type dupCoverAPI struct {
	db   *sql.DB
	svc  *convert.Service
	conv *conversionsAPI
	libs *libraryAPI
}

// duplicateSummary is what the library list says about duplicate covers.
type duplicateSummary struct {
	convert.DupCounts
	Status convert.DupStatus `json:"status"`
}

func (a *libraryAPI) fillDuplicates(ctx context.Context, u *auth.User, libs []libraryJSON) error {
	if a.convert == nil || !u.Role.AtLeast(auth.RoleLibrarian) || len(libs) == 0 {
		return nil
	}
	counts, err := a.convert.DuplicateCounts(ctx)
	if err != nil {
		return err
	}
	for i := range libs {
		libs[i].DuplicateCovers = &duplicateSummary{DupCounts: counts[libs[i].ID], Status: a.convert.DupStatus(libs[i].ID)}
	}
	return nil
}

func (a *dupCoverAPI) routes(r chi.Router) {
	lib := r.With(requireRole(auth.RoleLibrarian))
	lib.Get("/libraries/{id}/duplicate-covers", a.list)
	lib.Post("/libraries/{id}/duplicate-covers/check", a.check)
	lib.Post("/libraries/{id}/duplicate-covers/remove", a.removeAll)
	lib.Get("/books/{id}/duplicate-cover", a.get)
	lib.Post("/books/{id}/duplicate-cover/remove", a.remove)
	lib.Get("/books/{id}/duplicate-cover/{n}/image", a.image)
}

func dupError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, convert.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, convert.ErrReadOnly), errors.Is(err, convert.ErrNotRewritten), errors.Is(err, convert.ErrBadKeep):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, convert.ErrNoDuplicate), errors.Is(err, convert.ErrDupChanged),
		errors.Is(err, convert.ErrDupRunning), errors.Is(err, convert.ErrActive):
		writeError(w, http.StatusConflict, err.Error())
	default:
		serverError(w, err)
	}
}

type dupBookJSON struct {
	convert.DupBook
	CoverURL string `json:"cover_url"`
}

func (a *dupCoverAPI) list(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.libs.canSeeLibrary(w, r, id) {
		return
	}
	books, err := a.svc.DuplicateCovers(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	counts, err := a.svc.DuplicateCounts(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	items := make([]dupBookJSON, len(books))
	for i, b := range books {
		items[i] = dupBookJSON{DupBook: b}
		if b.HasCover {
			items[i].CoverURL = fmt.Sprintf("/api/v1/books/%d/cover", b.BookID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "counts": counts[id], "status": a.svc.DupStatus(id)})
}

func (a *dupCoverAPI) check(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.libs.canSeeLibrary(w, r, id) {
		return
	}
	if err := a.svc.StartDuplicateCheck(id, r.URL.Query().Get("all") == "1"); err != nil {
		dupError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, a.svc.DupStatus(id))
}

// removeAll removes the certain cases (same picture) of a library in the background.
func (a *dupCoverAPI) removeAll(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.libs.canSeeLibrary(w, r, id) {
		return
	}
	if err := a.svc.StartRemoveSame(r.Context(), id); err != nil {
		dupError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, a.svc.DupStatus(id))
}

func (a *dupCoverAPI) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.conv.canSeeBook(w, r, id) {
		return
	}
	d, libID, _, err := a.svc.DuplicateCover(r.Context(), id)
	if err != nil {
		dupError(w, err)
		return
	}
	var managed bool
	_ = a.db.QueryRowContext(r.Context(), `SELECT mode = 'managed' FROM libraries WHERE id = ?`, libID).Scan(&managed)
	writeJSON(w, http.StatusOK, map[string]any{"finding": d, "managed": managed})
}

func (a *dupCoverAPI) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.conv.canSeeBook(w, r, id) {
		return
	}
	var in struct {
		Keep *int `json:"keep"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	keep := -1
	if in.Keep != nil {
		if *in.Keep < 0 {
			writeError(w, http.StatusBadRequest, "invalid keep")
			return
		}
		keep = *in.Keep
	}
	j, err := a.svc.RemoveDuplicateCover(r.Context(), id, keep)
	if err != nil {
		dupError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jobView(currentUser(r), j))
}

// image serves a candidate of the finding as a small JPEG, read from the file.
func (a *dupCoverAPI) image(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !a.conv.canSeeBook(w, r, id) {
		return
	}
	n, err := strconv.Atoi(chi.URLParam(r, "n"))
	if err != nil || n < 0 {
		writeError(w, http.StatusBadRequest, "invalid image")
		return
	}
	d, _, path, err := a.svc.DuplicateCover(r.Context(), id)
	if err != nil {
		dupError(w, err)
		return
	}
	if d == nil || n >= len(d.Pages) {
		writeError(w, http.StatusNotFound, "no such image")
		return
	}
	data, err := media.ReadDupImage(path, media.DetectFormat(path), d.Pages[n].Name)
	if err == nil {
		data, err = media.ThumbnailAt(data, 360)
	}
	if err != nil {
		writeError(w, http.StatusNotFound, "the picture cannot be read")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(data)
}
