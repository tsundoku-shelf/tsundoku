package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

// readerFixture has library 1 (comic, with a CBZ, a CBR and an EPUB-ish file) and library 2 (book,
// not accessible to the "reader" user).
func readerFixture(t *testing.T) (ts *testServer, admin, reader *client, dir string) {
	t.Helper()
	ts = newTestServer(t)
	admin = ts.admin()
	dir = t.TempDir()
	pages := []mediatest.File{
		{Name: "p10.png", Data: mediatest.PNG(30, 40, color.Black)},
		{Name: "p2.png", Data: mediatest.PNG(20, 10, color.White)},
		{Name: "p1.png", Data: mediatest.PNG(10, 20, color.Black)},
		{Name: "notes.txt", Data: []byte("x")},
	}
	cbz := mediatest.Write(t, dir, "a.cbz", mediatest.Zip(pages...))
	cbr := mediatest.Write(t, dir, "b.cbr", mediatest.RAR(pages...))
	epub := mediatest.Write(t, dir, "c.epub", []byte("0123456789"))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := ts.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	epub2 := mediatest.Write(t, dir, "d.epub", []byte("abc"))
	exec(`INSERT INTO libraries (name, root_path, kind) VALUES ('comics', '/lib/c', 'comic'), ('novels', '/lib/n', 'book')`)
	exec(`INSERT INTO series (id, library_id, title) VALUES (1, 1, 'Saga')`)
	for i, b := range []struct {
		path, format string
		lib          int
		series       any
	}{{cbz, "cbz", 1, 1}, {cbr, "cbr", 1, nil}, {epub, "epub", 1, nil}, {epub2, "epub", 2, nil}} {
		exec(`INSERT INTO books (id, series_id, library_id, path, format, title, size_bytes) VALUES (?, ?, ?, ?, ?, ?, 1)`,
			i+1, b.series, b.lib, b.path, b.format, "Book "+b.format)
	}
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password","role":"reader","library_ids":[1]}`, http.StatusCreated)
	reader = ts.login("reader", "reader password")
	return
}

func TestReaderFileRange(t *testing.T) {
	ts, _, reader, _ := readerFixture(t)
	_ = ts
	rec := reader.mustDo("GET", "/api/v1/books/3/file", "", 200)
	if rec.Body.String() != "0123456789" || rec.Header().Get("Content-Type") != "application/epub+zip" ||
		rec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Errorf("file: %q %v", rec.Body, rec.Header())
	}
	req := httptestRequest(reader, "/api/v1/books/3/file", "bytes=2-4")
	if req.Code != http.StatusPartialContent || req.Body.String() != "234" {
		t.Errorf("range: %d %q", req.Code, req.Body)
	}
	reader.mustDo("GET", "/api/v1/books/4/file", "", http.StatusNotFound)
	reader.mustDo("GET", "/api/v1/books/4/pages", "", http.StatusNotFound)
	reader.mustDo("PUT", "/api/v1/books/4/progress", `{"locator":"1","percent":0.1}`, http.StatusNotFound)
	reader.mustDo("GET", "/api/v1/books/3/pages", "", http.StatusBadRequest)
}

func httptestRequest(c *client, path, rng string) *httptest.ResponseRecorder {
	c.header.Set("Range", rng)
	defer c.header.Del("Range")
	return c.do("GET", path, "")
}

