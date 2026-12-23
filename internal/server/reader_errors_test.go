package server

import (
	"image/color"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

// The answers of the comic page handlers when a page or an archive cannot be read.
func TestReaderPageErrors(t *testing.T) {
	ts, _, reader, dir := readerFixture(t)
	expect := func(path string, code int, msg string) {
		t.Helper()
		rec := reader.mustDo("GET", path, "", code)
		if got := strings.TrimSpace(rec.Body.String()); got != `{"error":"`+msg+`"}` {
			t.Errorf("%s: %s", path, got)
		}
		if rec.Header().Get("ETag") != "" {
			t.Errorf("%s: error with ETag", path)
		}
	}
	expect("/api/v1/books/3/pages", http.StatusBadRequest, "not a comic archive")
	expect("/api/v1/books/3/pages/1", http.StatusBadRequest, "not a comic archive")
	expect("/api/v1/books/3/pages/1/thumb", http.StatusBadRequest, "not a comic archive")
	// The page number of /pages/{n} is checked before the book, the one of the thumbnail after it.
	expect("/api/v1/books/99/pages/x", http.StatusNotFound, "page not found")
	expect("/api/v1/books/99/pages/x/thumb", http.StatusNotFound, "book not found")
	for _, id := range []string{"1", "2"} {
		expect("/api/v1/books/"+id+"/pages/4", http.StatusNotFound, "page not found")
		expect("/api/v1/books/"+id+"/pages/x", http.StatusNotFound, "page not found")
		expect("/api/v1/books/"+id+"/pages/4/thumb", http.StatusNotFound, "page not found")
		expect("/api/v1/books/"+id+"/pages/x/thumb", http.StatusNotFound, "page not found")
	}

	// A page revalidates without the archive being opened.
	for _, id := range []string{"1", "2"} {
		etag := reader.mustDo("GET", "/api/v1/books/"+id+"/pages/1", "", 200).Header().Get("ETag")
		reader.header.Set("If-None-Match", etag)
		rec := reader.mustDo("GET", "/api/v1/books/"+id+"/pages/1", "", http.StatusNotModified)
		reader.header.Del("If-None-Match")
		if rec.Header().Get("ETag") != etag {
			t.Errorf("book %s: 304 without ETag", id)
		}
	}
	// An extracted page that vanished from the cache.
	if err := os.Remove(filepath.Join(ts.data, "cache", "pages", "2", "0002.img")); err != nil {
		t.Fatal(err)
	}
	expect("/api/v1/books/2/pages/2", http.StatusNotFound, "page not found")
	expect("/api/v1/books/2/pages/2/thumb", http.StatusNotFound, "page not found")

	// Broken archives.
	broken := map[string]string{
		"1": mediatest.Write(t, dir, "broken.cbz", []byte("not a zip")),
		"2": mediatest.Write(t, dir, "broken.cbr", []byte("not a rar")),
	}
	for id, p := range broken {
		if _, err := ts.db.Exec(`UPDATE books SET path = ? WHERE id = ?`, p, id); err != nil {
			t.Fatal(err)
		}
		for _, suffix := range []string{"/pages", "/pages/1", "/pages/1/thumb"} {
			expect("/api/v1/books/"+id+suffix, http.StatusUnprocessableEntity, "cannot read the archive")
		}
	}

	// A page that is no image has no size and no thumbnail, but is served.
	bad := mediatest.Write(t, dir, "e.cbz", mediatest.Zip(
		mediatest.File{Name: "1.png", Data: []byte("plain text")},
		mediatest.File{Name: "2.png", Data: mediatest.PNG(10, 20, color.Black)}))
	if _, err := ts.db.Exec(`UPDATE books SET path = ? WHERE id = 1`, bad); err != nil {
		t.Fatal(err)
	}
	if got := reader.mustDo("GET", "/api/v1/books/1/pages", "", 200).Body.String(); !strings.Contains(got, `{"n":1,"width":0,"height":0}`) {
		t.Errorf("pages: %s", got)
	}
	if rec := reader.mustDo("GET", "/api/v1/books/1/pages/1", "", 200); rec.Header().Get("Content-Type") != "image/png" {
		t.Errorf("type by name: %v", rec.Header())
	}
	expect("/api/v1/books/1/pages/1/thumb", http.StatusNotFound, "page not found")

	// The book file is gone.
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"/file", "/pages", "/pages/1", "/pages/1/thumb"} {
		expect("/api/v1/books/1"+suffix, http.StatusNotFound, "file not found")
	}
}
