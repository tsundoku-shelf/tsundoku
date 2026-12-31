// Package speech reads text aloud through the optional voice service (see voice/ and docs/speech.md)
// and caches the audio on disk. The text is never logged and never part of an error.
package speech

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	voicesTimeout = 3 * time.Second
	voicesFresh   = time.Minute      // how long a list of voices is reused
	voicesDown    = 10 * time.Second // how long a failure is remembered
	voicesStale   = 10 * time.Minute // how long the last list stands in while the service does not answer
	speakTimeout  = 5 * time.Minute  // a long sentence without a GPU is slow
	maxAudioBytes = 10 << 20
)

// ErrUnavailable: the voice service does not answer or fails.
var ErrUnavailable = errors.New("voice service unavailable")

// What the service said no to, for background work; both are also ErrUnavailable.
var (
	// ErrRefused: the service does not generate this text.
	ErrRefused = errors.New("voice service refused the text")
	// ErrUnknownVoice: the service does not have the voice.
	ErrUnknownVoice = errors.New("unknown voice")
)

// statusError is an unexpected answer of the service.
type statusError struct{ code int }

func (e statusError) Error() string { return fmt.Sprintf("%v: HTTP %d", ErrUnavailable, e.code) }
func (e statusError) Unwrap() error { return ErrUnavailable }
func (e statusError) Is(target error) bool {
	switch e.code {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusInternalServerError:
		return target == ErrRefused
	case http.StatusNotFound:
		return target == ErrUnknownVoice
	}
	return false
}

// BusyError: the voice service has too many requests waiting.
type BusyError struct{ RetryAfter int } // seconds

func (e *BusyError) Error() string { return "voice service busy" }

// Voice is one voice of the service.
type Voice struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Langs []string `json:"langs"`
}

// Info is what the service offers for one language. Model changes when the same text would sound different.
type Info struct {
	Engine string  `json:"engine"`
	Model  string  `json:"model"`
	Voices []Voice `json:"voices"`
}

// Has reports whether the voice is in the list.
func (i Info) Has(voice string) bool {
	for _, v := range i.Voices {
		if v.ID == voice {
			return true
		}
	}
	return false
}

// Service is the client of the voice service with its cache. It is safe for concurrent use.
type Service struct {
	url, key string
	client   *http.Client
	cache    *cache
	now      func() time.Time
	// Quiet is how long background work waits after live reading (default 45 s). Set it before use.
	Quiet time.Duration

	mu      sync.Mutex
	voices  map[string]*voiceList // by language
	flights map[string]*flight    // by cache key

	// Priority of live reading (background.go).
	live           int
	lastLive       time.Time
	liveOver       chan struct{}
	background     map[int]context.CancelCauseFunc
	nextBackground int
}

type voiceList struct {
	mu      sync.Mutex // one request per language at a time
	info    Info
	got     time.Time // when info was fetched
	failed  time.Time
	lastErr error
}

// flight is one generation that several identical requests wait for.
type flight struct {
	done    chan struct{}
	waiters int
	cancel  context.CancelFunc
	audio   []byte
	err     error
}

// New returns the client of the service at baseURL; key may be empty. Audio is cached below
// <dataDir>/cache/speech up to maxBytes.
func New(baseURL, key, dataDir string, maxBytes int64) *Service {
	return &Service{
		url: strings.TrimRight(baseURL, "/"), key: key,
		client: &http.Client{},
		cache:  &cache{dir: filepath.Join(dataDir, "cache", "speech"), max: maxBytes},
		now:    time.Now,
		voices: map[string]*voiceList{}, flights: map[string]*flight{},
		background: map[int]context.CancelCauseFunc{},
	}
}

func (s *Service) request(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.url+path, body)
	if err != nil {
		return nil, err
	}
	if s.key != "" {
		req.Header.Set("Authorization", "Bearer "+s.key)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return s.client.Do(req)
}

