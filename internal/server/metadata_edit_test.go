package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Jeansy91/tsundoku/internal/library"
	"github.com/Jeansy91/tsundoku/internal/metadata"
	"github.com/Jeansy91/tsundoku/internal/metadata/metadatatest"
)

type entryResp struct {
	TargetType string         `json:"target_type"`
	Values     map[string]any `json:"values"`
	Origins    map[string]string
	Locked     []string
	CoverURL   string `json:"cover_url"`
}

func decodeEntry(t *testing.T, rec *httptest.ResponseRecorder) entryResp {
	t.Helper()
	var e entryResp
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return e
}

func testPNG() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 20, 30)))
	return b.Bytes()
}

func TestMetadataEditRoles(t *testing.T) {
	_, admin, librarian, limited, reader := metadataFixture(t)
	anon := admin.ts.client()
	calls := []struct{ method, path, body string }{
		{"GET", "/api/v1/series/1/metadata", ""},
		{"PATCH", "/api/v1/series/1/metadata", `{"title":"x"}`},
		{"POST", "/api/v1/series/1/metadata/reset/summary", ""},
		{"GET", "/api/v1/series/1/metadata/search?provider=fake&q=x", ""},
		{"PUT", "/api/v1/series/1/cover", `{"provider":"fake","url":"http://example.com/x.png"}`},
		{"GET", "/api/v1/books/1/metadata", ""},
		{"PATCH", "/api/v1/books/1/metadata", `{"title":"x"}`},
		{"POST", "/api/v1/books/1/metadata/reset/summary", ""},
		{"GET", "/api/v1/books/1/metadata/search?provider=fake&q=x", ""},
		{"PUT", "/api/v1/books/1/cover", `{"provider":"fake","url":"http://example.com/x.png"}`},
	}
	for _, c := range calls {
		anon.mustDo(c.method, c.path, c.body, http.StatusUnauthorized)
		reader.mustDo(c.method, c.path, c.body, http.StatusForbidden)
	}
	// The reader's access to the content itself is unchanged.
	reader.mustDo("GET", "/api/v1/series/1", "", http.StatusOK)

	// A librarian of library 1 cannot reach library 2, and nothing was changed there.
	limited.mustDo("GET", "/api/v1/series/2/metadata", "", http.StatusNotFound)
	limited.mustDo("PATCH", "/api/v1/series/2/metadata", `{"title":"hacked"}`, http.StatusNotFound)
	limited.mustDo("PATCH", "/api/v1/books/2/metadata", `{"title":"hacked"}`, http.StatusNotFound)
	limited.mustDo("POST", "/api/v1/series/2/metadata/reset/summary", "", http.StatusNotFound)
	limited.mustDo("PUT", "/api/v1/series/2/cover", `{"provider":"fake","url":"http://example.com/x.png"}`, http.StatusNotFound)
	librarian.mustDo("GET", "/api/v1/series/99/metadata", "", http.StatusNotFound)
}

