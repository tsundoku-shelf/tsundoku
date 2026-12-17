package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

type planResp struct {
	Counts struct{ Rename, Convert, Conflict, Unchanged int } `json:"counts"`
	Items  []struct {
		BookID         int64  `json:"book_id"`
		From           string `json:"from"`
		To             string `json:"to"`
		FromFormat     string `json:"from_format"`
		ToFormat       string `json:"to_format"`
		Kind           string `json:"kind"`
		ConflictReason string `json:"conflict_reason"`
	} `json:"items"`
	NextCursor *int `json:"next_cursor"`
}

func TestOrganiseAPI(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	managed, ro := t.TempDir(), t.TempDir()
	for i := 1; i <= 5; i++ {
		mediatest.Write(t, managed, "misc/Book "+strconv.Itoa(i)+".epub",
			mediatest.EPUB(mediatest.EPUBOptions{Title: "Book " + strconv.Itoa(i), Authors: []string{"Some Author"}}))
	}
	mediatest.Write(t, managed, "Old/Hobbit.mobi", mediatest.MOBI("The Hobbit", "J. R. R. Tolkien", nil))
	mediatest.Write(t, ro, "x/Book.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Book", Authors: []string{"A"}}))

	create := func(body string) (id int64) {
		var l struct {
			ID                     int64   `json:"id"`
			NamingTemplate         *string `json:"naming_template"`
			NamingTemplateNoSeries *string `json:"naming_template_noseries"`
		}
		json.Unmarshal(admin.mustDo("POST", "/api/v1/libraries", body, http.StatusCreated).Body.Bytes(), &l)
		return l.ID
	}
	mid := create(`{"name":"Managed","kind":"book","mode":"managed","target_format":"epub","naming_template_noseries":"{Autor sortiert}/{Titel}","paths":` + quoteJSON(managed) + `}`)
	rid := create(`{"name":"RO","kind":"book","mode":"readonly","target_format":"epub","paths":` + quoteJSON(ro) + `}`)
	ts.scans.Wait()
	base := "/api/v1/libraries/" + strconv.FormatInt(mid, 10)

	// Template settings: stored in canonical form, null for standard, validated.
	rec := admin.mustDo("GET", base, "", 200)
	if !strings.Contains(rec.Body.String(), `"naming_template_noseries":"{author_sort}/{title}"`) || !strings.Contains(rec.Body.String(), `"naming_template":null`) {
		t.Errorf("GET: %s", rec.Body)
	}
	admin.mustDo("PATCH", base, `{"naming_template":"{Autor}/{Serie}/{Nummer:00} - {Titel}"}`, 200)
	rec = admin.mustDo("GET", base, "", 200)
	if !strings.Contains(rec.Body.String(), `"naming_template":"{author}/{series}/{number:00} - {title}"`) {
		t.Errorf("canonical: %s", rec.Body)
	}
	admin.mustDo("PATCH", base, `{"naming_template":"{nope}"}`, http.StatusBadRequest)
	admin.mustDo("PATCH", base, `{"naming_template":"../{title}"}`, http.StatusBadRequest)
	admin.mustDo("PATCH", base, `{"naming_template":"/abs/{title}"}`, http.StatusBadRequest)
	admin.mustDo("PATCH", base, `{"naming_template_noseries":"{author}"}`, http.StatusBadRequest)
	admin.mustDo("PATCH", base, `{"naming_template_noseries":"{title} {number}"}`, http.StatusBadRequest)
	admin.mustDo("PATCH", base, `{"naming_template":"{series} {number} {title}"}`, 200)
	admin.mustDo("POST", "/api/v1/libraries", `{"name":"Bad","kind":"book","naming_template":"{x}","paths":`+quoteJSON(t.TempDir())+`}`, http.StatusBadRequest)
	rec = admin.mustDo("PATCH", base, `{"naming_template":""}`, 200)
	if !strings.Contains(rec.Body.String(), `"naming_template":null`) {
		t.Errorf("empty means standard: %s", rec.Body)
	}

	// Author order: natural by default, validated, saved, listed.
	if !strings.Contains(rec.Body.String(), `"naming_author":"natural"`) {
		t.Errorf("default order: %s", rec.Body)
	}
	rec = admin.mustDo("PATCH", base, `{"naming_author":"sorted"}`, 200)
	if !strings.Contains(rec.Body.String(), `"naming_author":"sorted"`) {
		t.Errorf("PATCH: %s", rec.Body)
	}
	admin.mustDo("PATCH", base, `{"naming_author":"backwards"}`, http.StatusBadRequest)
	admin.mustDo("POST", "/api/v1/libraries", `{"name":"Bad","kind":"book","naming_author":"x","paths":`+quoteJSON(t.TempDir())+`}`, http.StatusBadRequest)
	rec = admin.mustDo("PATCH", base, `{"naming_template":"{author}/{title}"}`, 200)
	if !strings.Contains(rec.Body.String(), `"naming_author":"sorted"`) {
		t.Errorf("other settings keep the order: %s", rec.Body)
	}
	admin.mustDo("PATCH", base, `{"naming_template":"","naming_author":"natural"}`, 200)
	// Every kind has it.
	mg := admin.mustDo("POST", "/api/v1/libraries", `{"name":"M","kind":"manga","naming_author":"sorted","paths":`+quoteJSON(t.TempDir())+`}`, http.StatusCreated)
	if !strings.Contains(mg.Body.String(), `"naming_author":"sorted"`) {
		t.Errorf("manga: %s", mg.Body)
	}
	var mgLib struct {
		ID int64 `json:"id"`
	}
	json.Unmarshal(mg.Body.Bytes(), &mgLib)
	rec = admin.mustDo("PATCH", "/api/v1/libraries/"+strconv.FormatInt(mgLib.ID, 10), `{"naming_author":"natural"}`, 200)
	if !strings.Contains(rec.Body.String(), `"naming_author":"natural"`) {
		t.Errorf("manga PATCH: %s", rec.Body)
	}

	// Changing settings touches no file.
	if _, err := os.Stat(filepath.Join(managed, "misc", "Book 1.epub")); err != nil {
		t.Fatal(err)
	}

	// The plan.
	var plan planResp
	json.Unmarshal(admin.mustDo("GET", base+"/organise", "", 200).Body.Bytes(), &plan)
	if plan.Counts.Rename != 5 || plan.Counts.Convert != 1 || len(plan.Items) != 6 || plan.NextCursor != nil {
		t.Fatalf("plan %+v", plan)
	}
	json.Unmarshal(admin.mustDo("GET", base+"/organise?filter=rename&limit=2", "", 200).Body.Bytes(), &plan)
	if len(plan.Items) != 2 || plan.NextCursor == nil || *plan.NextCursor != 2 || plan.Items[0].Kind != "rename" || plan.Counts.Convert != 1 {
		t.Fatalf("page 1 %+v", plan)
	}
	json.Unmarshal(admin.mustDo("GET", base+"/organise?filter=rename&limit=2&cursor=4", "", 200).Body.Bytes(), &plan)
	if len(plan.Items) != 1 || plan.NextCursor != nil {
		t.Fatalf("last page %+v", plan)
	}
	json.Unmarshal(admin.mustDo("GET", base+"/organise?filter=conflict", "", 200).Body.Bytes(), &plan)
	if len(plan.Items) != 0 || string(mustJSON(plan.Items)) != "[]" {
		t.Fatalf("conflicts %+v", plan)
	}
	admin.mustDo("GET", base+"/organise?filter=nope", "", 400)
	admin.mustDo("GET", base+"/organise?limit=0", "", 400)
	admin.mustDo("GET", base+"/organise?cursor=-1", "", 400)

	// Roles: readers may not; a librarian only reaches their libraries.
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password 123","role":"reader"}`, http.StatusCreated)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"lib","password":"librarian password 123","role":"librarian","library_ids":[`+strconv.FormatInt(rid, 10)+`]}`, http.StatusCreated)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"lib2","password":"librarian password 123","role":"librarian","library_ids":[`+strconv.FormatInt(mid, 10)+`]}`, http.StatusCreated)
	reader, lib, lib2 := ts.login("reader", "reader password 123"), ts.login("lib", "librarian password 123"), ts.login("lib2", "librarian password 123")
	for _, c := range []*client{reader} {
		c.mustDo("GET", base+"/organise", "", 403)
		c.mustDo("POST", base+"/organise", "", 403)
		c.mustDo("DELETE", base+"/organise", "", 403)
		c.mustDo("GET", base+"/organise/status", "", 403)
	}
	lib.mustDo("GET", base+"/organise", "", 404)
	lib.mustDo("POST", base+"/organise", "", 404)
	lib.mustDo("GET", base+"/organise/status", "", 404)
	lib.mustDo("DELETE", base+"/organise", "", 404)
	// The preview is part of the library settings: admins only.
	lib2.mustDo("POST", base+"/naming/preview", `{}`, 403)
	reader.mustDo("POST", base+"/naming/preview", `{}`, 403)

	// Read-only libraries are never organised.
	robase := "/api/v1/libraries/" + strconv.FormatInt(rid, 10)
	admin.mustDo("GET", robase+"/organise", "", 400)
	admin.mustDo("POST", robase+"/organise", "", 400)
	lib.mustDo("POST", robase+"/organise", "", 400)
	if _, err := os.Stat(filepath.Join(ro, "x", "Book.epub")); err != nil {
		t.Fatal("a read-only library is untouched")
	}
	admin.mustDo("GET", "/api/v1/libraries/999/organise", "", 404)

	// Nothing is running yet.
	admin.mustDo("DELETE", base+"/organise", "", http.StatusConflict)
	var st struct {
		Running bool `json:"running"`
		Total   int  `json:"total"`
	}
	json.Unmarshal(admin.mustDo("GET", base+"/organise/status", "", 200).Body.Bytes(), &st)
	if st.Running || st.Total != 0 {
		t.Errorf("idle status %+v", st)
	}

	// Apply as the librarian of the library.
	rec = lib2.mustDo("POST", base+"/organise", "", http.StatusAccepted)
	for range 300 {
		json.Unmarshal(lib2.mustDo("GET", base+"/organise/status", "", 200).Body.Bytes(), &st)
		if !st.Running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	var full struct {
		Running                      bool
		Total, Done, Renamed, Queued int
		Skipped                      int
		Error                        string
	}
	json.Unmarshal(lib2.mustDo("GET", base+"/organise/status", "", 200).Body.Bytes(), &full)
	if full.Running || full.Error != "" || full.Renamed != 6 || full.Queued != 1 || full.Skipped != 0 || full.Total != 7 || full.Done != 7 {
		t.Fatalf("status %+v", full)
	}
	for i := 1; i <= 5; i++ {
		if _, err := os.Stat(filepath.Join(managed, "Author, Some", "Book "+strconv.Itoa(i)+".epub")); err != nil {
			t.Errorf("book %d: %v", i, err)
		}
	}
	if _, err := os.Stat(filepath.Join(managed, "misc")); err == nil {
		t.Error("the empty folder must go")
	}
	// Library list shows nothing once finished.
	if strings.Contains(admin.mustDo("GET", "/api/v1/libraries", "", 200).Body.String(), `"organise"`) {
		t.Error("only a running organise is listed")
	}
	// Already organised: the plan is empty (the queued conversion keeps the Hobbit busy).
	json.Unmarshal(admin.mustDo("GET", base+"/organise", "", 200).Body.Bytes(), &plan)
	if plan.Counts.Rename != 0 || plan.Counts.Unchanged != 5 {
		t.Errorf("after: %+v", plan.Counts)
	}
}

