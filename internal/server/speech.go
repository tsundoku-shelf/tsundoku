package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/narration"
	"github.com/tsundoku-shelf/tsundoku/internal/speech"
)

const (
	maxSpeechText = 300 // characters; the reader asks for passages of at most this
	maxSpeechBody = 4 << 10
	// maxSpeechParallel covers the spoken sentence, the ones fetched ahead and a few just given up.
	maxSpeechParallel = 6
)

var languageTag = regexp.MustCompile(`^[A-Za-z]{2,3}([-_][A-Za-z0-9]{1,8})*$`)

// primaryLang is "de" of "de-AT".
func primaryLang(tag string) string { return narration.PrimaryLang(tag) }

// speechAPI reads books aloud through the voice service.
type speechAPI struct {
	svc       *speech.Service // nil: not configured
	reader    *readerAPI
	narration *narration.Service // answers what it has already made

	mu      sync.Mutex
	running map[int64]int // user id -> requests being answered
}

func newSpeechAPI(svc *speech.Service, reader *readerAPI) *speechAPI {
	return &speechAPI{svc: svc, reader: reader, running: map[int64]int{}}
}

func (a *speechAPI) routes(r chi.Router) {
	r.Get("/speech", a.voices)
	r.Post("/books/{id}/speech", a.speak)
}

func (a *speechAPI) voices(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	if lang != "" && !languageTag.MatchString(lang) {
		writeError(w, http.StatusBadRequest, "invalid language")
		return
	}
	out := struct {
		Configured bool           `json:"configured"`
		Available  bool           `json:"available"`
		Engine     string         `json:"engine"`
		Voices     []speech.Voice `json:"voices"`
	}{Voices: []speech.Voice{}}
	if a.svc != nil {
		out.Configured = true
		if info, err := a.svc.Voices(r.Context(), primaryLang(lang)); err == nil {
			out.Available, out.Engine = true, info.Engine
			if info.Voices != nil {
				out.Voices = info.Voices
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// enter counts a request of the user; false when too many are running already.
func (a *speechAPI) enter(user int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running[user] >= maxSpeechParallel {
		return false
	}
	a.running[user]++
	return true
}

func (a *speechAPI) leave(user int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running[user]--; a.running[user] <= 0 {
		delete(a.running, user)
	}
}

// speak answers with the MP3 of a piece of text of the book. The text is not logged.
func (a *speechAPI) speak(w http.ResponseWriter, r *http.Request) {
	b, ok := a.reader.lookupBook(w, r)
	if !ok {
		return
	}
	var req struct {
		Text  string `json:"text"`
		Voice string `json:"voice"`
		Lang  string `json:"lang"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSpeechBody))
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
	text := strings.TrimSpace(req.Text)
	switch {
	case text == "":
		writeError(w, http.StatusBadRequest, "no text")
		return
	case utf8.RuneCountInString(text) > maxSpeechText:
		writeError(w, http.StatusRequestEntityTooLarge, "text too long")
		return
	case !languageTag.MatchString(req.Lang):
		writeError(w, http.StatusBadRequest, "invalid language")
		return
	}

	user := currentUser(r).ID
	if !a.enter(user) {
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusTooManyRequests, "too many speech requests")
		return
	}
	defer a.leave(user)

	lang := primaryLang(req.Lang)
	// What the narration of the book already has is answered from it: with the current engine and model,
	// or with any if the voice service does not answer (or is not configured).
	var info speech.Info
	var err error
	if a.svc != nil {
		info, err = a.svc.Voices(r.Context(), lang)
	}
	engine, model := info.Engine, info.Model
	if a.svc == nil || err != nil {
		engine, model = "", ""
	}
	if audio := a.narration.Spoken(r.Context(), b.id, narration.Key(lang, text), req.Voice, engine, model); audio != nil {
		writeSpeech(w, audio)
		return
	}
	switch {
	case a.svc == nil:
		writeErrorCode(w, http.StatusServiceUnavailable, "speech_off", "no voice service is configured")
		return
	case err != nil && len(info.Voices) == 0:
		writeErrorCode(w, http.StatusBadGateway, "speech_unavailable", "the voice service does not answer")
		return
	case !info.Has(req.Voice):
		writeError(w, http.StatusBadRequest, "unknown voice")
		return
	}
	audio, err := a.svc.Speak(r.Context(), info, req.Voice, lang, text)
	var busy *speech.BusyError
	switch {
	case r.Context().Err() != nil:
		return // the reader went on
	case errors.As(err, &busy):
		w.Header().Set("Retry-After", strconv.Itoa(busy.RetryAfter))
		writeError(w, http.StatusServiceUnavailable, "the voice service is busy")
		return
	case err != nil:
		slog.Warn("speech: generating failed", "book", b.id, "err", err)
		writeErrorCode(w, http.StatusBadGateway, "speech_unavailable", "the voice service failed")
		return
	}
	writeSpeech(w, audio)
}

func writeSpeech(w http.ResponseWriter, audio []byte) {
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(audio)))
	w.Header().Set("Cache-Control", "private")
	_, _ = w.Write(audio)
}