func TestMetadataEditSeriesAndBook(t *testing.T) {
	ts, admin, librarian, _, reader := metadataFixture(t)
	e := decodeEntry(t, librarian.mustDo("GET", "/api/v1/series/1/metadata", "", http.StatusOK))
	if e.TargetType != "series" || e.Values["title"] != "Berserk" || e.Origins["title"] != "file" || len(e.Locked) != 0 || e.CoverURL != "/api/v1/series/1/cover" {
		t.Fatalf("%+v", e)
	}
	if _, ok := e.Origins["summary"]; ok {
		t.Errorf("origin of an empty field: %v", e.Origins)
	}

	body := `{"title":"Berserk","summary":"A dark tale.","year":1989,"genres":["Action","Fantasy"],
		"authors":[{"name":"Kentaro Miura","role":"writer"}],"reading_direction":"rtl","locked":{"summary":true}}`
	e = decodeEntry(t, librarian.mustDo("PATCH", "/api/v1/series/1/metadata", body, http.StatusOK))
	if e.Values["summary"] != "A dark tale." || e.Values["year"] != float64(1989) || e.Values["reading_direction"] != "rtl" ||
		e.Origins["summary"] != "manual" || e.Origins["title"] != "file" || e.Origins["genres"] != "manual" ||
		len(e.Locked) != 1 || e.Locked[0] != "summary" {
		t.Fatalf("%+v", e)
	}
	if got := ts.queryString(t, `SELECT reading_direction FROM series WHERE id = 1`); got != "rtl" {
		t.Errorf("reading direction %q", got)
	}
	// The edit shows in the normal API as well.
	if rec := reader.mustDo("GET", "/api/v1/series/1", "", http.StatusOK); !strings.Contains(rec.Body.String(), "A dark tale.") {
		t.Errorf("%s", rec.Body)
	}

	// Validation: 400 with the wrong input named; unknown keys are refused.
	rec := librarian.mustDo("PATCH", "/api/v1/series/1/metadata", `{"year":5}`, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), `"field":"year"`) {
		t.Errorf("%s", rec.Body)
	}
	librarian.mustDo("PATCH", "/api/v1/series/1/metadata", `{"isbn":"9780306406157"}`, http.StatusBadRequest)
	librarian.mustDo("PATCH", "/api/v1/series/1/metadata", `{"colour":"red"}`, http.StatusBadRequest)
	librarian.mustDo("PATCH", "/api/v1/series/1/metadata", `{"title":`, http.StatusBadRequest)

	// Books.
	b := decodeEntry(t, admin.mustDo("PATCH", "/api/v1/books/1/metadata",
		`{"title":"Berserk 1","number":1,"isbn":"978-0-306-40615-7","release_date":"1991-09","page_count":224}`, http.StatusOK))
	if b.Values["isbn"] == "" || b.Values["number"] != float64(1) || b.Origins["number"] != "manual" || b.Origins["page_count"] != "manual" {
		t.Errorf("%+v", b)
	}
	admin.mustDo("PATCH", "/api/v1/books/1/metadata", `{"number":null}`, http.StatusOK)
	if got := ts.queryString(t, `SELECT COALESCE(number, 'none') FROM books WHERE id = 1`); got != "none" {
		t.Errorf("number %q", got)
	}

	// Reset: the field is empty again and its source is gone.
	e = decodeEntry(t, librarian.mustDo("POST", "/api/v1/series/1/metadata/reset/genres", "", http.StatusOK))
	if len(e.Values["genres"].([]any)) != 0 || e.Origins["genres"] != "" {
		t.Errorf("%+v", e)
	}
	librarian.mustDo("POST", "/api/v1/series/1/metadata/reset/colour", "", http.StatusBadRequest)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM series_locked_fields WHERE series_id = 1`); n != 1 {
		t.Errorf("reset must keep the lock: %d", n)
	}
}

func TestMetadataEditBlockedProviderRefresh(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	// The fake provider knows the series; a refresh must not touch the manual summary.
	fake := metadatatest.New("prov").AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "a", Title: "Berserk",
		Summary: "from provider", Publisher: "Hakusensha"}})
	ts.meta.Registry.Register(fake.Factory())
	admin.mustDo("PUT", "/api/v1/metadata/providers/prov", `{"enabled":true}`, http.StatusOK)
	librarian.mustDo("PATCH", "/api/v1/series/1/metadata", `{"summary":"manual"}`, http.StatusOK)
	librarian.mustDo("POST", "/api/v1/series/1/metadata/match", `{"provider":"prov","action":"set","external_id":"a"}`, http.StatusOK)
	runJobs(t, ts)
	e := decodeEntry(t, librarian.mustDo("GET", "/api/v1/series/1/metadata", "", http.StatusOK))
	if e.Values["summary"] != "manual" || e.Origins["summary"] != "manual" || e.Values["publisher"] != "Hakusensha" || e.Origins["publisher"] != "prov" {
		t.Fatalf("%+v", e)
	}
}

func runJobs(t *testing.T, ts *testServer) {
	t.Helper()
	ctx := t.Context()
	ts.meta.PollInterval = 10_000_000
	ts.meta.Start(ctx)
	for i := 0; i < 500; i++ {
		c, err := ts.meta.Queue.Counts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if c.Queued+c.Running+c.Delayed == 0 {
			return
		}
		sleepMs(10)
	}
	t.Fatal("jobs did not finish")
}

func TestMetadataSearchEndpoint(t *testing.T) {
	_, admin, librarian, _, _ := metadataFixture(t)
	librarian.mustDo("GET", "/api/v1/series/1/metadata/search?provider=fake&q=Berserk", "", http.StatusBadRequest) // not enabled
	enableFake(t, admin)
	rec := librarian.mustDo("GET", "/api/v1/series/1/metadata/search?provider=fake&q=Berserk", "", http.StatusOK)
	var out struct {
		Items []metadata.Candidate `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Items == nil {
		t.Fatalf("%v %s", err, rec.Body)
	}
	librarian.mustDo("GET", "/api/v1/books/1/metadata/search?provider=fake", "", http.StatusOK)
	librarian.mustDo("GET", "/api/v1/series/1/metadata/search?provider=nope&q=x", "", http.StatusBadRequest)
}