func TestReaderPages(t *testing.T) {
	_, admin, reader, _ := readerFixture(t)
	for _, id := range []string{"1", "2"} { // CBZ (random access) and CBR (extracted to disk)
		for range 2 { // second time served from the cache
			var out struct {
				Pages []struct{ N, Width, Height int } `json:"pages"`
			}
			if err := json.Unmarshal(reader.mustDo("GET", "/api/v1/books/"+id+"/pages", "", 200).Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			// natural order: p1, p2, p10
			want := [][2]int{{10, 20}, {20, 10}, {30, 40}}
			if len(out.Pages) != 3 {
				t.Fatalf("book %s: %+v", id, out)
			}
			for i, p := range out.Pages {
				if p.N != i+1 || p.Width != want[i][0] || p.Height != want[i][1] {
					t.Errorf("book %s page %d: %+v", id, i, p)
				}
			}
		}
		rec := reader.mustDo("GET", "/api/v1/books/"+id+"/pages/3", "", 200)
		if rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("ETag") == "" ||
			!strings.Contains(rec.Header().Get("Cache-Control"), "max-age=86400") {
			t.Errorf("page headers: %v", rec.Header())
		}
		if dimsOf(rec.Body.Bytes()) != (pageDim{30, 40}) {
			t.Errorf("book %s page 3 is not p10.png", id)
		}
		reader.mustDo("GET", "/api/v1/books/"+id+"/pages/4", "", http.StatusNotFound)
		reader.mustDo("GET", "/api/v1/books/"+id+"/pages/0", "", http.StatusNotFound)
	}
	// Cache files use index names only.
	if _, err := os.Stat(filepath.Join(admin.ts.data, "cache", "pages", "2", "0001.img")); err != nil {
		t.Errorf("extracted page missing: %v", err)
	}
}

func TestReaderThumb(t *testing.T) {
	_, _, reader, _ := readerFixture(t)
	for _, id := range []string{"1", "2"} {
		url := "/api/v1/books/" + id + "/pages/3/thumb"
		rec := reader.mustDo("GET", url, "", 200)
		cfg, format, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if err != nil || format != "jpeg" || cfg.Width > 160 || cfg.Width == 0 {
			t.Fatalf("book %s thumb: %v %q %+v", id, err, format, cfg)
		}
		etag := rec.Header().Get("ETag")
		if !strings.Contains(etag, "thumb") || !strings.Contains(rec.Header().Get("Cache-Control"), "max-age=86400") ||
			!strings.Contains(rec.Header().Get("Cache-Control"), "private") {
			t.Errorf("thumb headers: %v", rec.Header())
		}
		file := filepath.Join(reader.ts.data, "cache", "pages", id, "thumbs", "0003.jpg")
		if _, err := os.Stat(file); err != nil {
			t.Fatalf("thumb not cached: %v", err)
		}
		// Second request comes from disk: replace the cached file and see it served.
		if err := os.WriteFile(file, []byte("cached"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := reader.mustDo("GET", url, "", 200).Body.String(); got != "cached" {
			t.Errorf("book %s: second thumb not from cache", id)
		}
		reader.header.Set("If-None-Match", etag)
		reader.mustDo("GET", url, "", http.StatusNotModified)
		reader.header.Del("If-None-Match")
		reader.mustDo("GET", "/api/v1/books/"+id+"/pages/4/thumb", "", http.StatusNotFound)
		reader.mustDo("GET", "/api/v1/books/"+id+"/pages/0/thumb", "", http.StatusNotFound)
	}
	reader.mustDo("GET", "/api/v1/books/4/pages/1/thumb", "", http.StatusNotFound)
}

func TestReaderCacheTrim(t *testing.T) {
	ts, admin, _, _ := readerFixture(t)
	api := newReaderAPI(ts.db, ts.data)
	api.cacheLimit = 1
	for _, id := range []int64{1, 2} {
		b := readerBook{id: id, format: "cbz"}
		st := admin
		_ = st
		var p string
		_ = ts.db.QueryRow(`SELECT path FROM books WHERE id = ?`, id).Scan(&p)
		b.path = p
		if id == 2 {
			b.format = "cbr"
		}
		fi, _ := os.Stat(p)
		if _, err := api.ensureMeta(b, fi); err != nil {
			t.Fatal(err)
		}
	}
	// Limit 1 byte: everything but the newest book is gone.
	if _, err := os.Stat(api.bookDir(1)); !os.IsNotExist(err) {
		t.Errorf("book 1 should be evicted: %v", err)
	}
	if _, err := os.Stat(api.bookDir(2)); err != nil {
		t.Errorf("book 2 should stay: %v", err)
	}
}

func TestReaderProgressUpdatedAt(t *testing.T) {
	ts, _, reader, _ := readerFixture(t)
	get := func() bookProgressJSON {
		var p bookProgressJSON
		json.Unmarshal(reader.mustDo("GET", "/api/v1/books/1/progress", "", 200).Body.Bytes(), &p)
		return p
	}
	for _, bad := range []string{"yesterday", "2024-01-02 03:04:05", ""} {
		reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"1","percent":0.1,"updated_at":"`+bad+`"}`, http.StatusBadRequest)
	}
	// A reading from the past is stored with its own time, in the format of the column.
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"5","percent":0.5,"updated_at":"2030-01-01T10:00:00+02:00"}`, http.StatusNoContent)
	// A first row is created even from an old time.
	reader.mustDo("DELETE", "/api/v1/books/1/progress", "", http.StatusNoContent)
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"5","percent":0.5,"updated_at":"2020-01-01T10:00:00+02:00"}`, http.StatusNoContent)
	if p := get(); p.Locator != "5" || p.UpdatedAt != "2020-01-01 08:00:00" {
		t.Fatalf("stored: %+v", p)
	}
	// An older reading never replaces a newer one ...
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"2","percent":0.2,"updated_at":"2019-12-31T23:00:00Z"}`, http.StatusNoContent)
	if p := get(); p.Locator != "5" {
		t.Errorf("stale position won: %+v", p)
	}
	// ... a newer one does ...
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"7","percent":0.7,"updated_at":"2020-01-02T00:00:00Z"}`, http.StatusNoContent)
	if p := get(); p.Locator != "7" || p.UpdatedAt != "2020-01-02 00:00:00" {
		t.Errorf("newer position lost: %+v", p)
	}
	// ... and a time in the future is clamped to now.
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"8","percent":0.8,"updated_at":"2999-01-01T00:00:00Z"}`, http.StatusNoContent)
	p := get()
	at, err := time.Parse("2006-01-02 15:04:05", p.UpdatedAt)
	if p.Locator != "8" || err != nil || time.Since(at) > time.Minute || time.Until(at) > time.Minute {
		t.Errorf("clamped: %+v", p)
	}
	// Without updated_at the position is saved as before, whatever is stored.
	ts.db.Exec(`UPDATE read_progress SET updated_at = '2999-01-01 00:00:00'`)
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"9","percent":0.9}`, http.StatusNoContent)
	if p := get(); p.Locator != "9" {
		t.Errorf("plain save refused: %+v", p)
	}
}

func TestReaderProgress(t *testing.T) {
	_, _, reader, _ := readerFixture(t)
	if got := strings.TrimSpace(reader.mustDo("GET", "/api/v1/books/1/progress", "", 200).Body.String()); got != "null" {
		t.Errorf("no progress: %s", got)
	}
	for _, bad := range []string{`{"locator":"","percent":0.5}`, `{"locator":"1","percent":1.5}`, `{"locator":"1","percent":-0.1}`,
		`{"locator":"1"}`, `{"locator":"` + strings.Repeat("x", 2049) + `","percent":0.5}`} {
		reader.mustDo("PUT", "/api/v1/books/1/progress", bad, http.StatusBadRequest)
	}
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"2","percent":0.25}`, http.StatusNoContent)
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"3","percent":0.5}`, http.StatusNoContent)
	var p bookProgressJSON
	json.Unmarshal(reader.mustDo("GET", "/api/v1/books/1/progress", "", 200).Body.Bytes(), &p)
	if p.Locator != "3" || p.Percent != 0.5 || p.Completed || p.UpdatedAt == "" {
		t.Errorf("progress: %+v", p)
	}
	if body := reader.mustDo("GET", "/api/v1/books/continue", "", 200).Body.String(); !strings.Contains(body, `"percent":0.5`) {
		t.Errorf("continue: %s", body)
	}
	// Finishing removes the book from "continue"; completed defaults to percent >= 0.999.
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"9","percent":1}`, http.StatusNoContent)
	json.Unmarshal(reader.mustDo("GET", "/api/v1/books/1/progress", "", 200).Body.Bytes(), &p)
	if !p.Completed {
		t.Errorf("not completed: %+v", p)
	}
	if body := strings.TrimSpace(reader.mustDo("GET", "/api/v1/books/continue", "", 200).Body.String()); body != "[]" {
		t.Errorf("continue after finish: %s", body)
	}
	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"9","percent":1,"completed":false}`, http.StatusNoContent)
	if body := reader.mustDo("GET", "/api/v1/books/continue", "", 200).Body.String(); !strings.Contains(body, `"id":1`) {
		t.Errorf("continue with completed=false: %s", body)
	}
	reader.mustDo("DELETE", "/api/v1/books/1/progress", "", http.StatusNoContent)
	if got := strings.TrimSpace(reader.mustDo("GET", "/api/v1/books/1/progress", "", 200).Body.String()); got != "null" {
		t.Errorf("after delete: %s", got)
	}
}

func TestReaderSettings(t *testing.T) {
	_, _, reader, _ := readerFixture(t)
	get := func(path string) map[string]any {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal(reader.mustDo("GET", path, "", 200).Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := get("/api/v1/reader/settings?book=1")
	if m["type"] != "comics" || m["series_id"] != float64(1) || m["type_settings"] != nil || m["series_settings"] != nil || m["book_settings"] != nil {
		t.Errorf("empty: %v", m)
	}
	reader.mustDo("PUT", "/api/v1/reader/settings/type:comics", `{"fit":"width"}`, http.StatusNoContent)
	reader.mustDo("PUT", "/api/v1/reader/settings/series:1", `{"direction":"rtl"}`, http.StatusNoContent)
	reader.mustDo("PUT", "/api/v1/reader/settings/book:1", `{ "zoom": 2 }`, http.StatusNoContent)
	reader.mustDo("PUT", "/api/v1/reader/settings/book:1", `{"zoom":3}`, http.StatusNoContent) // replaces
	m = get("/api/v1/reader/settings?book=1")
	if m["type_settings"].(map[string]any)["fit"] != "width" || m["series_settings"].(map[string]any)["direction"] != "rtl" ||
		m["book_settings"].(map[string]any)["zoom"] != float64(3) {
		t.Errorf("merged: %v", m)
	}
	m = get("/api/v1/reader/settings")
	if m["comics"] == nil || m["books"] != nil || m["manga"] != nil {
		t.Errorf("types: %v", m)
	}
	for _, scope := range []string{"type:novels", "global", "series:x", "book:", "book:01", "type:"} {
		reader.mustDo("PUT", "/api/v1/reader/settings/"+scope, `{}`, http.StatusBadRequest)
	}
	for _, body := range []string{`[]`, `null`, `"x"`, `{`, `{"a":"` + strings.Repeat("x", 17000) + `"}`} {
		reader.mustDo("PUT", "/api/v1/reader/settings/type:books", body, http.StatusBadRequest)
	}
	reader.mustDo("PUT", "/api/v1/reader/settings/book:4", `{}`, http.StatusNotFound)
	reader.mustDo("PUT", "/api/v1/reader/settings/series:99", `{}`, http.StatusNotFound)
	reader.mustDo("GET", "/api/v1/reader/settings?book=4", "", http.StatusNotFound)
	reader.mustDo("DELETE", "/api/v1/reader/settings/book:1", "", http.StatusNoContent)
	if get("/api/v1/reader/settings?book=1")["book_settings"] != nil {
		t.Error("book settings not deleted")
	}
}

var _ = color.Black

func TestMarkBookRead(t *testing.T) {
	ts, _, reader, _ := readerFixture(t)
	get := func() bookProgressJSON {
		var p bookProgressJSON
		json.Unmarshal(reader.mustDo("GET", "/api/v1/books/1/progress", "", 200).Body.Bytes(), &p)
		return p
	}
	reader.mustDo("PUT", "/api/v1/books/1/read", `{}`, http.StatusBadRequest)
	reader.mustDo("PUT", "/api/v1/books/4/read", `{"read":true}`, http.StatusNotFound)

	// Unread without a row does not create one.
	if got := strings.TrimSpace(reader.mustDo("PUT", "/api/v1/books/1/read", `{"read":false}`, 200).Body.String()); got != "null" {
		t.Errorf("unread without row: %s", got)
	}

	reader.mustDo("PUT", "/api/v1/books/1/progress", `{"locator":"3","percent":0.5}`, http.StatusNoContent)
	var p bookProgressJSON
	json.Unmarshal(reader.mustDo("PUT", "/api/v1/books/1/read", `{"read":true}`, 200).Body.Bytes(), &p)
	if !p.Completed || p.Percent != 1 || p.Locator != "3" {
		t.Errorf("read: %+v", p)
	}
	if g := get(); g != p {
		t.Errorf("get after read: %+v", g)
	}
	// An already finished book is not touched again.
	ts.db.Exec(`UPDATE read_progress SET updated_at = '2000-01-01 00:00:00'`)
	reader.mustDo("PUT", "/api/v1/books/1/read", `{"read":true}`, 200)
	if g := get(); g.UpdatedAt != "2000-01-01 00:00:00" {
		t.Errorf("updated_at bumped: %+v", g)
	}

	json.Unmarshal(reader.mustDo("PUT", "/api/v1/books/1/read", `{"read":false}`, 200).Body.Bytes(), &p)
	if p.Completed || p.Percent != 0 || p.Locator != "" || p.UpdatedAt == "2000-01-01 00:00:00" {
		t.Errorf("unread: %+v", p)
	}
	if body := strings.TrimSpace(reader.mustDo("GET", "/api/v1/books/continue", "", 200).Body.String()); body != "[]" {
		t.Errorf("continue after unread: %s", body)
	}
	// Marking read without a row inserts one with an empty locator.
	reader.mustDo("DELETE", "/api/v1/books/1/progress", "", http.StatusNoContent)
	json.Unmarshal(reader.mustDo("PUT", "/api/v1/books/1/read", `{"read":true}`, 200).Body.Bytes(), &p)
	if !p.Completed || p.Percent != 1 || p.Locator != "" {
		t.Errorf("read without row: %+v", p)
	}
}

func TestMarkSeriesRead(t *testing.T) {
	ts, admin, reader, dir := readerFixture(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := ts.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Two more volumes in series 1, one of them in a library the reader cannot see.
	exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (3, 'hidden', '/lib/h', 'comic')`)
	exec(`INSERT INTO books (id, series_id, library_id, path, format, title, size_bytes) VALUES
		(10, 1, 1, ?, 'cbz', 'Vol 2', 1), (11, 1, 3, ?, 'cbz', 'Vol 3 hidden', 1)`, dir+"/x.cbz", dir+"/y.cbz")
	reader.mustDo("PUT", "/api/v1/books/10/progress", `{"locator":"2","percent":0.3}`, http.StatusNoContent)

	changed := func(c *client, id, body string, want int) int {
		var out struct{ Changed int }
		json.Unmarshal(c.mustDo("PUT", "/api/v1/series/"+id+"/read", body, want).Body.Bytes(), &out)
		return out.Changed
	}
	if n := changed(reader, "1", `{"read":true}`, 200); n != 2 {
		t.Errorf("changed: %d", n)
	}
	if n := changed(reader, "1", `{"read":true}`, 200); n != 0 {
		t.Errorf("second call changed: %d", n)
	}
	var cnt int
	ts.db.QueryRow(`SELECT COUNT(*) FROM read_progress WHERE completed = 1 AND book_id IN (1, 10, 11)`).Scan(&cnt)
	if cnt != 2 {
		t.Errorf("completed rows: %d (hidden book must stay untouched)", cnt)
	}
	if n := changed(reader, "1", `{"read":false}`, 200); n != 2 {
		t.Errorf("unread changed: %d", n)
	}
	if n := changed(reader, "1", `{"read":false}`, 200); n != 0 {
		t.Errorf("second unread changed: %d", n)
	}
	if body := strings.TrimSpace(reader.mustDo("GET", "/api/v1/books/continue", "", 200).Body.String()); body != "[]" {
		t.Errorf("continue after series unread: %s", body)
	}
	changed(reader, "1", `{}`, http.StatusBadRequest)
	changed(reader, "99", `{"read":true}`, http.StatusNotFound)

	// A series in a library the user cannot access is a 404.
	exec(`INSERT INTO series (id, library_id, title) VALUES (2, 3, 'Hidden')`)
	changed(reader, "2", `{"read":true}`, http.StatusNotFound)
	if n := changed(admin, "2", `{"read":true}`, 200); n != 0 {
		t.Errorf("empty series changed: %d", n)
	}
}

