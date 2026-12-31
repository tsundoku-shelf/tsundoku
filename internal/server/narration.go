package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/narration"
	"github.com/tsundoku-shelf/tsundoku/internal/speech"
)

const (
	maxNarrationBody      = 16 << 20
	maxNarrationSentences = 100_000
)

// narrationAPI makes and serves books read aloud ahead of time.
type narrationAPI struct {
	svc    *narration.Service
	reader *readerAPI
}

func (a *narrationAPI) routes(r chi.Router) {
	r.Get("/books/{id}/narration", a.get)
	r.Get("/books/{id}/narration/index", a.index)
	r.Get("/books/{id}/narration/audio", a.audio)
	r.Group(func(r chi.Router) {
		r.Use(requireRole(auth.RoleLibrarian))
		r.Post("/books/{id}/narration", a.create)
		r.Post("/books/{id}/narration/stop", a.stop)
		r.Delete("/books/{id}/narration", a.delete)
	})
}

// answer writes the state of the narration of a book.
func (a *narrationAPI) answer(w http.ResponseWriter, r *http.Request, status int, bookID int64) {
	n, err := a.svc.Get(r.Context(), bookID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, status, map[string]any{
		"narration":  n,
		"can_manage": a.svc.Configured() && currentUser(r).Role.AtLeast(auth.RoleLibrarian),
	})
}

func (a *narrationAPI) get(w http.ResponseWriter, r *http.Request) {
	if b, ok := a.reader.lookupBook(w, r); ok {
		a.answer(w, r, http.StatusOK, b.id)
	}
}

func (a *narrationAPI) create(w http.ResponseWriter, r *http.Request) {
	b, ok := a.reader.lookupBook(w, r)
	if !ok {
		return
	}
	if !a.svc.Configured() {
		writeErrorCode(w, http.StatusServiceUnavailable, "speech_off", "no voice service is configured")
		return
	}
	if b.format != media.EPUB && b.format != media.MOBI && b.format != media.AZW3 {
		writeError(w, http.StatusBadRequest, "this book cannot be read aloud")
		return
	}
	var req struct {
		Voice     string               `json:"voice"`
		Lang      string               `json:"lang"`
		Sentences []narration.Sentence `json:"sentences"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxNarrationBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	switch {
	case !languageTag.MatchString(req.Lang):
		writeError(w, http.StatusBadRequest, "invalid language")
		return
	case len(req.Sentences) == 0:
		writeError(w, http.StatusBadRequest, "no sentences")
		return
	case len(req.Sentences) > maxNarrationSentences:
		writeError(w, http.StatusRequestEntityTooLarge, "too many sentences")
		return
	}
	for _, s := range req.Sentences {
		text := narration.Trim(s.Text)
		if n := utf8.RuneCountInString(text); n == 0 || n > maxSpeechText || !languageTag.MatchString(s.Lang) {
			writeError(w, http.StatusBadRequest, "invalid sentence")
			return
		}
	}
	err := a.svc.Create(r.Context(), b.id, req.Voice, req.Lang, req.Sentences)
	switch {
	case errors.Is(err, narration.ErrActive):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, narration.ErrUnknownVoice):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, speech.ErrUnavailable):
		writeErrorCode(w, http.StatusBadGateway, "speech_unavailable", "the voice service does not answer")
	case err != nil:
		serverError(w, err)
	default:
		a.answer(w, r, http.StatusAccepted, b.id)
	}
}

func (a *narrationAPI) stop(w http.ResponseWriter, r *http.Request) {
	b, ok := a.reader.lookupBook(w, r)
	if !ok {
		return
	}
	if err := a.svc.Stop(r.Context(), b.id); err != nil {
		serverError(w, err)
		return
	}
	a.answer(w, r, http.StatusOK, b.id)
}

func (a *narrationAPI) delete(w http.ResponseWriter, r *http.Request) {
	b, ok := a.reader.lookupBook(w, r)
	if !ok {
		return
	}
	if err := a.svc.Delete(r.Context(), b.id); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *narrationAPI) index(w http.ResponseWriter, r *http.Request) {
	b, ok := a.reader.lookupBook(w, r)
	if !ok {
		return
	}
	idx, err := a.svc.Index(r.Context(), b.id)
	switch {
	case errors.Is(err, narration.ErrNotFound):
		writeError(w, http.StatusNotFound, "no finished narration")
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusOK, idx)
	}
}

func (a *narrationAPI) audio(w http.ResponseWriter, r *http.Request) {
	b, ok := a.reader.lookupBook(w, r)
	if !ok {
		return
	}
	audio, err := a.svc.Audio(r.Context(), b.id)
	switch {
	case errors.Is(err, narration.ErrNotFound):
		writeError(w, http.StatusNotFound, "no finished narration")
		return
	case err != nil:
		serverError(w, err)
		return
	}
	defer audio.Close()
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", `"`+audio.Version+`"`)
	http.ServeContent(w, r, "", time.Time{}, audio)
}
