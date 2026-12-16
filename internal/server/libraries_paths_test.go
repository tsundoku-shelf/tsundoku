package server

import (
	"encoding/json"
	"image/color"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

func quoteJSON(v ...string) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestLibraryPaths(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	png := mediatest.PNG(40, 60, color.RGBA{1, 2, 3, 255})
	cbz := func() []byte { return mediatest.Zip(mediatest.File{Name: "1.png", Data: png}) }
	r1, r2, r3, other := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	mediatest.Write(t, r1, "Saga/Saga v01.cbz", cbz())
	mediatest.Write(t, r2, "Saga/Saga v02.cbz", mediatest.Zip(mediatest.File{Name: "1.png", Data: mediatest.PNG(30, 30, color.RGBA{9, 9, 9, 255})}))

	type lib struct {
		ID           int64    `json:"id"`
		Name         string   `json:"name"`
		RootPath     string   `json:"root_path"`
		Paths        []string `json:"paths"`
		Kind         string   `json:"kind"`
		Mode         string   `json:"mode"`
		TargetFormat *string  `json:"target_format"`
		Writeback    bool     `json:"writeback"`
		SeriesCount  int      `json:"series_count"`
		BookCount    int      `json:"book_count"`
	}
	get := func(rec interface{ Bytes() []byte }) lib {
		var l lib
		if err := json.Unmarshal(rec.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		return l
	}

	// Validation.
	c.mustDo("POST", "/api/v1/libraries", `{"name":"M","kind":"manga"}`, http.StatusBadRequest)
	c.mustDo("POST", "/api/v1/libraries", `{"name":"M","kind":"manga","paths":[]}`, http.StatusBadRequest)
	c.mustDo("POST", "/api/v1/libraries", `{"name":"M","kind":"manga","paths":["rel"]}`, http.StatusBadRequest)
	c.mustDo("POST", "/api/v1/libraries", `{"name":"M","kind":"manga","paths":[`+strconv.Quote(filepath.Join(r1, "nope"))+`]}`, http.StatusBadRequest)
	c.mustDo("POST", "/api/v1/libraries", `{"name":"M","kind":"manga","paths":`+quoteJSON(r1, filepath.Join(r1, "Saga"))+`}`, http.StatusBadRequest)
	c.mustDo("POST", "/api/v1/libraries", `{"name":"M","kind":"manga","target_format":"epub","paths":`+quoteJSON(r1)+`}`, http.StatusBadRequest)

	// Create with two folders.
	rec := c.mustDo("POST", "/api/v1/libraries", `{"name":"Manga","kind":"manga","paths":`+quoteJSON(r1, r2)+`}`, http.StatusCreated)
	l := get(rec.Body)
	if l.RootPath != r1 || len(l.Paths) != 2 || l.Paths[0] != r1 || l.Paths[1] != r2 {
		t.Fatalf("created: %s", rec.Body)
	}
	ts.scans.Wait()
	rec = c.mustDo("GET", "/api/v1/libraries/"+strconv.FormatInt(l.ID, 10), "", 200)
	if l = get(rec.Body); l.SeriesCount != 1 || l.BookCount != 2 {
		t.Errorf("one series from two same-named folders expected: %s", rec.Body)
	}

	// Overlap with the own folders is fine on PATCH (same library); overlap with other libraries is not.
	c.mustDo("POST", "/api/v1/libraries", `{"name":"Dup","kind":"manga","paths":`+quoteJSON(other, filepath.Join(r2, "Saga"))+`}`, http.StatusConflict)
	c.mustDo("POST", "/api/v1/libraries", `{"name":"Dup","kind":"manga","root_path":`+strconv.Quote(r1)+`}`, http.StatusConflict)
	rec = c.mustDo("POST", "/api/v1/libraries", `{"name":"Second","kind":"book","root_path":`+strconv.Quote(other)+`}`, http.StatusCreated)
	l2 := get(rec.Body)
	if len(l2.Paths) != 1 || l2.Paths[0] != other || l2.RootPath != other {
		t.Errorf("legacy root_path: %s", rec.Body)
	}
	ts.scans.Wait()
	url := "/api/v1/libraries/" + strconv.FormatInt(l.ID, 10)
	rec = c.mustDo("PATCH", url, `{"paths":`+quoteJSON(r1, other)+`}`, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "Second") {
		t.Errorf("conflict should name the other library: %s", rec.Body)
	}
	c.mustDo("PATCH", url, `{"paths":`+quoteJSON(r1, filepath.Join(r1, "Saga"))+`}`, http.StatusBadRequest)
	c.mustDo("PATCH", url, `{"paths":[]}`, http.StatusBadRequest)

	// PATCH of the simple fields.
	c.mustDo("PATCH", url, `{"kind":"book"}`, http.StatusBadRequest)
	rec = c.mustDo("PATCH", url, `{"kind":"manga","name":" Renamed ","mode":"managed","target_format":"CBZ","writeback":false}`, http.StatusOK)
	l = get(rec.Body)
	if l.Name != "Renamed" || l.Mode != "managed" || l.TargetFormat == nil || *l.TargetFormat != "cbz" || l.Writeback {
		t.Errorf("patched: %s", rec.Body)
	}
	c.mustDo("PATCH", url, `{"target_format":"epub"}`, http.StatusBadRequest)
	c.mustDo("PATCH", url, `{"mode":"nope"}`, http.StatusBadRequest)
	c.mustDo("PATCH", url, `{"name":" "}`, http.StatusBadRequest)
	rec = c.mustDo("PATCH", url, `{"target_format":""}`, http.StatusOK)
	if l = get(rec.Body); l.TargetFormat != nil || l.Mode != "managed" {
		t.Errorf("target_format cleared: %s", rec.Body)
	}
	c.mustDo("PATCH", "/api/v1/libraries/999", `{"name":"x"}`, http.StatusNotFound)

	// Changing the folders rescans: dropping the second folder removes its book, a new one adds books.
	mediatest.Write(t, r3, "Berserk/Berserk v01.cbz", cbz())
	rec = c.mustDo("PATCH", url, `{"paths":`+quoteJSON(r3, r1)+`}`, http.StatusOK)
	if l = get(rec.Body); l.RootPath != r3 || len(l.Paths) != 2 || l.Paths[1] != r1 {
		t.Fatalf("paths changed: %s", rec.Body)
	}
	ts.scans.Wait()
	l = get(c.mustDo("GET", url, "", 200).Body)
	if l.SeriesCount != 2 || l.BookCount != 2 {
		t.Errorf("after path change: %+v", l)
	}
	// A reader neither sees the folders nor may change anything.
	var root string
	if err := ts.db.QueryRow(`SELECT root_path FROM libraries WHERE id = ?`, l.ID).Scan(&root); err != nil || root != r3 {
		t.Errorf("root_path follows the first folder: %q %v", root, err)
	}
}

func TestListDirs(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	base := t.TempDir()
	for _, d := range []string{"lib/a", "lib/b", "vol10", "vol2", ".hidden", "@eaDir", "Zeta", "alpha", "parent/lib2"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(base, "file.txt"), nil, 0o644)
	if err := os.Symlink(filepath.Join(base, "vol2"), filepath.Join(base, "link")); err != nil {
		t.Fatal(err)
	}
	mediatest.Write(t, filepath.Join(base, "lib/a"), "S/S v01.cbz", mediatest.Zip(mediatest.File{Name: "1.png", Data: mediatest.PNG(8, 8, color.RGBA{1, 1, 1, 255})}))
	c.mustDo("POST", "/api/v1/libraries", `{"name":"L","kind":"manga","paths":`+quoteJSON(filepath.Join(base, "lib"), filepath.Join(base, "parent/lib2"))+`}`, http.StatusCreated)
	ts.scans.Wait()

	type entry struct {
		Name            string              `json:"name"`
		Path            string              `json:"path"`
		Library         *struct{ ID int64 } `json:"library"`
		InsideLibrary   *struct{ ID int64 } `json:"inside_library"`
		ContainsLibrary *struct{ ID int64 } `json:"contains_library"`
	}
	var out struct {
		Path      string  `json:"path"`
		Parent    *string `json:"parent"`
		Dirs      []entry `json:"dirs"`
		Truncated bool    `json:"truncated"`
	}
	list := func(q string, want int) {
		out.Dirs = nil
		rec := c.mustDo("GET", "/api/v1/fs/dirs"+q, "", want)
		if want == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
	}
	list("?path="+base+"/", 200)
	var names []string
	for _, d := range out.Dirs {
		names = append(names, d.Name)
	}
	if got := strings.Join(names, ","); got != "alpha,lib,link,parent,vol2,vol10,Zeta" {
		t.Errorf("dirs: %s", got)
	}
	if out.Path != base || out.Parent == nil || *out.Parent != filepath.Dir(base) {
		t.Errorf("path/parent: %+v", out)
	}
	for _, d := range out.Dirs {
		switch d.Name {
		case "lib":
			if d.Library == nil || d.Library.ID != 1 || d.InsideLibrary != nil || d.ContainsLibrary != nil {
				t.Errorf("lib: %+v", d)
			}
		case "parent":
			// a parent of a library folder stays browsable: not inside, only contains
			if d.Library != nil || d.InsideLibrary != nil || d.ContainsLibrary == nil || d.ContainsLibrary.ID != 1 {
				t.Errorf("parent contains a library folder: %+v", d)
			}
		default:
			if d.Library != nil || d.InsideLibrary != nil || d.ContainsLibrary != nil {
				t.Errorf("%s: %+v", d.Name, d)
			}
		}
	}
	list("?path="+base+"/lib", 200)
	for _, d := range out.Dirs {
		if d.InsideLibrary == nil || d.Library != nil && d.Name != "a" && d.Name != "b" {
			t.Errorf("inside lib: %+v", d)
		}
	}
	list("?path=/", 200)
	if out.Path != "/" || out.Parent != nil {
		t.Errorf("root: %+v", out)
	}
	list("", 200)
	list("?path=relative", http.StatusBadRequest)
	list("?path="+base+"/file.txt", http.StatusNotFound)
	list("?path="+base+"/missing", http.StatusNotFound)

	c.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"kid","password":"kid password 123","role":"reader"}`, http.StatusCreated)
	reader := ts.login("kid", "kid password 123")
	reader.mustDo("GET", "/api/v1/fs/dirs", "", http.StatusForbidden)
	if rec := reader.mustDo("GET", "/api/v1/libraries", "", 200); strings.Contains(rec.Body.String(), "paths") {
		t.Errorf("reader sees paths: %s", rec.Body)
	}
}
