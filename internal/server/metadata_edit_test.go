package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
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

func TestMetadataEntryMatches(t *testing.T) {
	ts, _, librarian, _, _ := metadataFixture(t)
	var before struct {
		Matches []map[string]any `json:"matches"`
	}
	if err := json.Unmarshal(librarian.mustDo("GET", "/api/v1/series/1/metadata", "", http.StatusOK).Body.Bytes(), &before); err != nil || before.Matches == nil || len(before.Matches) != 0 {
		t.Fatalf("matches must be an empty list: %v %+v", err, before)
	}
	exec(t, ts, `INSERT INTO metadata_matches (target_type, target_id, provider, library_id, status, matched_at) VALUES
		('series', 1, 'fake', 1, 'auto', '2024-05-01 10:00:00'),
		('series', 1, 'other', 1, 'confirmed', '2024-06-01 10:00:00'),
		('series', 1, 'skipped', 1, 'pending', NULL)`)
	var got struct {
		Matches []struct {
			Provider  string  `json:"provider"`
			Status    string  `json:"status"`
			MatchedAt *string `json:"matched_at"`
		} `json:"matches"`
	}
	if err := json.Unmarshal(librarian.mustDo("GET", "/api/v1/series/1/metadata", "", http.StatusOK).Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Matches) != 2 || got.Matches[0].Provider != "other" || got.Matches[0].Status != "confirmed" || got.Matches[1].Provider != "fake" ||
		got.Matches[0].MatchedAt == nil || *got.Matches[0].MatchedAt != "2024-06-01T10:00:00Z" {
		t.Fatalf("%+v", got.Matches)
	}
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
		`{"title":"Berserk 1","number":1,"isbn":"978-0-306-40615-7","release_date":"1991-09"}`, http.StatusOK))
	if b.Values["isbn"] == "" || b.Values["number"] != float64(1) || b.Origins["number"] != "manual" || b.Values["page_count"] != nil {
		t.Errorf("%+v", b)
	}
	// The page count comes from the file: it can neither be edited, locked nor searched.
	before := ts.queryString(t, `SELECT COALESCE(page_count, 'none') FROM books WHERE id = 1`)
	admin.mustDo("PATCH", "/api/v1/books/1/metadata", `{"page_count":224}`, http.StatusBadRequest)
	admin.mustDo("PATCH", "/api/v1/books/1/metadata", `{"locked":{"page_count":true}}`, http.StatusBadRequest)
	if got := ts.queryString(t, `SELECT COALESCE(page_count, 'none') FROM books WHERE id = 1`); got != before {
		t.Errorf("page count changed from %s to %s", before, got)
	}
	admin.mustDo("PATCH", "/api/v1/books/1/metadata", `{"number":null}`, http.StatusOK)
	// The book JSON says when the count is an estimate.
	if _, err := ts.db.Exec(`UPDATE books SET page_count = 350, page_count_source = 'estimate' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if body := reader.mustDo("GET", "/api/v1/books/1", "", http.StatusOK).Body.String(); !strings.Contains(body, `"page_count":350,"page_count_estimated":true`) {
		t.Errorf("%s", body)
	}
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

	// URL: needs the signature the server issued, an enabled provider and a public address.
	putURL := func(u string) string {
		return `{"provider":"fake","url":"` + u + `","sig":"` + ts.box.Sign(candidateCoverSigContext, "series", "1", "fake", u) + `"}`
	}
	admin.header.Set("Content-Type", "application/json")
	defer admin.header.Del("Content-Type")
	admin.mustDo("PUT", "/api/v1/series/1/cover", putURL("http://127.0.0.1/x.png"), http.StatusBadRequest)
	enableFake(t, admin)
	admin.mustDo("PUT", "/api/v1/series/1/cover", putURL("http://127.0.0.1/x.png"), http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/series/1/cover", putURL("ftp://example.com/x.png"), http.StatusBadRequest)
	// No, a wrong or a foreign signature: refused before anything is fetched.
	for _, body := range []string{
		`{"provider":"fake","url":"http://example.com/x.png"}`,
		`{"provider":"fake","url":"http://example.com/x.png","sig":"00"}`,
		strings.Replace(putURL("http://example.com/x.png"), `"provider":"fake"`, `"provider":"other"`, 1),
		// Signed for series 1, used on book 1.
		putURL("http://example.com/x.png"),
	} {
		path := "/api/v1/series/1/cover"
		if body == putURL("http://example.com/x.png") {
			path = "/api/v1/books/1/cover"
		}
		admin.mustDo("PUT", path, body, http.StatusForbidden)
	}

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

type bannerResp struct {
	Banner struct {
		Version     int64  `json:"version"`
		Source      string `json:"source"`
		BookID      int64  `json:"book_id"`
		CanGenerate bool   `json:"can_generate"`
		Volumes     []struct {
			ID int64 `json:"id"`
		} `json:"volumes"`
	} `json:"banner"`
}

func decodeBanner(t *testing.T, rec *httptest.ResponseRecorder) bannerResp {
	t.Helper()
	var b bannerResp
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return b
}

func TestSeriesBannerUploadRemoveGenerate(t *testing.T) {
	ts, admin, librarian, limited, reader := metadataFixture(t)
	anon := admin.ts.client()
	img := testPNG()
	multi := func() (string, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "banner.png")
		fw.Write(img)
		mw.Close()
		return buf.String(), mw.FormDataContentType()
	}

	// Roles: nobody without a login, no reader, no librarian of another library.
	body, ct := multi()
	for _, c := range []struct{ method, path string }{{"POST", "/api/v1/series/1/banner"}, {"DELETE", "/api/v1/series/1/banner"}, {"POST", "/api/v1/series/1/banner/generate"}} {
		anon.mustDo(c.method, c.path, "", http.StatusUnauthorized)
		reader.mustDo(c.method, c.path, "", http.StatusForbidden)
	}
	limited.header.Set("Content-Type", ct)
	limited.mustDo("POST", "/api/v1/series/2/banner", body, http.StatusNotFound)
	limited.header.Del("Content-Type")

	// Upload as the web UI sends it.
	librarian.header.Set("Content-Type", ct)
	b := decodeBanner(t, librarian.mustDo("POST", "/api/v1/series/1/banner", body, http.StatusOK))
	librarian.header.Del("Content-Type")
	if b.Banner.Source != "upload" || b.Banner.Version == 0 || !b.Banner.CanGenerate {
		t.Fatalf("%+v", b)
	}
	if _, err := os.Stat(library.SeriesBannerPath(ts.data, 1)); err != nil {
		t.Error(err)
	}
	var series struct {
		Series struct {
			Banner       int64  `json:"banner"`
			BannerSource string `json:"banner_source"`
		} `json:"series"`
	}
	json.Unmarshal(librarian.mustDo("GET", "/api/v1/series/1", "", http.StatusOK).Body.Bytes(), &series)
	if series.Series.Banner != b.Banner.Version || series.Series.BannerSource != "upload" {
		t.Errorf("series JSON %+v", series)
	}
	if rec := reader.mustDo("GET", "/api/v1/series/1/banner", "", http.StatusOK); rec.Body.Len() == 0 {
		t.Error("empty picture")
	}

	// Not an image.
	librarian.header.Set("Content-Type", "image/png")
	librarian.mustDo("POST", "/api/v1/series/1/banner", "<html>", http.StatusBadRequest)
	librarian.header.Del("Content-Type")

	// Generate: the volume has no cover yet, then it has; a volume of another series is refused.
	librarian.mustDo("POST", "/api/v1/series/1/banner/generate", `{}`, http.StatusBadRequest)
	librarian.mustDo("POST", "/api/v1/series/1/banner/generate", `{"book_id":2}`, http.StatusBadRequest)
	if err := os.MkdirAll(filepath.Dir(library.BookCoverPath(ts.data, 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(library.BookCoverPath(ts.data, 1), img, 0o644); err != nil {
		t.Fatal(err)
	}
	ts.db.Exec(`UPDATE books SET has_cover = 1 WHERE id = 1`)
	b = decodeBanner(t, librarian.mustDo("POST", "/api/v1/series/1/banner/generate", `{"book_id":1}`, http.StatusOK))
	if b.Banner.Source != "generated" || b.Banner.BookID != 1 || len(b.Banner.Volumes) != 1 {
		t.Fatalf("%+v", b)
	}
	// Book libraries keep the colour fallback.
	librarian.mustDo("POST", "/api/v1/series/2/banner/generate", `{}`, http.StatusBadRequest)

	// Removing an upload falls back at once: here to the picture made from the cover.
	librarian.header.Set("Content-Type", ct)
	librarian.mustDo("POST", "/api/v1/series/1/banner", body, http.StatusOK)
	librarian.header.Del("Content-Type")
	b = decodeBanner(t, librarian.mustDo("DELETE", "/api/v1/series/1/banner", "", http.StatusOK))
	if b.Banner.Source != "generated" {
		t.Errorf("after removal: %+v", b)
	}
	// In a book library there is nothing to fall back to.
	librarian.header.Set("Content-Type", ct)
	librarian.mustDo("POST", "/api/v1/series/2/banner", body, http.StatusOK)
	librarian.header.Del("Content-Type")
	b = decodeBanner(t, librarian.mustDo("DELETE", "/api/v1/series/2/banner", "", http.StatusOK))
	if b.Banner.Source != "" || b.Banner.Version != 0 {
		t.Errorf("book series after removal: %+v", b)
	}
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

func TestSeriesBannerChoose(t *testing.T) {
	ts, admin, librarian, limited, reader := metadataFixture(t)
	anon := admin.ts.client()
	pic := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(testPNG())
	}))
	defer pic.Close()
	ts.meta.AllowPrivateHosts = true
	f := metadatatest.New("wide")
	f.Caps = metadata.Capabilities{Banner: true}
	var asked []string
	f.BannersFn = func(_ context.Context, q metadata.Query) ([]metadata.BannerHit, error) {
		asked = append(asked, q.Title)
		return []metadata.BannerHit{
			{ExternalID: "7", Title: "Berserk", URL: pic.URL + "/a.png"},
			{ExternalID: "8", Title: "Berserk (dup)", URL: pic.URL + "/a.png"},
			{ExternalID: "9", Title: "Other", URL: pic.URL + "/b.png"},
		}, nil
	}
	ts.meta.Registry.Register(f.Factory())
	admin.mustDo("PUT", "/api/v1/metadata/providers/wide", `{"enabled":true}`, http.StatusOK)

	for _, p := range []string{"/banner/candidates", "/banner/candidate-image?provider=wide&token=x"} {
		anon.mustDo("GET", "/api/v1/series/1"+p, "", http.StatusUnauthorized)
		reader.mustDo("GET", "/api/v1/series/1"+p, "", http.StatusForbidden)
	}
	anon.mustDo("POST", "/api/v1/series/1/banner/choose", `{}`, http.StatusUnauthorized)
	reader.mustDo("POST", "/api/v1/series/1/banner/choose", `{}`, http.StatusForbidden)
	limited.mustDo("GET", "/api/v1/series/2/banner/candidates", "", http.StatusNotFound)

	var list struct {
		Items []struct {
			Provider, Title, Token, URL string
			Width, Height               int
		} `json:"items"`
	}
	rec := librarian.mustDo("GET", "/api/v1/series/1/banner/candidates?q=Naruto", "", http.StatusOK)
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 2 || list.Items[0].Width == 0 || list.Items[0].Height == 0 || list.Items[0].Provider != "wide" ||
		!strings.HasPrefix(list.Items[0].URL, "/api/v1/series/1/banner/candidate-image?provider=wide&token=") || len(asked) != 1 || asked[0] != "Naruto" {
		t.Fatalf("%+v asked %v", list, asked)
	}
	librarian.mustDo("GET", list.Items[0].URL, "", http.StatusOK)
	librarian.mustDo("GET", "/api/v1/series/1/banner/candidate-image?provider=wide&token=unknown", "", http.StatusNotFound)
	// An offer belongs to its series.
	librarian.mustDo("GET", strings.Replace(list.Items[0].URL, "series/1/", "series/3/", 1), "", http.StatusNotFound)
	// Only what was offered can be chosen.
	librarian.mustDo("POST", "/api/v1/series/1/banner/choose", `{"provider":"wide","token":"x"}`, http.StatusBadRequest)

	b := decodeBanner(t, librarian.mustDo("POST", "/api/v1/series/1/banner/choose", `{"provider":"wide","token":"`+list.Items[1].Token+`"}`, http.StatusOK))
	if b.Banner.Source != "upload" || b.Banner.Version == 0 {
		t.Fatalf("%+v", b)
	}
	if _, err := os.Stat(library.SeriesBannerPath(ts.data, 1)); err != nil {
		t.Error(err)
	}
	// Without q the title of the series is searched.
	librarian.mustDo("GET", "/api/v1/series/1/banner/candidates", "", http.StatusOK)
	if len(asked) != 2 || asked[1] == "" || asked[1] == "Naruto" {
		t.Errorf("asked %v", asked)
	}
}

// A provider without a match is no error (an empty list); only when every provider failed is the answer an error.
func TestSeriesBannerCandidatesNoMatch(t *testing.T) {
	ts, admin, librarian, _, _ := metadataFixture(t)
	mode := "notfound"
	f := metadatatest.New("wide")
	f.Caps = metadata.Capabilities{Banner: true}
	f.BannersFn = func(context.Context, metadata.Query) ([]metadata.BannerHit, error) {
		if mode == "notfound" {
			return nil, fmt.Errorf("anilist: %w", metadata.ErrNotFound)
		}
		return nil, errors.New("boom")
	}
	ts.meta.Registry.Register(f.Factory())
	admin.mustDo("PUT", "/api/v1/metadata/providers/wide", `{"enabled":true}`, http.StatusOK)

	rec := librarian.mustDo("GET", "/api/v1/series/1/banner/candidates", "", http.StatusOK)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"items":[]}` {
		t.Errorf("no match answered %s", got)
	}
	mode = "failed"
	librarian.mustDo("GET", "/api/v1/series/1/banner/candidates?q=x", "", http.StatusServiceUnavailable)
}

