package speech

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var info = Info{Engine: "fake", Model: "1", Voices: []Voice{{ID: "low"}}}

func TestCacheLimit(t *testing.T) {
	c := &cache{dir: t.TempDir(), max: 100}
	key := func(i int) string { return strings.Repeat(string(rune('a'+i)), 64) }
	for i := range 3 {
		c.put(key(i), make([]byte, 30))
		old := time.Now().Add(time.Duration(i-10) * time.Hour)
		if err := os.Chtimes(c.path(key(i)), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if c.get(key(0)) == nil { // used now, so b is the oldest
		t.Fatal("first entry is gone")
	}
	c.put(key(3), make([]byte, 30))
	for i, want := range []bool{true, false, true, true} {
		if got := c.get(key(i)) != nil; got != want {
			t.Errorf("entry %d: kept %v, want %v", i, got, want)
		}
	}
}

func TestSpeakOnce(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		<-release
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("mp3"))
	}))
	defer fake.Close()
	s := New(fake.URL, "", t.TempDir(), 1<<20)

	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if audio, err := s.Speak(context.Background(), info, "low", "de", "Hallo"); err != nil || string(audio) != "mp3" {
				t.Errorf("Speak: %q, %v", audio, err)
			}
		})
	}
	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, f := range s.flights {
			return f.waiters == 5
		}
		return false
	})
	close(release)
	wg.Wait()
	if _, err := s.Speak(context.Background(), info, "low", "de", "Hallo"); err != nil || calls.Load() != 1 {
		t.Errorf("calls %d, err %v", calls.Load(), err)
	}
}

func TestSpeakCancelReachesTheService(t *testing.T) {
	started, gone := make(chan struct{}), make(chan struct{})
	fake := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = r.Body.Read(make([]byte, 1024)) // the server notices a closed connection only after the body
		close(started)
		<-r.Context().Done()
		close(gone)
	}))
	defer fake.Close()
	s := New(fake.URL, "", t.TempDir(), 1<<20)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	if _, err := s.Speak(ctx, info, "low", "de", "Hallo"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err: %v", err)
	}
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("the service did not notice")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestBackground(t *testing.T) {
	var calls atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["input"] {
		case "refused":
			w.WriteHeader(http.StatusInternalServerError)
		case "gone":
			w.WriteHeader(http.StatusNotFound)
		case "locked":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte("mp3"))
		}
	}))
	defer fake.Close()
	s := New(fake.URL, "", t.TempDir(), 1<<20)
	s.Quiet = 50 * time.Millisecond
	ctx := context.Background()

	// Background audio does not go into the cache.
	for range 2 {
		if _, err := s.SpeakBackground(ctx, "low", "de", "Hallo"); err != nil {
			t.Fatalf("background: %v", err)
		}
	}
	if calls.Load() != 2 || s.Listening() {
		t.Fatalf("calls %d", calls.Load())
	}
	// A live request makes it wait, one answered from the cache does not.
	if _, err := s.Speak(ctx, info, "low", "de", "Hallo"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SpeakBackground(ctx, "low", "de", "Neu"); !errors.Is(err, ErrPreempted) {
		t.Errorf("while listening: %v", err)
	}
	start := time.Now()
	if err := s.WaitQuiet(ctx); err != nil || time.Since(start) < 30*time.Millisecond {
		t.Errorf("waited %v, %v", time.Since(start), err)
	}
	// Live audio is unchecked: the background generates its own.
	before := calls.Load()
	if _, err := s.SpeakBackground(ctx, "low", "de", "Hallo"); err != nil || calls.Load() != before+1 {
		t.Errorf("cached live audio: %v", err)
	}
	if _, err := s.Speak(ctx, info, "low", "de", "Hallo"); err != nil || s.Listening() {
		t.Errorf("a cache hit counts as live: %v", err)
	}
	// Starting a job right after trying a voice does not wait.
	if _, err := s.Speak(ctx, info, "low", "de", "Probe"); err != nil || !s.Listening() {
		t.Errorf("after a sample: %v", err)
	}
	if s.Resume(); s.Listening() {
		t.Error("still waiting after Resume")
	}
	// Kinds of failure; all of them are "unavailable" for live callers.
	for text, want := range map[string]error{"refused": ErrRefused, "gone": ErrUnknownVoice, "locked": ErrUnavailable} {
		_, err := s.SpeakBackground(ctx, "low", "de", text)
		if !errors.Is(err, want) || !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: %v", text, err)
		}
		if want == ErrUnavailable && (errors.Is(err, ErrRefused) || errors.Is(err, ErrUnknownVoice)) {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestCareful(t *testing.T) {
	bodies := make(chan map[string]any, 2)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies <- body
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("mp3"))
	}))
	defer fake.Close()
	s := New(fake.URL, "", t.TempDir(), 1<<20)
	ctx := context.Background()
	if _, err := s.SpeakBackground(ctx, "low", "de", "Hallo"); err != nil {
		t.Fatal(err)
	}
	if body := <-bodies; body["careful"] != true {
		t.Errorf("background: %v", body)
	}
	if _, err := s.Speak(ctx, info, "low", "de", "Hallo"); err != nil {
		t.Fatal(err)
	}
	if body := <-bodies; body["careful"] != nil {
		t.Errorf("live: %v", body)
	}
}
