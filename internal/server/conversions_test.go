package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/Jeansy91/tsundoku/internal/media/mediatest"
)

type jobResp struct {
	ID         int64  `json:"id"`
	BookID     *int64 `json:"book_id"`
	LibraryID  int64  `json:"library_id"`
	SourceName string `json:"source_name"`
	SourcePath string `json:"source_path"`
	Status     string `json:"status"`
	Error      string `json:"error"`
	CanRestore bool   `json:"can_restore"`
}

type jobList struct {
	Items      []jobResp `json:"items"`
	NextCursor *int64    `json:"next_cursor"`
}

func TestConversionAPI(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	mobi := mediatest.MOBI("Dune", "Frank Herbert", nil)
	managed, ro := t.TempDir(), t.TempDir()
	for i := 1; i <= 3; i++ {
		mediatest.Write(t, managed, fmt.Sprintf("Frank Herbert/Dune %d.mobi", i), mobi)
	}
	mediatest.Write(t, managed, "Frank Herbert/Done.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Done"}))
	mediatest.Write(t, ro, "Frank Herbert/Dune.mobi", mobi)

	create := func(body string) int64 {
		var l struct {
			ID                int64 `json:"id"`
			ConvertPDF        bool  `json:"convert_pdf"`
			OriginalsKeepDays int   `json:"originals_keep_days"`
		}
		json.Unmarshal(admin.mustDo("POST", "/api/v1/libraries", body, http.StatusCreated).Body.Bytes(), &l)
		if l.OriginalsKeepDays != 30 && !strings.Contains(body, "originals_keep_days") || l.ConvertPDF && !strings.Contains(body, "convert_pdf") {
			t.Errorf("defaults: %+v", l)
		}
		return l.ID
	}
	mid := create(`{"name":"Managed","kind":"book","mode":"managed","target_format":"epub","paths":` + quoteJSON(managed) + `}`)
	rid := create(`{"name":"RO","kind":"book","mode":"readonly","target_format":"epub","originals_keep_days":7,"paths":` + quoteJSON(ro) + `}`)
	ts.scans.Wait()

	bookID := func(lib int64, name string) string {
		var id int64
		if err := ts.db.QueryRow(`SELECT id FROM books WHERE library_id = ? AND path LIKE ?`, lib, "%"+name).Scan(&id); err != nil {
			t.Fatal(name, err)
		}
		return strconv.FormatInt(id, 10)
	}

	// Library settings: validated, returned by GET and PATCH.
	lp := "/api/v1/libraries/" + strconv.FormatInt(mid, 10)
	admin.mustDo("PATCH", lp, `{"originals_keep_days":-2}`, http.StatusBadRequest)
	admin.mustDo("PATCH", lp, `{"originals_keep_days":99999}`, http.StatusBadRequest)
	admin.mustDo("POST", "/api/v1/libraries", `{"name":"X","kind":"book","originals_keep_days":-5,"paths":`+quoteJSON(t.TempDir())+`}`, http.StatusBadRequest)
	rec := admin.mustDo("PATCH", lp, `{"convert_pdf":true,"originals_keep_days":-1}`, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"convert_pdf":true`) || !strings.Contains(rec.Body.String(), `"originals_keep_days":-1`) {
		t.Errorf("PATCH: %s", rec.Body)
	}
	rec = admin.mustDo("GET", "/api/v1/libraries/"+strconv.FormatInt(rid, 10), "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"originals_keep_days":7`) || !strings.Contains(rec.Body.String(), `"convert_pdf":false`) {
		t.Errorf("GET: %s", rec.Body)
	}
	// A changed target format does not queue anything.
	admin.mustDo("PATCH", lp, `{"target_format":"kepub"}`, http.StatusOK)
	admin.mustDo("PATCH", lp, `{"target_format":"epub"}`, http.StatusOK)
	var n int
	ts.db.QueryRow(`SELECT COUNT(*) FROM conversions`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d jobs queued by settings changes or scans", n)
	}

	// Enqueue.
	admin.mustDo("POST", "/api/v1/books/"+bookID(rid, "Dune.mobi")+"/convert", "", http.StatusBadRequest) // read-only
	admin.mustDo("POST", "/api/v1/books/"+bookID(mid, "Done.epub")+"/convert", "", http.StatusBadRequest) // nothing to do
	admin.mustDo("POST", "/api/v1/books/9999/convert", "", http.StatusNotFound)
	rec = admin.mustDo("POST", "/api/v1/books/"+bookID(mid, "Dune 1.mobi")+"/convert", "", http.StatusAccepted)
	var j jobResp
	json.Unmarshal(rec.Body.Bytes(), &j)
	if j.Status != "queued" || j.SourceName != "Dune 1.mobi" || j.SourcePath == "" {
		t.Errorf("job: %+v", j)
	}
	admin.mustDo("POST", "/api/v1/books/"+bookID(mid, "Dune 1.mobi")+"/convert", "", http.StatusConflict)
	admin.mustDo("POST", "/api/v1/books/"+bookID(mid, "Dune 2.mobi")+"/convert", "", http.StatusAccepted)
	admin.mustDo("POST", "/api/v1/books/"+bookID(mid, "Dune 3.mobi")+"/convert", "", http.StatusAccepted)

	// Listing and paging.
	var list jobList
	json.Unmarshal(admin.mustDo("GET", "/api/v1/conversions?library="+strconv.FormatInt(mid, 10)+"&status=queued&limit=2", "", 200).Body.Bytes(), &list)
	if len(list.Items) != 2 || list.NextCursor == nil || list.Items[0].ID != 3 {
		t.Fatalf("page 1: %+v", list)
	}
	json.Unmarshal(admin.mustDo("GET", "/api/v1/conversions?status=queued&limit=2&cursor="+strconv.FormatInt(*list.NextCursor, 10), "", 200).Body.Bytes(), &list)
	if len(list.Items) != 1 || list.NextCursor != nil || list.Items[0].ID != 1 {
		t.Fatalf("page 2: %+v", list)
	}
	admin.mustDo("GET", "/api/v1/conversions?status=bogus", "", http.StatusBadRequest)
	admin.mustDo("GET", "/api/v1/conversions?limit=x", "", http.StatusBadRequest)

	// Retry and restore need a failed or finished job.
	admin.mustDo("POST", "/api/v1/conversions/1/retry", "", http.StatusConflict)
	admin.mustDo("POST", "/api/v1/conversions/1/restore", "", http.StatusConflict)
	admin.mustDo("POST", "/api/v1/conversions/99/retry", "", http.StatusNotFound)
	ts.db.Exec(`UPDATE conversions SET status = 'failed', error = 'boom' WHERE id = 1`)
	rec = admin.mustDo("POST", "/api/v1/conversions/1/retry", "", http.StatusAccepted)
	if !strings.Contains(rec.Body.String(), `"status":"queued"`) {
		t.Errorf("retry: %s", rec.Body)
	}

	// Run a job for real (with a fake tool) and restore it through the API.
	ts.db.Exec(`UPDATE conversions SET status = 'done', backup_path = '' WHERE id IN (2, 3)`)
	admin.mustDo("POST", "/api/v1/conversions/2/restore", "", http.StatusConflict) // no backup kept

	// Roles: readers may not, librarians only see their libraries.
	admin.mustDo("POST", "/api/v1/users", `{"username":"reader","password":"reader password 123","role":"reader"}`, http.StatusCreated)
	admin.mustDo("POST", "/api/v1/users", `{"username":"lib","password":"librarian password 123","role":"librarian","library_ids":[`+strconv.FormatInt(rid, 10)+`]}`, http.StatusCreated)
	reader := ts.login("reader", "reader password 123")
	reader.mustDo("GET", "/api/v1/conversions", "", http.StatusForbidden)
	reader.mustDo("POST", "/api/v1/books/1/convert", "", http.StatusForbidden)
	reader.mustDo("POST", "/api/v1/conversions/1/retry", "", http.StatusForbidden)
	lib := ts.login("lib", "librarian password 123")
	json.Unmarshal(lib.mustDo("GET", "/api/v1/conversions", "", 200).Body.Bytes(), &list)
	if len(list.Items) != 0 {
		t.Errorf("a librarian sees jobs of libraries that are not theirs: %+v", list)
	}
	lib.mustDo("POST", "/api/v1/books/"+bookID(mid, "Dune 2.mobi")+"/convert", "", http.StatusNotFound)
	lib.mustDo("POST", "/api/v1/conversions/1/retry", "", http.StatusNotFound)
	lib.mustDo("POST", "/api/v1/conversions/2/restore", "", http.StatusNotFound)
	// Their own library is read-only: 400.
	lib.mustDo("POST", "/api/v1/books/"+bookID(rid, "Dune.mobi")+"/convert", "", http.StatusBadRequest)

	// A librarian of the managed library sees the jobs, without server paths.
	admin.mustDo("POST", "/api/v1/users", `{"username":"lib2","password":"librarian password 123","role":"librarian","library_ids":[`+strconv.FormatInt(mid, 10)+`]}`, http.StatusCreated)
	lib2 := ts.login("lib2", "librarian password 123")
	rec = lib2.mustDo("GET", "/api/v1/conversions", "", 200)
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Items) != 3 || strings.Contains(rec.Body.String(), managed) {
		t.Errorf("librarian list: %s", rec.Body)
	}
	lib2.mustDo("POST", "/api/v1/books/"+bookID(mid, "Dune 1.mobi")+"/convert", "", http.StatusConflict) // queued by the retry
}
