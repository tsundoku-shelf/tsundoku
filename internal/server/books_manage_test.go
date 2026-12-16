package server

import (
	"context"
	"encoding/json"
	"image/color"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"github.com/tsundoku-shelf/tsundoku/internal/writeback"
)

func cbzOf(pages int) []byte {
	var files []mediatest.File
	for i := range pages {
		files = append(files, mediatest.File{Name: string(rune('a'+i)) + ".png", Data: mediatest.PNG(8, 8, color.RGBA{30, 60, 200, 255})})
	}
	return mediatest.Zip(files...)
}

// manageFixture has a real manga library on disk (mode as given), scanned, and one user per role.
func manageFixture(t *testing.T, mode string) (ts *testServer, root string, admin, librarian, reader *client) {
	t.Helper()
	ts = newTestServer(t)
	admin = ts.admin()
	root = t.TempDir()
	mediatest.Write(t, root, "Saga/Saga v01.cbz", cbzOf(1))
	mediatest.Write(t, root, "Saga/Saga v02.cbz", cbzOf(2))
	mediatest.Write(t, root, "Lone Wolf/Lone Wolf v01.cbz", cbzOf(1))
	exec(t, ts, `INSERT INTO libraries (id, name, root_path, kind, mode) VALUES (1, 'Manga', '`+root+`', 'manga', '`+mode+`')`)
	if err := ts.scans.ScanNow(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	mk := func(name, role string) *client {
		admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"`+name+`","password":"a long password for `+name+`","role":"`+role+`","library_ids":[1]}`, http.StatusCreated)
		return ts.login(name, "a long password for "+name)
	}
	return ts, root, admin, mk("librarian", "librarian"), mk("reader", "reader")
}

func idOf(t *testing.T, ts *testServer, title string) int64 {
	t.Helper()
	var id int64
	if err := ts.db.QueryRow(`SELECT id FROM books WHERE title = ?`, title).Scan(&id); err != nil {
		t.Fatalf("book %q: %v", title, err)
	}
	return id
}

func TestBookManageRoles(t *testing.T) {
	ts, root, admin, librarian, reader := manageFixture(t, "managed")
	anon := ts.client()
	id := idOf(t, ts, "Saga v01")
	path := "/api/v1/books/" + itoa(id)
	calls := []struct{ method, path, body string }{
		{"PUT", path + "/series", `{"new_title":"X"}`},
		{"DELETE", path, ""},
		{"GET", "/api/v1/libraries/1/series-picker?q=sa", ""},
	}
	for _, c := range calls {
		anon.mustDo(c.method, c.path, c.body, http.StatusUnauthorized)
		reader.mustDo(c.method, c.path, c.body, http.StatusForbidden)
	}
	if _, err := os.Stat(filepath.Join(root, "Saga", "Saga v01.cbz")); err != nil {
		t.Fatalf("the reader's request touched the file: %v", err)
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM books`); n != 3 {
		t.Fatalf("books = %d", n)
	}
	// Librarians and admins may.
	librarian.mustDo("GET", "/api/v1/libraries/1/series-picker?q=sa", "", http.StatusOK)
	admin.mustDo("PUT", path+"/series", `{"new_title":"Saga","number":1}`, http.StatusOK)
	admin.mustDo("DELETE", "/api/v1/books/9999", "", http.StatusNotFound)
	librarian.mustDo("DELETE", path, "", http.StatusOK)
}