func TestMetadataProposalApplyAndFieldSearch(t *testing.T) {
	ts, admin, librarian, limited, reader := metadataFixture(t)
	f := metadatatest.New("pick")
	f.AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "s1", Title: "Berserk", Summary: "Guts.", SummaryKind: metadata.SummaryPlot,
		Year: 1989, Genres: []string{"Action"}, CoverURLs: []string{"https://example.com/c.jpg"},
		Authors: []metadata.Person{{Name: "Miura", Role: metadata.RoleAuthor}}}, Status: "ongoing"})
	f.SearchSeriesFn = func(_ context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		return []metadata.Candidate{{ExternalID: "s1", Title: q.Title, Year: 1989}}, nil
	}
	ts.meta.Registry.Register(f.Factory())
	reader.mustDo("GET", "/api/v1/series/1/metadata/proposal?provider=pick&id=s1", "", http.StatusForbidden)
	admin.mustDo("PUT", "/api/v1/metadata/providers/pick", `{"enabled":true}`, http.StatusOK)

	var p struct {
		Provider     string
		ProviderName string `json:"provider_name"`
		Values       map[string]any
		SummaryKind  string `json:"summary_kind"`
		CoverURL     string `json:"cover_url"`
	}
	rec := librarian.mustDo("GET", "/api/v1/series/1/metadata/proposal?provider=pick&id=s1", "", http.StatusOK)
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.Values["summary"] != "Guts." || p.Values["year"] != float64(1989) || p.Values["cover"] != true || p.SummaryKind != "plot" ||
		p.CoverURL != "https://example.com/c.jpg" || p.Values["publisher"] != nil || p.Values["status"] != "ongoing" {
		t.Errorf("%s", rec.Body)
	}
	librarian.mustDo("GET", "/api/v1/series/1/metadata/proposal?provider=pick&id=nope", "", http.StatusNotFound)
	librarian.mustDo("GET", "/api/v1/series/1/metadata/proposal?provider=unknown&id=s1", "", http.StatusBadRequest)

	// Apply: only the chosen fields change; the answer is the entry.
	body := `{"provider":"pick","external_id":"s1","take":[{"field":"summary"},{"field":"genres","mode":"add"}],"keep":["status"],"match":false}`
	reader.mustDo("POST", "/api/v1/series/1/metadata/apply", body, http.StatusForbidden)
	limited.mustDo("POST", "/api/v1/series/2/metadata/apply", body, http.StatusNotFound)
	e := decodeEntry(t, librarian.mustDo("POST", "/api/v1/series/1/metadata/apply", body, http.StatusOK))
	if e.Values["summary"] != "Guts." || e.Origins["summary"] != "pick" || e.Origins["genres"] != "pick" || e.Values["year"] != float64(0) {
		t.Errorf("%+v", e)
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_matches WHERE target_id = 1`); n != 0 {
		t.Errorf("match false: %d matches", n)
	}
	librarian.mustDo("POST", "/api/v1/series/1/metadata/apply", `{"provider":"pick","external_id":"s1"}`, http.StatusBadRequest)
	librarian.mustDo("POST", "/api/v1/series/1/metadata/apply", `{"provider":"pick","external_id":"s1","take":[{"field":"isbn"}]}`, http.StatusBadRequest)
	librarian.mustDo("PATCH", "/api/v1/series/1/metadata", `{"locked":{"year":true}}`, http.StatusOK)
	rec = librarian.mustDo("POST", "/api/v1/series/1/metadata/apply", `{"provider":"pick","external_id":"s1","take":[{"field":"year"}]}`, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "locked") {
		t.Errorf("%s", rec.Body)
	}
	librarian.mustDo("POST", "/api/v1/series/1/metadata/apply", `{"provider":"pick","external_id":"s1","take":[{"field":"publisher"}],"match":true}`, http.StatusBadRequest) // provider has none
	librarian.mustDo("POST", "/api/v1/series/1/metadata/apply", `{"provider":"pick","external_id":"s1","take":[{"field":"status"}],"match":true}`, http.StatusOK)
	if got := ts.queryString(t, `SELECT status || ':' || external_id FROM metadata_matches WHERE target_id = 1 AND provider = 'pick'`); got != "confirmed:s1" {
		t.Errorf("match: %q", got)
	}

	// Field search.
	reader.mustDo("GET", "/api/v1/series/1/metadata/field-search?field=year", "", http.StatusForbidden)
	librarian.mustDo("GET", "/api/v1/series/1/metadata/field-search?field=title", "", http.StatusBadRequest)
	librarian.mustDo("GET", "/api/v1/series/1/metadata/field-search?field=year&provider=unknown", "", http.StatusBadRequest)
	var fs struct {
		Field   string
		Current struct {
			Value  any
			Origin string
		}
		Groups []struct {
			Value     any
			Providers int
			Sources   []struct {
				Provider   string
				ExternalID string `json:"external_id"`
			}
		}
		Asked  int
		Failed []any
	}
	rec = librarian.mustDo("GET", "/api/v1/series/1/metadata/field-search?field=year&q=Berserk", "", http.StatusOK)
	if err := json.Unmarshal(rec.Body.Bytes(), &fs); err != nil {
		t.Fatal(err)
	}
	if fs.Field != "year" || fs.Asked != 1 || len(fs.Groups) != 1 || fs.Groups[0].Value != float64(1989) || fs.Groups[0].Providers != 1 ||
		fs.Groups[0].Sources[0].ExternalID != "s1" || fs.Failed == nil || fs.Current.Origin != "" {
		t.Errorf("%s", rec.Body)
	}
}
