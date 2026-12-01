package server

import (
	"encoding/json"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Jeansy91/tsundoku/internal/db"
	"github.com/Jeansy91/tsundoku/internal/library"
	"github.com/Jeansy91/tsundoku/internal/media/mediatest"
)

func TestHealthAndSPAFallback(t *testing.T) {
	conn, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	dist := fstest.MapFS{"index.html": {Data: []byte("<html>tsundoku</html>")}}
	scans := library.NewManager(t.Context(), &library.Scanner{DB: conn, DataDir: t.TempDir()}, 0)
	h := New(conn, dist, scans, t.TempDir())

	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/v1/health", http.StatusOK},
		{"/", http.StatusOK},
		{"/library/42", http.StatusOK}, // client-side route -> index.html
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.want {
			t.Errorf("%s: got %d, want %d", tc.path, rec.Code, tc.want)
		}
	}
}

func TestLibraryAPI(t *testing.T) {
	data := t.TempDir()
	conn, err := db.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	scans := library.NewManager(t.Context(), &library.Scanner{DB: conn, DataDir: data}, 0)
	h := New(conn, fstest.MapFS{"index.html": {Data: []byte("x")}}, scans, data)

	root := t.TempDir()
	mediatest.Write(t, root, "Saga/Saga v01.cbz", mediatest.Zip(
		mediatest.File{Name: "1.png", Data: mediatest.PNG(40, 60, color.RGBA{1, 2, 3, 255})}))

	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}

	if rec := do("POST", "/api/v1/libraries", `{"name":"Manga","root_path":"relative","kind":"manga"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("relative path: %d", rec.Code)
	}
	rec := do("POST", "/api/v1/libraries", `{"name":"Manga","root_path":`+strconv.Quote(root)+`,"kind":"manga"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := do("POST", "/api/v1/libraries", `{"name":"Nested","root_path":`+strconv.Quote(root+"/Saga")+`,"kind":"manga"}`); rec.Code != http.StatusConflict {
		t.Errorf("nested library: %d", rec.Code)
	}
	scans.Wait()

	var series struct {
		Total int `json:"total"`
		Items []struct {
			ID        int64  `json:"id"`
			Title     string `json:"title"`
			BookCount int    `json:"book_count"`
			CoverURL  string `json:"cover_url"`
		} `json:"items"`
	}
	rec = do("GET", "/api/v1/libraries/1/series", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &series); err != nil || series.Total != 1 || series.Items[0].Title != "Saga" || series.Items[0].BookCount != 1 {
		t.Fatalf("series: %s", rec.Body)
	}
	if rec := do("GET", series.Items[0].CoverURL, ""); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("series cover: %d", rec.Code)
	}
	rec = do("GET", "/api/v1/series/1", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"number":1`) {
		t.Errorf("series detail: %d %s", rec.Code, rec.Body)
	}
	rec = do("GET", "/api/v1/libraries/1/scan", "")
	if !strings.Contains(rec.Body.String(), `"added":1`) {
		t.Errorf("scan status: %s", rec.Body)
	}
	if rec := do("DELETE", "/api/v1/libraries/1", ""); rec.Code != http.StatusNoContent {
		t.Errorf("delete: %d", rec.Code)
	}
	if rec := do("GET", "/api/v1/books/1/cover", ""); rec.Code != http.StatusNotFound {
		t.Errorf("cover after delete: %d", rec.Code)
	}
}