func TestSeriesReadPreviousAndRestore(t *testing.T) {
	ts, admin, reader, dir := readerFixture(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := ts.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (3, 'hidden', '/lib/h', 'comic')`)
	exec(`INSERT INTO books (id, series_id, library_id, path, format, title, number, size_bytes) VALUES
		(10, 1, 1, ?, 'cbz', 'Vol 2', 2, 1), (11, 1, 3, ?, 'cbz', 'Vol 3 hidden', 3, 1), (12, 1, 1, ?, 'cbz', 'Vol 4', 4, 1)`,
		dir+"/x.cbz", dir+"/y.cbz", dir+"/z.cbz")
	exec(`UPDATE books SET number = 1 WHERE id = 1`)
	reader.mustDo("PUT", "/api/v1/books/10/progress", `{"locator":"2","percent":0.3}`, http.StatusNoContent)
	reader.mustDo("PUT", "/api/v1/books/12/read", `{"read":true}`, 200)
	// Another user's progress: the admin, on the same volumes.
	admin.mustDo("PUT", "/api/v1/books/10/progress", `{"locator":"9","percent":0.9}`, http.StatusNoContent)

	progress := func() []float64 {
		t.Helper()
		var out struct {
			Items []struct {
				Series *struct {
					ID             int64     `json:"id"`
					VolumeProgress []float64 `json:"volume_progress"`
				} `json:"series"`
			} `json:"items"`
		}
		json.Unmarshal(reader.mustDo("GET", "/api/v1/libraries/1/items", "", 200).Body.Bytes(), &out)
		for _, it := range out.Items {
			if it.Series != nil && it.Series.ID == 1 {
				return it.Series.VolumeProgress
			}
		}
		t.Fatal("series missing")
		return nil
	}
	if got := progress(); !slices.Equal(got, []float64{0, 0.3, 1}) {
		t.Errorf("volume_progress: %v", got)
	}

	mark := func(read string) []progressState {
		t.Helper()
		var out struct {
			Previous []progressState `json:"previous"`
		}
		body := reader.mustDo("PUT", "/api/v1/series/1/read", `{"read":`+read+`}`, 200).Body
		if !strings.Contains(body.String(), `"previous":[`) {
			t.Errorf("previous must be an array: %s", body.String())
		}
		json.Unmarshal(body.Bytes(), &out)
		return out.Previous
	}
	prev := mark("true")
	want := []progressState{{BookID: 1}, {BookID: 10, Locator: "2", Percent: 0.3}}
	if !slices.Equal(prev, want) {
		t.Errorf("previous on read: %+v", prev)
	}
	if again := mark("true"); len(again) != 0 {
		t.Errorf("previous without changes: %+v", again)
	}
	if got := progress(); !slices.Equal(got, []float64{1, 1, 1}) {
		t.Errorf("volume_progress after read: %v", got)
	}

	exec(`UPDATE read_progress SET updated_at = '2000-01-01 00:00:00'`)
	items, _ := json.Marshal(map[string]any{"items": append(prev,
		progressState{BookID: 11, Locator: "1", Percent: 0.5}, progressState{BookID: 999, Percent: 1})})
	reader.mustDo("PUT", "/api/v1/progress/restore", string(items), http.StatusNoContent)
	if got := progress(); !slices.Equal(got, []float64{0, 0.3, 1}) {
		t.Errorf("volume_progress after restore: %v", got)
	}
	var p bookProgressJSON
	json.Unmarshal(reader.mustDo("GET", "/api/v1/books/10/progress", "", 200).Body.Bytes(), &p)
	if p.Locator != "2" || p.Percent != 0.3 || p.Completed || p.UpdatedAt == "2000-01-01 00:00:00" {
		t.Errorf("restored: %+v", p)
	}
	var n int
	ts.db.QueryRow(`SELECT COUNT(*) FROM read_progress WHERE book_id IN (11, 999)`).Scan(&n)
	if n != 0 {
		t.Errorf("invisible or unknown books got %d rows", n)
	}
	json.Unmarshal(admin.mustDo("GET", "/api/v1/books/10/progress", "", 200).Body.Bytes(), &p)
	if p.Locator != "9" || p.Percent != 0.9 || p.UpdatedAt != "2000-01-01 00:00:00" {
		t.Errorf("other user's progress touched: %+v", p)
	}

	// Unread: previous holds only the rows with progress; restoring brings them back.
	prev = mark("false")
	if len(prev) != 2 || prev[0].BookID != 10 || prev[0].Locator != "2" || prev[1].BookID != 12 || !prev[1].Completed {
		t.Errorf("previous on unread: %+v", prev)
	}
	items, _ = json.Marshal(map[string]any{"items": prev})
	reader.mustDo("PUT", "/api/v1/progress/restore", string(items), http.StatusNoContent)
	if got := progress(); !slices.Equal(got, []float64{0, 0.3, 1}) {
		t.Errorf("volume_progress after second restore: %v", got)
	}
	// A state without progress creates no row.
	reader.mustDo("DELETE", "/api/v1/books/1/progress", "", http.StatusNoContent)
	reader.mustDo("PUT", "/api/v1/progress/restore", `{"items":[{"book_id":1,"locator":"","percent":0,"completed":false}]}`, http.StatusNoContent)
	ts.db.QueryRow(`SELECT COUNT(*) FROM read_progress WHERE book_id = 1`).Scan(&n)
	if n != 0 {
		t.Errorf("zero state created a row")
	}

	// Finished on an e-reader at 95 %: marking it read still lifts the percentage, alone and as part of the series.
	for _, path := range []string{"/api/v1/books/10/read", "/api/v1/series/1/read"} {
		reader.mustDo("PUT", "/api/v1/books/10/progress", `{"locator":"9","percent":0.95,"completed":true}`, http.StatusNoContent)
		reader.mustDo("PUT", path, `{"read":true}`, 200)
		json.Unmarshal(reader.mustDo("GET", "/api/v1/books/10/progress", "", 200).Body.Bytes(), &p)
		if p.Percent != 1 || !p.Completed {
			t.Errorf("%s on a completed book below 100 %%: %+v", path, p)
		}
	}

	for _, bad := range []string{
		`{}`, `{"items":[]}`, `{"items":[{"book_id":1,"percent":1.5}]}`,
		`{"items":[{"book_id":1,"percent":1,"locator":"` + strings.Repeat("x", maxLocatorBytes+1) + `"}]}`,
		`{"items":[` + strings.Repeat(`{"book_id":1},`, maxRestoreItems) + `{"book_id":1}]}`,
	} {
		reader.mustDo("PUT", "/api/v1/progress/restore", bad, http.StatusBadRequest)
	}
	// Several hundred items with locators are well within the body limit.
	many := strings.Repeat(`{"book_id":1,"percent":0.5,"completed":false,"locator":"`+strings.Repeat("x", 200)+`"},`, 600)
	reader.mustDo("PUT", "/api/v1/progress/restore", `{"items":[`+strings.TrimSuffix(many, ",")+`]}`, http.StatusNoContent)
}
