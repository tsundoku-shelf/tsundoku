package speech

import (
	"context"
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
