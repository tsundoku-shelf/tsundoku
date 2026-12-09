package server

import (
	"encoding/json"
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
	r.Post("/dictionary/hints", a.hints)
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
	case errors.Is(err, dictionary.ErrNoHints):
		writeErrorCode(w, http.StatusConflict, "hints_unavailable", "reinstall the dictionary to get word hints")
	case errors.Is(err, dictionary.ErrTargetNotInstalled):
		writeErrorCode(w, http.StatusNotFound, "target_not_installed", "the dictionary of the target language is not installed")
	case errors.Is(err, dictionary.ErrNoTranslations):
		writeErrorCode(w, http.StatusConflict, "translations_unavailable", "reinstall the dictionary of the target language to get translations")
	case errors.Is(err, dictionary.ErrSameLanguage):
		writeErrorCode(w, http.StatusBadRequest, "same_language", "the target language is the language of the word")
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
	res, err := a.svc.LookupTarget(r.Context(), q.Get("lang"), q.Get("target"), word, sentence)
	if err != nil {
		dictionaryError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	writeJSON(w, http.StatusOK, res)
}

// hints answers which of the words of a book section get a short explanation. The body is limited to
// 256 KiB (up to 2000 words).
func (a *dictionaryAPI) hints(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Lang  string   `json:"lang"`
		Words []string `json:"words"`
		Level int      `json:"level"`
		// Mode is "explain" (default) or "translate"; Target is the language of the translations.
		Mode   string `json:"mode"`
		Target string `json:"target"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.Level < 1 || req.Level > len(dictionary.HintLevels) {
		writeError(w, http.StatusBadRequest, "level must be 1 to 5")
		return
	}
	if len(req.Words) > dictionary.MaxHintWords {
		writeError(w, http.StatusBadRequest, "too many words (at most 2000)")
		return
	}
	var hints map[string]string
	var err error
	switch req.Mode {
	case "", "explain":
		hints, err = a.svc.Hints(r.Context(), req.Lang, req.Words, req.Level)
	case "translate":
		hints, err = a.svc.TranslationHints(r.Context(), req.Lang, req.Target, req.Words, req.Level)
	default:
		writeError(w, http.StatusBadRequest, "mode must be explain or translate")
		return
	}
	if err != nil {
		dictionaryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hints": hints})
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
