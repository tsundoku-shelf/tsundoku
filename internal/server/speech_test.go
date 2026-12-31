package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/speech"
)

// voiceService answers like voice/ and counts what it generated.
func voiceService(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var generated atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k3y" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/v1/voices" {
			_, _ = io.WriteString(w, `{"engine":"fake","model":"1","voices":[{"id":"low","name":"Low","langs":["de"]}]}`)
			return
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		generated.Add(1)
		if body["input"] == "busy" {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = io.WriteString(w, "mp3 "+body["voice"]+" "+body["language"])
	}))
	t.Cleanup(srv.Close)
	return srv, &generated
}

// speechFixture is the reader fixture with the voice service at url ("" for none), signed in as the reader.
func speechFixture(t *testing.T, url string) *client {
	t.Helper()
	_, _, reader, _ := readerFixture(t, func(d *Deps) {
		if url != "" {
			d.Speech = speech.New(url, "k3y", d.DataDir, 1<<20)
		}
	})
	return reader
}

func TestSpeechOff(t *testing.T) {
	c := speechFixture(t, "")
	body := c.mustDo("GET", "/api/v1/speech?lang=de", "", 200).Body.String()
	if !strings.Contains(body, `"available":false`) || !strings.Contains(body, `"voices":[]`) {
		t.Errorf("voices: %s", body)
	}
	c.mustDo("POST", "/api/v1/books/3/speech", `{"text":"Hallo","voice":"low","lang":"de"}`, http.StatusServiceUnavailable)
}

func TestSpeech(t *testing.T) {
	srv, generated := voiceService(t)
	c := speechFixture(t, srv.URL)

	body := c.mustDo("GET", "/api/v1/speech?lang=de-AT", "", 200).Body.String()
	if !strings.Contains(body, `"available":true`) || !strings.Contains(body, `"engine":"fake"`) || !strings.Contains(body, `"id":"low"`) {
		t.Errorf("voices: %s", body)
	}
	const ok = `{"text":"Hallo","voice":"low","lang":"de-DE"}`
	for range 2 {
		rec := c.mustDo("POST", "/api/v1/books/3/speech", ok, 200)
		if rec.Body.String() != "mp3 low de" || rec.Header().Get("Content-Type") != "audio/mpeg" || rec.Header().Get("Cache-Control") != "private" {
			t.Errorf("speech: %q %v", rec.Body, rec.Header())
		}
	}
	if n := generated.Load(); n != 1 {
		t.Errorf("generated %d times, want 1 (cached)", n)
	}

	// Book 4 is in a library the reader has no access to, book 99 does not exist.
	c.mustDo("POST", "/api/v1/books/4/speech", ok, http.StatusNotFound)
	c.mustDo("POST", "/api/v1/books/99/speech", ok, http.StatusNotFound)
	c.ts.client().mustDo("POST", "/api/v1/books/3/speech", ok, http.StatusUnauthorized)
	c.ts.client().mustDo("GET", "/api/v1/speech", "", http.StatusUnauthorized)

	long := `{"text":"` + strings.Repeat("ä", 301) + `","voice":"low","lang":"de"}`
	c.mustDo("POST", "/api/v1/books/3/speech", long, http.StatusRequestEntityTooLarge)
	c.mustDo("POST", "/api/v1/books/3/speech", `{"text":"`+strings.Repeat("a", 5000)+`"}`, http.StatusRequestEntityTooLarge)
	c.mustDo("POST", "/api/v1/books/3/speech", `{"text":" ","voice":"low","lang":"de"}`, http.StatusBadRequest)
	c.mustDo("POST", "/api/v1/books/3/speech", `{"text":"Hallo","voice":"other","lang":"de"}`, http.StatusBadRequest)
	c.mustDo("POST", "/api/v1/books/3/speech", `{"text":"Hallo","voice":"low","lang":"../x"}`, http.StatusBadRequest)
	rec := c.mustDo("POST", "/api/v1/books/3/speech", `{"text":"busy","voice":"low","lang":"de"}`, http.StatusServiceUnavailable)
	if rec.Header().Get("Retry-After") != "7" {
		t.Errorf("Retry-After: %v", rec.Header())
	}

	// Cross-origin requests are refused like everywhere.
	c.header.Set("Sec-Fetch-Site", "cross-site")
	c.mustDo("POST", "/api/v1/books/3/speech", ok, http.StatusForbidden)
}

func TestSpeechServiceDown(t *testing.T) {
	srv, _ := voiceService(t)
	srv.Close()
	c := speechFixture(t, srv.URL)
	if body := c.mustDo("GET", "/api/v1/speech?lang=de", "", 200).Body.String(); !strings.Contains(body, `"available":false`) {
		t.Errorf("voices: %s", body)
	}
	c.mustDo("POST", "/api/v1/books/3/speech", `{"text":"Hallo","voice":"low","lang":"de"}`, http.StatusBadGateway)
}

func TestSpeechParallelLimit(t *testing.T) {
	a := newSpeechAPI(nil, nil)
	for range maxSpeechParallel {
		if !a.enter(1) {
			t.Fatal("refused below the limit")
		}
	}
	if a.enter(1) || !a.enter(2) {
		t.Error("the limit is per user")
	}
	a.leave(1)
	if !a.enter(1) {
		t.Error("refused after one left")
	}
}
