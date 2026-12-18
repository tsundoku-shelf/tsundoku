package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/dictionary"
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
	admin.Put("/dictionaries/settings", a.settings)
	admin.Post("/dictionaries/{lang}/install", a.install)
	admin.Post("/dictionaries/{lang}/cancel", a.cancel)
	admin.Delete("/dictionaries/{lang}", a.remove)
}

// A request that runs into its deadline is answered with 504 instead of waiting forever.
const (
	lookupTimeout = 15 * time.Second
	hintsTimeout  = 60 * time.Second
)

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
	case errors.Is(err, context.DeadlineExceeded):
		writeErrorCode(w, http.StatusGatewayTimeout, "timeout", "the dictionary took too long to answer")
	case errors.Is(err, context.Canceled):
		// The client went away (the reader left the section): nobody reads the answer, nothing to log.
		writeErrorCode(w, 499, "canceled", "the request was canceled")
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
	// offset: the position of the word in the sentence in characters (code points); optional.
	offset := -1
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 2000 {
			writeError(w, http.StatusBadRequest, "offset must be a position in the sentence")
			return
		}
		offset = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), lookupTimeout)
	defer cancel()
	res, err := a.svc.LookupTargetAt(ctx, q.Get("lang"), q.Get("target"), word, sentence, offset)
	if err != nil {
		dictionaryError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	writeJSON(w, http.StatusOK, res)
}

// hints answers which words get a short explanation. The request is either
//
//	{"lang": "de", "level": 2, "sentences": [["Oh", ",", "ich", "weiß"], ...]}
//
// the sentences of a text, each as its tokens in order (words and punctuation marks, no whitespace; at
// most 20000 tokens in all), answered with {"hints": [[sentence, token, hint], ...]} by position, or
// the older bag of words {"lang": "de", "level": 2, "words": ["Obdach"]} (at most 2000), answered with
// {"hints": {"Obdach": "Unterkunft"}}. The body is limited to 1 MiB.
func (a *dictionaryAPI) hints(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), hintsTimeout)
	defer cancel()
	var req struct {
		Lang      string     `json:"lang"`
		Words     []string   `json:"words"`
		Sentences [][]string `json:"sentences"`
		Level     int        `json:"level"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.Level < 1 || req.Level > len(dictionary.HintLevels) {
		writeError(w, http.StatusBadRequest, "level must be 1 to 5")
		return
	}
	if req.Sentences != nil {
		n := 0
		for _, s := range req.Sentences {
			n += len(s)
		}
		if n > dictionary.MaxHintTokens {
			writeError(w, http.StatusBadRequest, "too many tokens (at most 20000)")
			return
		}
		hints, err := a.svc.HintsInContext(ctx, req.Lang, req.Sentences, req.Level)
		if err != nil {
			dictionaryError(w, err)
			return
		}
		out := make([][3]any, len(hints))
		for i, h := range hints {
			out[i] = [3]any{h.Sentence, h.Token, h.Hint}
		}
		writeJSON(w, http.StatusOK, map[string]any{"hints": out})
		return
	}
	if len(req.Words) > dictionary.MaxHintWords {
		writeError(w, http.StatusBadRequest, "too many words (at most 2000)")
		return
	}
	hints, err := a.svc.Hints(ctx, req.Lang, req.Words, req.Level)
	if err != nil {
		dictionaryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hints": hints})
}

func (a *dictionaryAPI) list(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"dictionaries": a.svc.List(), "auto_update": a.svc.AutoUpdate()})
}

// settings stores {"auto_update": bool}: whether outdated dictionaries are reinstalled automatically.
func (a *dictionaryAPI) settings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AutoUpdate *bool `json:"auto_update"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil || req.AutoUpdate == nil {
		writeError(w, http.StatusBadRequest, "auto_update is required")
		return
	}
	if err := a.svc.SetAutoUpdate(*req.AutoUpdate); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"auto_update": a.svc.AutoUpdate()})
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