func TestMetadataCoverUpload(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	img := testPNG()

	// Raw body.
	librarian.header.Set("Content-Type", "image/png")
	e := decodeEntry(t, librarian.mustDo("PUT", "/api/v1/series/1/cover", string(img), http.StatusOK))
	librarian.header.Del("Content-Type")
	if e.Origins["cover"] != "manual" {
		t.Errorf("%+v", e)
	}
	if _, err := os.Stat(library.SeriesCoverPath(ts.data, 1)); err != nil {
		t.Error(err)
	}
	rec := librarian.mustDo("GET", "/api/v1/series/1/cover", "", http.StatusOK)
	if rec.Body.Len() == 0 {
		t.Error("empty cover")
	}

	// Multipart, as the web UI sends it.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "cover.png")
	fw.Write(img)
	mw.Close()
	admin.header.Set("Content-Type", mw.FormDataContentType())
	admin.mustDo("PUT", "/api/v1/books/1/cover", buf.String(), http.StatusOK)

	// Not an image; too large.
	admin.header.Set("Content-Type", "image/png")
	admin.mustDo("PUT", "/api/v1/books/1/cover", "<html>", http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/books/1/cover", string(make([]byte, metadata.MaxCoverBytes+10)), http.StatusBadRequest)
	admin.header.Del("Content-Type")
	if _, err := os.Stat(library.BookCoverPath(ts.data, 1)); err != nil {
		t.Error(err)
	}

	// URL: needs an enabled provider and a public address.
	admin.mustDo("PUT", "/api/v1/series/1/cover", `{"provider":"fake","url":"http://127.0.0.1/x.png"}`, http.StatusBadRequest)
	enableFake(t, admin)
	admin.mustDo("PUT", "/api/v1/series/1/cover", `{"provider":"fake","url":"http://127.0.0.1/x.png"}`, http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/series/1/cover", `{"provider":"fake","url":"ftp://example.com/x.png"}`, http.StatusBadRequest)

	// Reset removes the cover again.
	librarian.mustDo("POST", "/api/v1/series/1/metadata/reset/cover", "", http.StatusOK)
	if _, err := os.Stat(library.SeriesCoverPath(ts.data, 1)); !os.IsNotExist(err) {
		t.Errorf("cover still there: %v", err)
	}
}

func sleepMs(n int) { time.Sleep(time.Duration(n) * time.Millisecond) }

func TestMetadataIdentifyListsAllBookProvidersForSeries(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	for _, id := range []string{"openlibrary", "goodreads", "dnb"} {
		f := metadatatest.New(id)
		f.Media = []metadata.MediaType{metadata.MediaBook}
		f.Caps = metadata.Capabilities{BookSearch: true}
		ts.meta.Registry.Register(f.Factory())
		admin.mustDo("PUT", "/api/v1/metadata/providers/"+id, `{"enabled":true}`, http.StatusOK)
	}
	for _, url := range []string{"/api/v1/series/2/metadata", "/api/v1/books/2/metadata"} {
		var e struct {
			SearchProviders []metadata.ProviderRef `json:"search_providers"`
		}
		rec := librarian.mustDo("GET", url, "", http.StatusOK)
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || len(e.SearchProviders) != 3 {
			t.Fatalf("%s: %v %s", url, err, rec.Body)
		}
		for _, p := range e.SearchProviders {
			if p.SeriesViaBooks != strings.Contains(url, "series") {
				t.Errorf("%s: %+v", url, p)
			}
		}
	}
	librarian.mustDo("GET", "/api/v1/series/2/metadata/search?provider=goodreads&q=Discworld", "", http.StatusOK)
}

func TestMetadataCandidateDetails(t *testing.T) {
	ts, admin, librarian, _, reader := metadataFixture(t)
	long := strings.Repeat("Ein langer Absatz. ", 40)
	f := metadatatest.New("detail")
	f.AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "s1", Title: "Berserk", Summary: long + "\n\n" + long,
		CoverURLs: []string{"https://example.com/c.jpg"}, Authors: []metadata.Person{{Name: "Miura", Role: metadata.RoleAuthor}}}, TotalVolumes: 41})
	f.AddBook(metadata.BookMetadata{Common: metadata.Common{ExternalID: "b1", Title: "Berserk 1", Summary: "Eins\n\nZwei", Publisher: "Panini"}, ISBN: "9783551551672", PageCount: 200})
	ts.meta.Registry.Register(f.Factory())
	reader.mustDo("GET", "/api/v1/series/1/metadata/candidate?provider=detail&id=s1", "", http.StatusForbidden)
	librarian.mustDo("GET", "/api/v1/series/1/metadata/candidate?provider=detail&id=s1", "", http.StatusBadRequest) // not enabled
	admin.mustDo("PUT", "/api/v1/metadata/providers/detail", `{"enabled":true}`, http.StatusOK)

	var c struct {
		metadata.Candidate
		CoverProxy string `json:"cover_proxy"`
	}
	rec := librarian.mustDo("GET", "/api/v1/series/1/metadata/candidate?provider=detail&id=s1", "", http.StatusOK)
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.Summary, "\n\n") || strings.HasSuffix(c.Summary, "…") || len([]rune(c.Summary)) < 1000 {
		t.Errorf("summary is not the full text with paragraphs: %d runes", len([]rune(c.Summary)))
	}
	if c.SeriesCount != 41 || c.Title != "Berserk" || !strings.Contains(c.CoverProxy, "/api/v1/series/1/metadata/candidate-cover?provider=detail") {
		t.Errorf("%+v", c)
	}
	rec = librarian.mustDo("GET", "/api/v1/books/1/metadata/candidate?provider=detail&id=b1", "", http.StatusOK)
	c.Candidate = metadata.Candidate{}
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || c.Summary != "Eins\n\nZwei" || c.Pages != 200 || c.Publisher != "Panini" || len(c.ISBNs) != 1 {
		t.Errorf("%v %+v", err, c)
	}
	librarian.mustDo("GET", "/api/v1/books/1/metadata/candidate?provider=detail&id=nope", "", http.StatusNotFound)
	librarian.mustDo("GET", "/api/v1/books/1/metadata/candidate?provider=detail", "", http.StatusBadRequest)
	librarian.mustDo("GET", "/api/v1/books/1/metadata/candidate?provider=unknown&id=b1", "", http.StatusBadRequest)
}
