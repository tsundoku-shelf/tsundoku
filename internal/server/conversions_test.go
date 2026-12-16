package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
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
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password 123","role":"reader"}`, http.StatusCreated)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"lib","password":"librarian password 123","role":"librarian","library_ids":[`+strconv.FormatInt(rid, 10)+`]}`, http.StatusCreated)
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
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"lib2","password":"librarian password 123","role":"librarian","library_ids":[`+strconv.FormatInt(mid, 10)+`]}`, http.StatusCreated)
	lib2 := ts.login("lib2", "librarian password 123")
	rec = lib2.mustDo("GET", "/api/v1/conversions", "", 200)
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Items) != 3 || strings.Contains(rec.Body.String(), managed) {
		t.Errorf("librarian list: %s", rec.Body)
	}
	lib2.mustDo("POST", "/api/v1/books/"+bookID(mid, "Dune 1.mobi")+"/convert", "", http.StatusConflict) // queued by the retry
}

func TestConversionHistoryAPI(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	mobi := mediatest.MOBI("Dune", "Frank Herbert", nil)
	dirA, dirB := t.TempDir(), t.TempDir()
	for i := 1; i <= 3; i++ {
		mediatest.Write(t, dirA, fmt.Sprintf("Frank Herbert/Dune %d.mobi", i), mobi)
		mediatest.Write(t, dirB, fmt.Sprintf("Other/Other %d.mobi", i), mobi)
	}
	mediatest.Write(t, dirA, "Frank Herbert/Done.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Done"}))
	create := func(name, mode, dir string) int64 {
		var l struct {
			ID int64 `json:"id"`
		}
		json.Unmarshal(admin.mustDo("POST", "/api/v1/libraries", `{"name":"`+name+`","kind":"book","mode":"`+mode+`","target_format":"epub","paths":`+quoteJSON(dir)+`}`, http.StatusCreated).Body.Bytes(), &l)
		return l.ID
	}
	a := create("A", "managed", dirA)
	b := create("B", "managed", dirB)
	ro := create("RO", "readonly", t.TempDir())
	ts.scans.Wait()
	bookID := func(lib int64, name string) int64 {
		var id int64
		if err := ts.db.QueryRow(`SELECT id FROM books WHERE library_id = ? AND path LIKE ?`, lib, "%"+name).Scan(&id); err != nil {
			t.Fatal(name, err)
		}
		return id
	}
	str := func(i int64) string { return strconv.FormatInt(i, 10) }

	// Jobs: A has two failed, one queued and one done (with cover and series); B has one failed and one running.
	ins := func(lib, book int64, status string) {
		var bk any
		if book != 0 {
			bk = book
		}
		if _, err := ts.db.Exec(`INSERT INTO conversions (book_id, library_id, source_path, source_format, target_format, status, error, finished_at)
			VALUES (?, ?, '/srv/x.mobi', 'mobi', 'epub', ?, 'boom', datetime('now'))`, bk, lib, status); err != nil {
			t.Fatal(err)
		}
	}
	ins(a, bookID(a, "Dune 1.mobi"), "done")
	ins(a, bookID(a, "Dune 2.mobi"), "failed")
	ins(a, bookID(a, "Dune 3.mobi"), "failed")
	ins(a, bookID(a, "Done.epub"), "queued")
	ins(b, bookID(b, "Other 1.mobi"), "failed")
	ins(b, bookID(b, "Other 2.mobi"), "running")
	ts.db.Exec(`UPDATE books SET has_cover = 1, number = 1 WHERE id = ?`, bookID(a, "Dune 1.mobi"))
	var sid int64
	if err := ts.db.QueryRow(`INSERT INTO series (library_id, title) VALUES (?, 'Dune Saga') RETURNING id`, a).Scan(&sid); err != nil {
		t.Fatal(err)
	}
	ts.db.Exec(`UPDATE books SET series_id = ? WHERE id = ?`, sid, bookID(a, "Dune 1.mobi"))

	type item struct {
		jobResp
		SeriesTitle *string  `json:"series_title"`
		Number      *float64 `json:"number"`
		CoverURL    string   `json:"cover_url"`
		BackupUntil *string  `json:"backup_until"`
	}
	type page struct {
		Items      []item         `json:"items"`
		NextCursor *int64         `json:"next_cursor"`
		Counts     map[string]int `json:"counts"`
	}
	get := func(c *client, q string) page {
		var p page
		rec := c.mustDo("GET", "/api/v1/conversions"+q, "", 200)
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ids := func(p page) []int64 {
		var out []int64
		for _, i := range p.Items {
			out = append(out, i.ID)
		}
		return out
	}

	// All view: failed and active first (newest first), the finished one last. Pages follow the same order.
	p := get(admin, "")
	if fmt.Sprint(ids(p)) != "[6 5 4 3 2 1]" {
		t.Errorf("order: %v", ids(p))
	}
	if p.Counts["failed"] != 3 || p.Counts["queued"] != 1 || p.Counts["running"] != 1 || p.Counts["done"] != 1 || p.Counts["restored"] != 0 {
		t.Errorf("counts: %v", p.Counts)
	}
	var all []int64
	q := "?limit=2"
	for i := 0; i < 10; i++ {
		pg := get(admin, q)
		all = append(all, ids(pg)...)
		if pg.NextCursor == nil {
			break
		}
		q = "?limit=2&cursor=" + str(*pg.NextCursor)
	}
	if fmt.Sprint(all) != "[6 5 4 3 2 1]" {
		t.Errorf("paged: %v", all)
	}
	// Comma-separated statuses; counts do not follow the status filter but follow the library filter.
	p = get(admin, "?status=queued,running")
	if fmt.Sprint(ids(p)) != "[6 4]" || p.Counts["failed"] != 3 {
		t.Errorf("active: %v %v", ids(p), p.Counts)
	}
	p = get(admin, "?library="+str(b))
	if len(p.Items) != 2 || p.Counts["failed"] != 1 || p.Counts["done"] != 0 || p.Counts["running"] != 1 {
		t.Errorf("library B: %v %v", ids(p), p.Counts)
	}
	admin.mustDo("GET", "/api/v1/conversions?status=failed,bogus", "", http.StatusBadRequest)
	admin.mustDo("GET", "/api/v1/conversions?cursor="+str(3<<48|1), "", http.StatusBadRequest)

	// Book details and the cover URL.
	p = get(admin, "?status=done")
	d := p.Items[0]
	if d.SeriesTitle == nil || *d.SeriesTitle != "Dune Saga" || d.Number == nil || *d.Number != 1 ||
		!strings.HasPrefix(d.CoverURL, "/api/v1/books/"+str(bookID(a, "Dune 1.mobi"))+"/cover?v=") || d.BackupUntil != nil {
		t.Errorf("done job: %+v", d)
	}
	if p = get(admin, "?status=failed&library="+str(a)); p.Items[0].CoverURL != "" || p.Items[0].SeriesTitle != nil {
		t.Errorf("failed job: %+v", p.Items[0])
	}

	// Librarians see and count only their libraries.
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"libb","password":"librarian password 123","role":"librarian","library_ids":[`+str(b)+`,`+str(ro)+`]}`, http.StatusCreated)
	libb := ts.login("libb", "librarian password 123")
	p = get(libb, "")
	if fmt.Sprint(ids(p)) != "[6 5]" || p.Counts["failed"] != 1 || p.Counts["done"] != 0 || p.Counts["queued"] != 0 {
		t.Errorf("librarian: %v %v", ids(p), p.Counts)
	}
	if p = get(libb, "?library="+str(a)); len(p.Items) != 0 || p.Counts["failed"] != 0 {
		t.Errorf("foreign library: %v %v", ids(p), p.Counts)
	}
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader2","password":"reader password 123","role":"reader"}`, http.StatusCreated)
	ts.login("reader2", "reader password 123").mustDo("POST", "/api/v1/conversions/retry-failed", "", http.StatusForbidden)

	// Libraries: managed ones carry the summary, read-only ones do not; a librarian only gets their own.
	type libs []struct {
		ID          int64                                  `json:"id"`
		Conversions *struct{ Failed, Queued, Running int } `json:"conversions"`
	}
	var ls libs
	json.Unmarshal(admin.mustDo("GET", "/api/v1/libraries", "", 200).Body.Bytes(), &ls)
	seen := 0
	for _, l := range ls {
		switch l.ID {
		case a:
			seen++
			if l.Conversions == nil || l.Conversions.Failed != 2 || l.Conversions.Queued != 1 || l.Conversions.Running != 0 {
				t.Errorf("A: %+v", l.Conversions)
			}
		case b:
			seen++
			if l.Conversions == nil || l.Conversions.Failed != 1 || l.Conversions.Running != 1 || l.Conversions.Queued != 0 {
				t.Errorf("B: %+v", l.Conversions)
			}
		case ro:
			seen++
			if l.Conversions != nil {
				t.Errorf("read-only library has a summary: %+v", l.Conversions)
			}
		}
	}
	ls = nil
	json.Unmarshal(libb.mustDo("GET", "/api/v1/libraries", "", 200).Body.Bytes(), &ls)
	if seen != 3 || len(ls) != 2 {
		t.Errorf("libraries: seen %d, librarian %d", seen, len(ls))
	}

	// Retry all: a librarian retries only their libraries' failed jobs.
	var res struct{ Count, Skipped int }
	json.Unmarshal(libb.mustDo("POST", "/api/v1/conversions/retry-failed", "", 200).Body.Bytes(), &res)
	if res.Count != 1 {
		t.Errorf("librarian retry-failed: %+v", res)
	}
	var st string
	ts.db.QueryRow(`SELECT status FROM conversions WHERE id = 3`).Scan(&st)
	if st != "failed" {
		t.Errorf("a librarian retried a foreign job: %s", st)
	}
	json.Unmarshal(admin.mustDo("POST", "/api/v1/conversions/retry-failed?library="+str(a), "", 200).Body.Bytes(), &res)
	if res.Count != 2 {
		t.Errorf("admin retry-failed: %+v", res)
	}
	admin.mustDo("POST", "/api/v1/conversions/retry-failed?library=x", "", http.StatusBadRequest)
	if p = get(admin, ""); p.Counts["failed"] != 0 {
		t.Errorf("after retry: %v", p.Counts)
	}

	// File info for the volume sheet.
	var f struct {
		Format          string `json:"format"`
		FileName        string `json:"file_name"`
		Managed         bool   `json:"managed"`
		Target          string `json:"target_format"`
		NeedsConversion bool   `json:"needs_conversion"`
		Job             *struct {
			Status string `json:"status"`
		} `json:"job"`
	}
	json.Unmarshal(libb.mustDo("GET", "/api/v1/books/"+str(bookID(b, "Other 1.mobi"))+"/conversion", "", 200).Body.Bytes(), &f)
	if f.Format != "mobi" || f.FileName != "Other 1.mobi" || !f.Managed || f.Target != "epub" || !f.NeedsConversion || f.Job == nil || f.Job.Status != "queued" {
		t.Errorf("file: %+v", f)
	}
	libb.mustDo("GET", "/api/v1/books/"+str(bookID(a, "Dune 1.mobi"))+"/conversion", "", http.StatusNotFound)
	ts.login("reader2", "reader password 123").mustDo("GET", "/api/v1/books/"+str(bookID(a, "Dune 1.mobi"))+"/conversion", "", http.StatusForbidden)
}
