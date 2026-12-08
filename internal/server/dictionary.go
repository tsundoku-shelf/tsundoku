package server

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Jeansy91/tsundoku/internal/auth"
	"github.com/Jeansy91/tsundoku/internal/dictionary"
)

// dictionaryAPI serves the offline dictionaries of the reader. Everybody who is signed in may look
// words up and see which languages are installed; installing and removing is for admins.
type dictionaryAPI struct {
	svc *dictionary.Service
}

func (a *dictionaryAPI) routes(r chi.Router) {
	r.Get("/dictionary/lookup", a.lookup)
	r.Get("/dictionaries", a.list)
	admin := r.With(requireRole(auth.RoleAdmin))
	admin.Post("/dictionaries/{lang}/install", a.install)
	admin.Post("/dictionaries/{lang}/cancel", a.cancel)
	admin.Delete("/dictionaries/{lang}", a.remove)
}

func dictionaryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, dictionary.ErrUnsupported):
		writeErrorCode(w, http.StatusBadRequest, "unsupported_language", "unsupported dictionary language")
	case errors.Is(err, dictionary.ErrNotInstalled):
		writeErrorCode(w, http.StatusNotFound, "not_installed", "the dictionary for this language is not installed")
	case errors.Is(err, dictionary.ErrBusy):
		writeErrorCode(w, http.StatusConflict, "busy", "the dictionary is being installed")
	case errors.Is(err, dictionary.ErrNotRunning):
		writeErrorCode(w, http.StatusConflict, "not_running", "no installation is running")
	default:
		serverError(w, err)
	}
}

func (a *dictionaryAPI) lookup(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	word := q.Get("word")
	if word == "" || len(word) > 200 {
		writeError(w, http.StatusBadRequest, "word is required (at most 200 bytes)")
		return
	}
	sentence := q.Get("sentence")
	if len(sentence) > 2000 {
		sentence = sentence[:2000]
	}
	res, err := a.svc.Lookup(r.Context(), q.Get("lang"), word, sentence)
	if err != nil {
		dictionaryError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	writeJSON(w, http.StatusOK, res)
}

func (a *dictionaryAPI) list(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"dictionaries": a.svc.List()})
}

func (a *dictionaryAPI) status(w http.ResponseWriter, lang string, code int) {
	st, err := a.svc.Status(lang)
	if err != nil {
		dictionaryError(w, err)
		return
	}
	writeJSON(w, code, st)
}

func (a *dictionaryAPI) install(w http.ResponseWriter, r *http.Request) {
	lang := chi.URLParam(r, "lang")
	if err := a.svc.Install(lang); err != nil {
		dictionaryError(w, err)
		return
	}
	a.status(w, lang, http.StatusAccepted)
}

func (a *dictionaryAPI) cancel(w http.ResponseWriter, r *http.Request) {
	lang := chi.URLParam(r, "lang")
	if err := a.svc.Cancel(lang); err != nil {
		dictionaryError(w, err)
		return
	}
	a.status(w, lang, http.StatusAccepted)
}

func (a *dictionaryAPI) remove(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.Delete(chi.URLParam(r, "lang")); err != nil {
		dictionaryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