func TestNamingPreviewAPI(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	dir := t.TempDir()
	mediatest.Write(t, dir, "Frank Herbert/Dune/01 - Dune.epub", mediatest.EPUB(mediatest.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}}))
	var l struct{ ID int64 }
	json.Unmarshal(admin.mustDo("POST", "/api/v1/libraries", `{"name":"B","kind":"book","mode":"managed","target_format":"epub","paths":`+quoteJSON(dir)+`}`, 201).Body.Bytes(), &l)
	ts.scans.Wait()
	url := "/api/v1/libraries/" + strconv.FormatInt(l.ID, 10) + "/naming/preview"

	var res struct {
		Examples []struct {
			Path       string `json:"path"`
			WithSeries bool   `json:"with_series"`
			Sample     bool   `json:"sample"`
		} `json:"examples"`
		Errors map[string]struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	json.Unmarshal(admin.mustDo("POST", url, `{"naming_template":"{Serie} {Nummer:000} {Titel}","naming_template_noseries":""}`, 200).Body.Bytes(), &res)
	if len(res.Examples) != 2 || len(res.Errors) != 0 || res.Examples[0].Path != "Dune 001 Dune.epub" || res.Examples[0].Sample || !res.Examples[1].Sample {
		t.Errorf("%+v", res)
	}
	json.Unmarshal(admin.mustDo("POST", url, `{"naming_template":"{author}/{bogus}","naming_template_noseries":"{author}"}`, 200).Body.Bytes(), &res)
	if res.Errors["naming_template"].Code != "unknown_token" || res.Errors["naming_template_noseries"].Code != "missing_title" || res.Errors["naming_template"].Message == "" {
		t.Errorf("%+v", res.Errors)
	}
	json.Unmarshal(admin.mustDo("POST", url, `{"naming_template":"","naming_template_noseries":"","naming_author":"sorted"}`, 200).Body.Bytes(), &res)
	if len(res.Examples) != 2 || res.Examples[0].Path != "Herbert, Frank/Dune/01 - Dune.epub" || res.Examples[1].Path != "Tolkien, J. R. R/The Hobbit (1937).epub" {
		t.Errorf("sorted: %+v", res)
	}
	admin.mustDo("POST", url, `{"naming_author":"x"}`, http.StatusBadRequest)
	admin.mustDo("POST", "/api/v1/libraries/999/naming/preview", `{}`, 404)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
