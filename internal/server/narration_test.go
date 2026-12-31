package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/narration"
	"github.com/tsundoku-shelf/tsundoku/internal/speech"
)

func TestNarration(t *testing.T) {
	srv, generated := voiceService(t)
	var svc *narration.Service
	ctx, cancel := context.WithCancel(context.Background())
	ts, admin, reader, _ := readerFixture(t, func(d *Deps) {
		d.Speech = speech.New(srv.URL, "k3y", d.DataDir, 1<<20)
		svc = &narration.Service{DB: d.DB, DataDir: d.DataDir, Speech: d.Speech, RestMax: time.Nanosecond}
		d.Narration = svc
	})
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"librarian","password":"librarian password","role":"librarian","library_ids":[1]}`, http.StatusCreated)
	lib := ts.login("librarian", "librarian password")

	const path = "/api/v1/books/3/narration"
	const body = `{"voice":"low","lang":"de","sentences":[{"lang":"de-DE","text":"Eins."},{"lang":"de","text":"Zwei."}]}`
	if got := reader.mustDo("GET", path, "", 200).Body.String(); !strings.Contains(got, `"narration":null`) || !strings.Contains(got, `"can_manage":false`) {
		t.Errorf("none: %s", got)
	}
	reader.mustDo("POST", path, body, http.StatusForbidden)
	reader.mustDo("POST", path+"/stop", "", http.StatusForbidden)
	reader.mustDo("DELETE", path, "", http.StatusForbidden)
	ts.client().mustDo("GET", path, "", http.StatusUnauthorized)
	for _, p := range []string{"/narration", "/narration/index", "/narration/audio"} {
		reader.mustDo("GET", "/api/v1/books/4"+p, "", http.StatusNotFound)
		reader.mustDo("GET", "/api/v1/books/3"+p+"x", "", http.StatusNotFound)
	}
	lib.mustDo("POST", "/api/v1/books/4/narration", body, http.StatusNotFound)
	lib.mustDo("DELETE", "/api/v1/books/4/narration", "", http.StatusNotFound)
	lib.mustDo("POST", "/api/v1/books/1/narration", body, http.StatusBadRequest) // a comic
	lib.mustDo("POST", path, `{"voice":"other","lang":"de","sentences":[{"lang":"de","text":"a"}]}`, http.StatusBadRequest)
	lib.mustDo("POST", path, `{"voice":"low","lang":"de","sentences":[]}`, http.StatusBadRequest)
	lib.mustDo("POST", path, `{"voice":"low","lang":"de","sentences":[{"lang":"de","text":"`+strings.Repeat("ä", 301)+`"}]}`, http.StatusBadRequest)
	lib.mustDo("POST", path, `{"x":"`+strings.Repeat("a", maxNarrationBody)+`"}`, http.StatusRequestEntityTooLarge)

	got := lib.mustDo("POST", path, body, http.StatusAccepted).Body.String()
	if !strings.Contains(got, `"status":"queued"`) || !strings.Contains(got, `"total":2`) || !strings.Contains(got, `"can_manage":true`) {
		t.Errorf("queued: %s", got)
	}
	if !strings.Contains(got, `"version":""`) {
		t.Errorf("version of an unfinished one: %s", got)
	}
	lib.mustDo("POST", path, body, http.StatusConflict)
	reader.mustDo("GET", path+"/audio", "", http.StatusNotFound)
	reader.mustDo("GET", path+"/index", "", http.StatusNotFound)

	if err := svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); svc.Wait() })
	for i := 0; !strings.Contains(reader.mustDo("GET", path, "", 200).Body.String(), `"status":"done"`); i++ {
		if i > 500 {
			t.Fatal("not finished")
		}
		time.Sleep(5 * time.Millisecond)
	}

	var idx narration.Index
	if err := json.Unmarshal(reader.mustDo("GET", path+"/index", "", 200).Body.Bytes(), &idx); err != nil {
		t.Fatal(err)
	}
	if len(idx.Sentences) != 2 || idx.Sentences[0][0] != narration.Key("de", "Eins.") || idx.VoiceName != "Low" {
		t.Errorf("index: %+v", idx)
	}
	rec := reader.mustDo("GET", path+"/audio", "", 200)
	etag := `"` + idx.Version + `"`
	if rec.Body.String() != "mp3 low demp3 low de" || rec.Header().Get("ETag") != etag ||
		rec.Header().Get("Content-Type") != "audio/mpeg" || rec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Errorf("audio: %q %v", rec.Body, rec.Header())
	}
	if part := httptestRequest(reader, path+"/audio", "bytes=4-6"); part.Code != http.StatusPartialContent || part.Body.String() != "low" {
		t.Errorf("range: %d %q", part.Code, part.Body)
	}
	for ifRange, want := range map[string]int{etag: http.StatusPartialContent, `"old"`: http.StatusOK} {
		reader.header.Set("If-Range", ifRange)
		if part := httptestRequest(reader, path+"/audio", "bytes=4-6"); part.Code != want || part.Header().Get("ETag") != etag {
			t.Errorf("If-Range %s: %d %v", ifRange, part.Code, part.Header())
		}
		reader.header.Del("If-Range")
	}
	if got := reader.mustDo("GET", path, "", 200).Body.String(); !strings.Contains(got, `"version":"`+idx.Version+`"`) {
		t.Errorf("version: %s", got)
	}
	reader.header.Set("If-None-Match", etag)
	reader.mustDo("GET", path+"/audio", "", http.StatusNotModified)
	reader.header.Del("If-None-Match")

	// Live reading is answered from the narration, also when the voice service is gone.
	const live = `{"text":"Eins.","voice":"low","lang":"de-DE"}`
	made := generated.Load()
	if got := reader.mustDo("POST", "/api/v1/books/3/speech", live, 200).Body.String(); got != "mp3 low de" || generated.Load() != made {
		t.Errorf("live: %q, generated %d", got, generated.Load()-made)
	}
	srv.Close()
	svc.Speech = speech.New(srv.URL, "k3y", t.TempDir(), 1<<20)
	offline := New(Deps{DB: ts.db, DataDir: ts.data, Speech: svc.Speech, Scans: ts.scans})
	online := ts.h
	ts.h = offline
	reader.mustDo("POST", "/api/v1/books/3/speech", live, 200)
	reader.mustDo("POST", "/api/v1/books/3/speech", `{"text":"Drei.","voice":"low","lang":"de"}`, http.StatusBadGateway)

	// Without a voice service it stays playable and deletable.
	ts.h = New(Deps{DB: ts.db, DataDir: ts.data, Scans: ts.scans})
	reader.mustDo("GET", path+"/audio", "", 200)
	reader.mustDo("GET", path+"/index", "", 200)
	reader.mustDo("POST", "/api/v1/books/3/speech", live, 200)
	if got := lib.mustDo("GET", path, "", 200).Body.String(); !strings.Contains(got, `"can_manage":false`) {
		t.Errorf("off: %s", got)
	}
	lib.mustDo("POST", path, body, http.StatusServiceUnavailable)
	lib.mustDo("POST", path+"/stop", "", 200)
	lib.mustDo("DELETE", path, "", http.StatusNoContent)
	reader.mustDo("GET", path+"/audio", "", http.StatusNotFound)
	ts.h = online
}