// Voices lists the voices for a language (two or three letters, "" for all). With an error the list
// may still hold the voices of a moment ago.
func (s *Service) Voices(ctx context.Context, lang string) (Info, error) {
	s.mu.Lock()
	l := s.voices[lang]
	if l == nil {
		l = &voiceList{}
		s.voices[lang] = l
	}
	s.mu.Unlock()

	l.mu.Lock()
	defer l.mu.Unlock()
	now := s.now()
	stale := func() Info {
		if now.Sub(l.got) < voicesStale {
			return l.info
		}
		return Info{}
	}
	if now.Sub(l.got) < voicesFresh && l.got.After(l.failed) {
		return l.info, nil
	}
	if now.Sub(l.failed) < voicesDown {
		return stale(), l.lastErr
	}
	info, err := s.fetchVoices(ctx, lang)
	if err != nil {
		// A client that left says nothing about the service.
		if ctx.Err() == nil {
			slog.Warn("speech: listing voices failed", "err", err)
			l.failed, l.lastErr = now, err
		}
		return stale(), err
	}
	l.info, l.got = info, now
	return info, nil
}

func (s *Service) fetchVoices(ctx context.Context, lang string) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, voicesTimeout)
	defer cancel()
	res, err := s.request(ctx, http.MethodGet, "/v1/voices?lang="+url.QueryEscape(lang), nil)
	if err != nil {
		return Info{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer res.Body.Close()
	var info Info
	if res.StatusCode != http.StatusOK {
		return Info{}, fmt.Errorf("%w: HTTP %d", ErrUnavailable, res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&info); err != nil || info.Engine == "" {
		return Info{}, fmt.Errorf("%w: not a list of voices", ErrUnavailable)
	}
	return info, nil
}

// Speak returns the text as MP3, from the cache or the service. info is the answer of Voices for
// lang. Identical requests at the same time are generated once; the generation is given up when the
// last of them is cancelled. It counts as live reading unless the cache has the text.
func (s *Service) Speak(ctx context.Context, info Info, voice, lang, text string) ([]byte, error) {
	key := cacheKey(info, voice, lang, text)
	if audio := s.cache.get(key); audio != nil {
		return audio, nil
	}
	defer s.startLive()()

	s.mu.Lock()
	f := s.flights[key]
	if f == nil {
		run, cancel := context.WithTimeout(context.WithoutCancel(ctx), speakTimeout)
		f = &flight{done: make(chan struct{}), cancel: cancel}
		s.flights[key] = f
		go func() {
			defer cancel()
			f.audio, f.err = s.generate(run, voice, lang, text, false)
			if f.err == nil {
				s.cache.put(key, f.audio)
			}
			s.mu.Lock()
			if s.flights[key] == f {
				delete(s.flights, key)
			}
			s.mu.Unlock()
			close(f.done)
		}()
	}
	f.waiters++
	s.mu.Unlock()

	select {
	case <-f.done:
		return f.audio, f.err
	case <-ctx.Done():
		s.mu.Lock()
		if f.waiters--; f.waiters == 0 {
			f.cancel()
			if s.flights[key] == f {
				delete(s.flights, key)
			}
		}
		s.mu.Unlock()
		return nil, ctx.Err()
	}
}

func cacheKey(info Info, voice, lang, text string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{info.Engine, info.Model, voice, lang, text}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// generate asks the service for one clip. careful: nobody waits, so the service may check the result and try
// again.
func (s *Service) generate(ctx context.Context, voice, lang, text string, careful bool) ([]byte, error) {
	request := map[string]any{"voice": voice, "input": text, "language": lang, "response_format": "mp3"}
	if careful {
		request["careful"] = true
	}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	res, err := s.request(ctx, http.MethodPost, "/v1/audio/speech", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusServiceUnavailable {
		after, err := strconv.Atoi(res.Header.Get("Retry-After"))
		if err != nil || after < 1 {
			after = 5
		}
		return nil, &BusyError{RetryAfter: after}
	}
	// Only the status: the service's message is not ours to pass on.
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "audio/mpeg" {
		return nil, statusError{res.StatusCode}
	}
	audio, err := io.ReadAll(io.LimitReader(res.Body, maxAudioBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if len(audio) == 0 || len(audio) > maxAudioBytes {
		return nil, fmt.Errorf("%w: %w: %d bytes of audio", ErrUnavailable, ErrRefused, len(audio))
	}
	return audio, nil
}
