package server

import (
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// errorAnswer sends a request and checks status and error text.
func errorAnswer(t *testing.T, c *client, method, url, body string, code int, msg string) {
	t.Helper()
	rec := c.mustDo(method, url, body, code)
	if got, want := strings.TrimSpace(rec.Body.String()), `{"error":`+strconv.Quote(msg)+`}`; got != want {
		t.Errorf("%s %s %s: %s, want %s", method, url, body, got, want)
	}
}

const (
	msgKeepDays = "originals_keep_days must be -1 (keep for ever), 0 (delete at once) or up to 3650 days"
	msgNaming   = "naming_author must be natural or sorted"
)

// Every answer of the validation of a new and of a changed library; with several mistakes the first
// check wins.
func TestLibraryValidationAnswers(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	dir, other := t.TempDir(), t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	const url = "/api/v1/libraries"
	_, err := library.NormalizeTemplate("{nope}")
	if err == nil {
		t.Fatal("template accepted")
	}
	badNaming := "naming_template: " + err.Error()
	_, err = library.NormalizeNoSeriesTemplate("{nope}")
	badNoSeries := "naming_template_noseries: " + err.Error()

	create := func(body string, code int, msg string) {
		t.Helper()
		errorAnswer(t, c, "POST", url, body, code, msg)
	}
	create(`{`, 400, "invalid JSON")
	create(`{"nope":1}`, 400, "invalid JSON")
	create(`{"name":" ","kind":"x","mode":"x"}`, 400, "name is required")
	create(`{"name":"L","kind":"x","mode":"x"}`, 400, "kind must be book, manga or comic")
	create(`{"name":"L","kind":"book","mode":"x","target_format":"cbz"}`, 400, "mode must be readonly or managed")
	create(`{"name":"L","kind":"book","target_format":" CBZ ","originals_keep_days":-2}`, 400, "target_format must be epub or kepub for book libraries")
	create(`{"name":"L","kind":"comic","target_format":"epub","originals_keep_days":-2}`, 400, "target_format must be cbz for manga and comic libraries")
	create(`{"name":"L","kind":"book","originals_keep_days":3651,"naming_template":"{nope}"}`, 400, msgKeepDays)
	create(`{"name":"L","kind":"book","naming_template":"{nope}","naming_template_noseries":"{nope}","naming_author":"x"}`, 400, badNaming)
	create(`{"name":"L","kind":"book","naming_template_noseries":"{nope}","naming_author":"x"}`, 400, badNoSeries)
	create(`{"name":"L","kind":"book","naming_author":""}`, 400, msgNaming)
	create(`{"name":"L","kind":"book"}`, 400, "at least one folder is required")
	create(`{"name":"L","kind":"book","paths":["rel"]}`, 400, "folders must be absolute paths")
	create(`{"name":"L","kind":"book","paths":["/a/../b"]}`, 400, "folders must be absolute paths")
	create(`{"name":"L","kind":"book","paths":`+quoteJSON(file)+`}`, 400, file+" is not a folder the server can read")
	create(`{"name":"L","kind":"book","paths":`+quoteJSON(dir, dir+"/")+`}`, 400, "folders "+dir+" and "+dir+" overlap")
	var n int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM libraries`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rejected libraries stored: %d %v", n, err)
	}

	// Defaults of a new library; root_path is only used without paths.
	c.mustDo("POST", url, `{"name":" L ","kind":"book","root_path":"ignored","paths":`+quoteJSON(dir+"/")+`}`, http.StatusCreated)
	ts.scans.Wait()
	var name, root, mode, author string
	var target, naming, noSeries sql.NullString
	var writeback, pdf bool
	var keep int
	if err := ts.db.QueryRow(`SELECT name, root_path, mode, target_format, writeback, convert_pdf, originals_keep_days,
		naming_template, naming_template_noseries, naming_author FROM libraries`).Scan(&name, &root, &mode, &target,
		&writeback, &pdf, &keep, &naming, &noSeries, &author); err != nil {
		t.Fatal(err)
	}
	if name != "L" || root != dir || mode != "readonly" || target.Valid || !writeback || pdf || keep != 30 ||
		naming.Valid || noSeries.Valid || author != library.AuthorNatural {
		t.Errorf("defaults: %q %q %q %v %v %v %d %v %v %q", name, root, mode, target, writeback, pdf, keep, naming, noSeries, author)
	}
	create(`{"name":"M","kind":"book","paths":`+quoteJSON(dir)+`}`, 409, `folder overlaps with library "L"`)
	c.mustDo("POST", url, `{"name":"Other","kind":"comic","paths":`+quoteJSON(other)+`}`, http.StatusCreated)
	ts.scans.Wait()

	update := func(id, body string, code int, msg string) {
		t.Helper()
		errorAnswer(t, c, "PATCH", url+"/"+id, body, code, msg)
	}
	update("x", `{`, 400, "invalid id")
	update("99", `{`, 400, "invalid JSON")
	update("99", `{"naming_template":"{nope}","naming_template_noseries":"{nope}","naming_author":"x"}`, 400, badNaming)
	update("99", `{"naming_template_noseries":"{nope}","naming_author":"x"}`, 400, badNoSeries)
	update("99", `{"naming_author":"x","originals_keep_days":-2}`, 400, msgNaming)
	update("99", `{"originals_keep_days":-2,"name":""}`, 400, msgKeepDays)
	update("99", `{"name":"","kind":"x"}`, 404, "library not found")
	update("1", `{"kind":"manga","name":""}`, 400, "kind cannot be changed")
	update("1", `{"kind":"book","name":" ","mode":"x"}`, 400, "name is required")
	update("1", `{"mode":"","target_format":"cbz"}`, 400, "mode must be readonly or managed")
	update("1", `{"mode":"managed","target_format":"cbz","paths":[]}`, 400, "target_format must be epub or kepub for book libraries")
	update("2", `{"target_format":"kepub"}`, 400, "target_format must be cbz for manga and comic libraries")
	update("1", `{"name":"N","paths":[]}`, 400, "at least one folder is required")
	update("1", `{"paths":["rel"]}`, 400, "folders must be absolute paths")
	update("1", `{"paths":`+quoteJSON(file)+`}`, 400, file+" is not a folder the server can read")
	update("1", `{"paths":`+quoteJSON(dir, dir)+`}`, 400, "folders "+dir+" and "+dir+" overlap")
	update("1", `{"name":"N","paths":`+quoteJSON(other)+`}`, 409, `folder overlaps with library "Other"`)
	var stored string
	if err := ts.db.QueryRow(`SELECT name || '|' || mode FROM libraries WHERE id = 1`).Scan(&stored); err != nil || stored != "L|readonly" {
		t.Errorf("rejected change stored: %q %v", stored, err)
	}

	// All settings at once; empty templates and target go back to NULL.
	c.mustDo("PATCH", url+"/1", `{"mode":"managed","target_format":" EPUB ","writeback":false,"convert_pdf":true,"originals_keep_days":-1,"naming_template":"{title}","naming_template_noseries":"{title}","naming_author":"sorted"}`, 200)
	all := func() (s string) {
		t.Helper()
		if err := ts.db.QueryRow(`SELECT concat_ws('|', mode, coalesce(target_format, 'NULL'), writeback, convert_pdf, originals_keep_days,
			coalesce(naming_template, 'NULL'), coalesce(naming_template_noseries, 'NULL'), naming_author) FROM libraries WHERE id = 1`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if got := all(); got != "managed|epub|0|1|-1|{title}|{title}|sorted" {
		t.Errorf("settings: %s", got)
	}
	c.mustDo("PATCH", url+"/1", `{"target_format":"","naming_template":"","naming_template_noseries":""}`, 200)
	if got := all(); got != "managed|NULL|0|1|-1|NULL|NULL|sorted" {
		t.Errorf("cleared: %s", got)
	}
}

func TestLibraryChangeDuringScan(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	gate := &library.Gate{}
	ts.scans.Scanner.Gate = gate
	dir, other := t.TempDir(), t.TempDir()
	// The scan waits for the gate of library 1, so it stays running.
	gate.For(1).Lock()
	c.mustDo("POST", "/api/v1/libraries", `{"name":"L","kind":"book","paths":`+quoteJSON(dir)+`}`, http.StatusCreated)
	const url = "/api/v1/libraries/1"
	errorAnswer(t, c, "PATCH", url, `{"name":"N","paths":`+quoteJSON(other)+`}`, 409, library.ErrScanRunning.Error())
	errorAnswer(t, c, "DELETE", url, "", 409, library.ErrScanRunning.Error())
	// Without new folders the library can be changed during a scan.
	c.mustDo("PATCH", url, `{"name":"N","paths":`+quoteJSON(dir)+`}`, 200)
	gate.For(1).Unlock()
	ts.scans.Wait()
}

func TestDeleteLibraryRemovesOwnFiles(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	exec := func(q string) {
		t.Helper()
		if _, err := ts.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'a', '/lib/a', 'comic'), (2, 'b', '/lib/b', 'comic')`)
	exec(`INSERT INTO authors (id, name) VALUES (1, 'Gone'), (2, 'Stays')`)
	exec(`INSERT INTO series (id, library_id, title, author_id) VALUES (1, 1, 'S', 1), (2, 2, 'T', 2)`)
	exec(`INSERT INTO books (id, series_id, library_id, path, format, title, size_bytes) VALUES
		(1, 1, 1, '/lib/a/x.cbz', 'cbz', 'x', 1), (2, 2, 2, '/lib/b/y.cbz', 'cbz', 'y', 1)`)
	exec(`INSERT INTO library_sort (user_id, scope, sort, sort_order) SELECT id, '1', 'title', 'asc' FROM users`)
	files := func(id int64) []string {
		return []string{library.BookCoverPath(ts.data, id), library.BookOriginalCoverPath(ts.data, id),
			library.SeriesCoverPath(ts.data, id), library.SeriesBannerPath(ts.data, id)}
	}
	for _, p := range append(files(1), files(2)...) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c.mustDo("DELETE", "/api/v1/libraries/1", "", http.StatusNoContent)
	for _, p := range files(1) {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s left: %v", p, err)
		}
	}
	for _, p := range files(2) {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	var authors, sorts int
	if err := ts.db.QueryRow(`SELECT (SELECT COUNT(*) FROM authors), (SELECT COUNT(*) FROM library_sort)`).Scan(&authors, &sorts); err != nil {
		t.Fatal(err)
	}
	if authors != 1 || sorts != 0 {
		t.Errorf("authors %d, sort settings %d", authors, sorts)
	}
	errorAnswer(t, c, "DELETE", "/api/v1/libraries/1", "", 404, "library not found")
	errorAnswer(t, c, "DELETE", "/api/v1/libraries/x", "", 400, "invalid id")
}