func TestBookManageSeriesAndWriteback(t *testing.T) {
	ts, root, _, librarian, reader := manageFixture(t, "managed")
	ts.meta.Writeback = &writeback.Writer{DB: ts.db, DataDir: ts.data}
	wolf := idOf(t, ts, "Lone Wolf v01")

	// The picker finds series by words of the title and suggests the next number.
	rec := librarian.mustDo("GET", "/api/v1/libraries/1/series-picker?q=sag", "", http.StatusOK)
	var pick struct {
		Items []pickerSeries `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pick); err != nil || len(pick.Items) != 1 || pick.Items[0].Title != "Saga" || pick.Items[0].NextNumber != 3 || pick.Items[0].BookCount != 2 {
		t.Fatalf("%s %v", rec.Body, err)
	}
	var saga int64 = pick.Items[0].ID

	// Wrong input is refused with the name of the field.
	librarian.mustDo("PUT", "/api/v1/books/"+itoa(wolf)+"/series", `{"series_id":`+itoa(saga)+`,"new_title":"x"}`, http.StatusBadRequest)
	librarian.mustDo("PUT", "/api/v1/books/"+itoa(wolf)+"/series", `{"series_id":`+itoa(saga)+`,"number":-1}`, http.StatusBadRequest)
	librarian.mustDo("PUT", "/api/v1/books/"+itoa(wolf)+"/series", `{"series_id":9999}`, http.StatusNotFound)
	reader.mustDo("PUT", "/api/v1/books/"+itoa(wolf)+"/series", `{"series_id":`+itoa(saga)+`}`, http.StatusForbidden)

	rec = librarian.mustDo("PUT", "/api/v1/books/"+itoa(wolf)+"/series", `{"series_id":`+itoa(saga)+`,"number":3}`, http.StatusOK)
	var got struct {
		SeriesID    int64   `json:"series_id"`
		SeriesTitle string  `json:"series_title"`
		Number      float64 `json:"number"`
		OldSeriesID *int64  `json:"old_series_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.SeriesID != saga || got.SeriesTitle != "Saga" || got.Number != 3 || got.OldSeriesID != nil {
		t.Fatalf("%s %v", rec.Body, err)
	}
	// The emptied series is gone, and the book detail shows the new one.
	if n := countRows(t, ts, `SELECT COUNT(*) FROM series WHERE title = 'Lone Wolf'`); n != 0 {
		t.Errorf("the empty series stayed")
	}
	rec = reader.mustDo("GET", "/api/v1/books/"+itoa(wolf), "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"series_title":"Saga"`) || !strings.Contains(rec.Body.String(), `"number":3`) {
		t.Errorf("%s", rec.Body)
	}
	// A write-back job was queued, and running it puts series and number into the file.
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_jobs WHERE kind = 'writeback' AND target_type = 'book' AND target_id = ?`, wolf); n != 1 {
		t.Fatalf("write-back jobs = %d", n)
	}
	if _, err := ts.meta.Writeback.WriteBook(context.Background(), wolf); err != nil {
		t.Fatal(err)
	}
	m, err := media.Read(filepath.Join(root, "Lone Wolf", "Lone Wolf v01.cbz"), media.Format("cbz"))
	if err != nil || m.Series != "Saga" || m.Number == nil || *m.Number != 3 {
		t.Fatalf("file: %+v %v", m, err)
	}
	// A forced scan reads the rewritten file (our own write) and the choice stays.
	if err := ts.scans.ScanNow(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM books WHERE id = ? AND series_id = ? AND number = 3 AND series_manual = 1`, wolf, saga); n != 1 {
		t.Errorf("the series did not survive the scan")
	}
}

func TestBookManageDeleteManaged(t *testing.T) {
	ts, root, _, librarian, reader := manageFixture(t, "managed")
	id := idOf(t, ts, "Saga v01")
	rec := librarian.mustDo("DELETE", "/api/v1/books/"+itoa(id), "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"file":"trashed"`) || !strings.Contains(rec.Body.String(), `"series_id":`) {
		t.Errorf("%s", rec.Body)
	}
	if _, err := os.Stat(filepath.Join(root, "Saga", "Saga v01.cbz")); !os.IsNotExist(err) {
		t.Errorf("the file is still in the library: %v", err)
	}
	if matches, _ := filepath.Glob(filepath.Join(ts.data, "trash", "1", "*", "Saga v01.cbz")); len(matches) != 1 {
		t.Errorf("trash: %v", matches)
	}
	reader.mustDo("GET", "/api/v1/books/"+itoa(id), "", http.StatusNotFound)
	librarian.mustDo("DELETE", "/api/v1/books/"+itoa(id), "", http.StatusNotFound)
}

func TestBookManageDeleteReadOnlyKeepsFileHidden(t *testing.T) {
	ts, root, _, librarian, reader := manageFixture(t, "readonly")
	id := idOf(t, ts, "Saga v01")
	reader.mustDo("DELETE", "/api/v1/books/"+itoa(id), "", http.StatusForbidden)
	rec := librarian.mustDo("DELETE", "/api/v1/books/"+itoa(id), "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"file":"kept"`) {
		t.Errorf("%s", rec.Body)
	}
	file := filepath.Join(root, "Saga", "Saga v01.cbz")
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("a read-only library's file must stay: %v", err)
	}
	if err := ts.scans.ScanNow(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM books WHERE title = 'Saga v01'`); n != 0 {
		t.Error("the scan brought the book back")
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM books`); n != 2 {
		t.Errorf("books = %d, want the 2 others", n)
	}
}
