package server

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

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

// visibleSeriesLibrary returns the path's series and its library, or answers 404 if the user cannot see it.
func (a *libraryAPI) visibleSeriesLibrary(w http.ResponseWriter, r *http.Request) (seriesID, libID int64, ok bool) {
	seriesID, ok = pathID(w, r)
	if !ok {
		return 0, 0, false
	}
	sv, sargs := seriesVisible(currentUser(r))
	err := a.db.QueryRowContext(r.Context(), `SELECT s.library_id FROM series s WHERE s.id = ? AND `+sv,
		append([]any{seriesID}, sargs...)...).Scan(&libID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "series not found")
		return 0, 0, false
	}
	if err != nil {
		serverError(w, err)
		return 0, 0, false
	}
	return seriesID, libID, true
}

// startSeriesScan checks the folders of one series for new files. Asking again while it runs changes nothing.
func (a *libraryAPI) startSeriesScan(w http.ResponseWriter, r *http.Request) {
	id, libID, ok := a.visibleSeriesLibrary(w, r)
	if !ok {
		return
	}
	switch err := a.scans.StartSeries(libID, id); {
	case errors.Is(err, library.ErrLibraryNotFound), errors.Is(err, library.ErrSeriesNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil && !errors.Is(err, library.ErrScanRunning):
		serverError(w, err)
	default:
		writeJSON(w, http.StatusAccepted, a.scans.SeriesStatus(id))
	}
}

func (a *libraryAPI) seriesScanStatus(w http.ResponseWriter, r *http.Request) {
	id, _, ok := a.visibleSeriesLibrary(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, a.scans.SeriesStatus(id))
}
