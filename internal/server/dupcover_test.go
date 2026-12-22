package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

func dupPic(seed, q int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 240, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 240; x++ {
			img.Set(x, y, color.RGBA{uint8(40 + (x*200/240+seed*37)%200), uint8(60 + (y*180/360+seed*91)%180), uint8(120 + seed*23%100), 255})
		}
	}
	for i := 0; i < 5; i++ {
		bx, by := (seed*53+i*97)%180, (seed*29+i*61)%270
		draw.Draw(img, image.Rect(bx, by, bx+50, by+60), image.NewUniform(color.RGBA{uint8(255 - i*40), uint8(i*50 + seed*7), uint8(seed * 31), 255}), image.Point{}, draw.Src)
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: q})
	return b.Bytes()
}

func dupArchive() []byte {
	return mediatest.Zip(
		mediatest.File{Name: "p1.jpg", Data: dupPic(1, 90)},
		mediatest.File{Name: "p2.jpg", Data: dupPic(1, 50)},
		mediatest.File{Name: "p3.jpg", Data: dupPic(2, 90)},
	)
}

type dupList struct {
	Items []struct {
		BookID  int64 `json:"book_id"`
		Finding struct {
			Level string `json:"level"`
			Keep  int    `json:"keep"`
			Pages []struct {
				Page int `json:"page"`
			} `json:"pages"`
		} `json:"finding"`
	} `json:"items"`
	Counts struct{ Flagged, Same, Unchecked int } `json:"counts"`
	Status struct {
		Running bool `json:"running"`
		Done    int  `json:"done"`
	} `json:"status"`
}

