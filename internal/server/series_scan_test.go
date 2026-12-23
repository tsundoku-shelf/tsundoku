package server

import (
	"encoding/json"
	"image/color"
	"net/http"
	"strconv"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
)

func TestSeriesScanAPI(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()

	root := t.TempDir()
	page := func(n uint8) []byte {
		return mediatest.Zip(mediatest.File{Name: "1.png", Data: mediatest.PNG(40, 60, color.RGBA{n, 2, 3, 255})})
	}
	mediatest.Write(t, root, "Saga/Saga v01.cbz", page(1))
	admin.mustDo("POST", "/api/v1/libraries", `{"name":"Manga","root_path":`+strconv.Quote(root)+`,"kind":"manga"}`, http.StatusCreated)
	ts.scans.Wait()
	var id int64
	if err := ts.db.QueryRow(`SELECT id FROM series`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	url := "/api/v1/series/" + strconv.FormatInt(id, 10) + "/scan"

	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password","role":"reader","library_ids":[1]}`, http.StatusCreated)
	reader := ts.login("reader", "reader password")
	reader.mustDo("POST", url, "", http.StatusForbidden)
	reader.mustDo("GET", url, "", http.StatusForbidden)

	// A librarian without access to the library does not know the series.
	admin.mustDo("PUT", "/api/v1/users/2", `{"current_password":"correct horse battery","username":"reader","role":"librarian","library_ids":[]}`, http.StatusOK)
	librarian := ts.login("reader", "reader password")
	librarian.mustDo("POST", url, "", http.StatusNotFound)
	librarian.mustDo("GET", url, "", http.StatusNotFound)
	admin.mustDo("POST", "/api/v1/series/999/scan", "", http.StatusNotFound)

	admin.mustDo("PUT", "/api/v1/users/2", `{"current_password":"correct horse battery","username":"reader","role":"librarian","library_ids":[1]}`, http.StatusOK)
	librarian = ts.login("reader", "reader password")
	mediatest.Write(t, root, "Saga/Saga v02.cbz", page(2))
	var st library.SeriesStatus
	if err := json.Unmarshal(librarian.mustDo("POST", url, "", http.StatusAccepted).Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	ts.scans.Wait()
	rec := librarian.mustDo("GET", url, "", http.StatusOK)
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || st.Running || st.Error != "" || st.NewVolumes != 1 {
		t.Fatalf("status: %s", rec.Body)
	}
}