func TestDuplicateCoverAPI(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	managed, ro := t.TempDir(), t.TempDir()
	mediatest.Write(t, managed, "S/S v01.cbz", dupArchive())
	mediatest.Write(t, ro, "S/S v01.cbz", dupArchive())
	create := func(body string) int64 {
		var l struct {
			ID int64 `json:"id"`
		}
		json.Unmarshal(admin.mustDo("POST", "/api/v1/libraries", body, http.StatusCreated).Body.Bytes(), &l)
		return l.ID
	}
	mid := create(`{"name":"M","kind":"manga","mode":"managed","target_format":"cbz","paths":` + quoteJSON(managed) + `}`)
	rid := create(`{"name":"R","kind":"manga","mode":"readonly","paths":` + quoteJSON(ro) + `}`)
	ts.scans.Wait()
	lp := func(id int64) string { return "/api/v1/libraries/" + strconv.FormatInt(id, 10) + "/duplicate-covers" }
	check := func(id int64) dupList {
		admin.mustDo("POST", lp(id)+"/check", "", http.StatusAccepted)
		var l dupList
		for i := 0; i < 500; i++ {
			l = dupList{}
			json.Unmarshal(admin.mustDo("GET", lp(id), "", 200).Body.Bytes(), &l)
			if !l.Status.Running {
				return l
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("check does not finish")
		return l
	}
	l := check(mid)
	if len(l.Items) != 1 || l.Items[0].Finding.Level != "same" || len(l.Items[0].Finding.Pages) != 2 || l.Counts.Flagged != 1 || l.Counts.Same != 1 {
		t.Fatalf("list %+v", l)
	}
	bid := strconv.FormatInt(l.Items[0].BookID, 10)
	if r := check(rid); len(r.Items) != 1 {
		t.Fatalf("read-only libraries are checked too: %+v", r)
	}
	var rbook int64
	ts.db.QueryRow(`SELECT id FROM books WHERE library_id = ?`, rid).Scan(&rbook)

	// The library list carries the counts.
	rec := admin.mustDo("GET", "/api/v1/libraries", "", 200)
	if !strings.Contains(rec.Body.String(), `"duplicate_covers":{"flagged":1`) {
		t.Errorf("library list: %s", rec.Body)
	}

	// Candidate pictures.
	img := admin.mustDo("GET", "/api/v1/books/"+bid+"/duplicate-cover/1/image", "", 200)
	if img.Header().Get("Content-Type") != "image/jpeg" || img.Body.Len() < 100 {
		t.Errorf("image: %s %d", img.Header().Get("Content-Type"), img.Body.Len())
	}
	admin.mustDo("GET", "/api/v1/books/"+bid+"/duplicate-cover/9/image", "", 404)
	admin.mustDo("GET", "/api/v1/books/"+bid+"/duplicate-cover", "", 200)

	// Roles and visibility.
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password 123","role":"reader"}`, http.StatusCreated)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"lib","password":"librarian password 123","role":"librarian","library_ids":[`+strconv.FormatInt(rid, 10)+`]}`, http.StatusCreated)
	reader := ts.login("reader", "reader password 123")
	reader.mustDo("GET", lp(mid), "", http.StatusForbidden)
	reader.mustDo("POST", "/api/v1/books/"+bid+"/duplicate-cover/remove", "", http.StatusForbidden)
	lib := ts.login("lib", "librarian password 123")
	lib.mustDo("GET", lp(mid), "", http.StatusNotFound)
	lib.mustDo("POST", lp(mid)+"/remove", "", http.StatusNotFound)
	lib.mustDo("POST", "/api/v1/books/"+bid+"/duplicate-cover/remove", "", http.StatusNotFound)
	lib.mustDo("GET", "/api/v1/books/"+bid+"/duplicate-cover/0/image", "", http.StatusNotFound)
	if strings.Contains(reader.mustDo("GET", "/api/v1/libraries", "", 200).Body.String(), "duplicate_covers") {
		t.Error("readers do not see duplicate cover counts")
	}

	// Read-only: never removed.
	admin.mustDo("POST", "/api/v1/books/"+strconv.FormatInt(rbook, 10)+"/duplicate-cover/remove", "", http.StatusBadRequest)
	lib.mustDo("POST", lp(rid)+"/remove", "", http.StatusBadRequest)

	// Managed: a bad choice, then the removal; the job is in the history.
	admin.mustDo("POST", "/api/v1/books/"+bid+"/duplicate-cover/remove", `{"keep":7}`, http.StatusBadRequest)
	rec = admin.mustDo("POST", "/api/v1/books/"+bid+"/duplicate-cover/remove", `{"keep":0}`, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"kind":"cover"`) || !strings.Contains(rec.Body.String(), `"status":"done"`) {
		t.Errorf("job: %s", rec.Body)
	}
	admin.mustDo("POST", "/api/v1/books/"+bid+"/duplicate-cover/remove", "", http.StatusConflict)
	rec = admin.mustDo("GET", "/api/v1/conversions?library="+strconv.FormatInt(mid, 10), "", 200)
	if !strings.Contains(rec.Body.String(), `"kind":"cover"`) {
		t.Errorf("history: %s", rec.Body)
	}
	if l := check(mid); len(l.Items) != 0 || l.Counts.Flagged != 0 {
		t.Errorf("still flagged: %+v", l)
	}
}

func TestCoverPageRemoveAPI(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	root := t.TempDir()
	mediatest.Write(t, root, "S/S v01.cbz", mediatest.Zip(
		mediatest.File{Name: "p1.jpg", Data: dupPic(1, 90)},
		mediatest.File{Name: "p2.jpg", Data: dupPic(2, 90)},
		mediatest.File{Name: "p3.jpg", Data: dupPic(3, 90)},
		mediatest.File{Name: "p4.jpg", Data: dupPic(4, 90)},
	))
	admin.mustDo("POST", "/api/v1/libraries", `{"name":"M","kind":"manga","mode":"managed","target_format":"cbz","paths":`+quoteJSON(root)+`}`, http.StatusCreated)
	ts.scans.Wait()
	var id int64
	ts.db.QueryRow(`SELECT id FROM books`).Scan(&id)
	book := "/api/v1/books/" + strconv.FormatInt(id, 10)

	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password 123","role":"reader"}`, http.StatusCreated)
	ts.login("reader", "reader password 123").mustDo("POST", book+"/cover-page/remove", `{"page":2,"pages":4}`, http.StatusForbidden)

	if body := admin.mustDo("GET", book+"/duplicate-cover", "", 200).Body.String(); !strings.Contains(body, `"keep_days":30`) {
		t.Errorf("duplicate-cover: %s", body)
	}
	version := func() string {
		var v struct {
			Version string `json:"version"`
		}
		json.Unmarshal(admin.mustDo("GET", book+"/pages", "", 200).Body.Bytes(), &v)
		return v.Version
	}
	before := version()
	file := admin.mustDo("GET", book+"/file", "", 200)
	etag := file.Header().Get("ETag")
	if before == "" || etag == "" || file.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("version %q, headers %v", before, file.Header())
	}
	cached := *admin
	cached.header = http.Header{"If-None-Match": {etag}}
	cached.mustDo("GET", book+"/file", "", http.StatusNotModified)

	for _, body := range []string{``, `{}`, `{"page":3,"pages":4}`, `{"page":2}`, `{"page":2,"pages":4,"doc":"x"}`, `{"doc":""}`, `{"doc":"x.xhtml"}`, `{"keep":1}`} {
		admin.mustDo("POST", book+"/cover-page/remove", body, http.StatusBadRequest)
	}
	admin.mustDo("POST", book+"/cover-page/remove", `{"page":2,"pages":9}`, http.StatusConflict)
	rec := admin.mustDo("POST", book+"/cover-page/remove", `{"page":2,"pages":4}`, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"kind":"cover"`) {
		t.Errorf("job: %s", rec.Body)
	}
	admin.mustDo("POST", book+"/cover-page/remove", `{"page":2,"pages":4}`, http.StatusConflict)

	if after := version(); after == before {
		t.Error("the version did not change")
	}
	if now := cached.mustDo("GET", book+"/file", "", 200); now.Header().Get("ETag") == etag {
		t.Error("the ETag did not change")
	}
}
