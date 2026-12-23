package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
)

type previewResp struct {
	Title   string `json:"title"`
	Author  string `json:"author"`
	Total   *int   `json:"total"`
	Volumes []struct {
		Number   float64 `json:"number"`
		Released bool    `json:"released"`
		Extra    bool    `json:"extra"`
	} `json:"volumes"`
	SeriesID      *int64 `json:"series_id"`
	LibraryID     *int64 `json:"library_id"`
	Language      string `json:"language"`
	RequestStatus string `json:"request_status"`
	CanWatch      bool   `json:"can_watch"`
}

type createdSeries struct {
	SeriesID  int64     `json:"series_id"`
	Created   bool      `json:"created"`
	Requested int       `json:"requested"`
	Existing  int       `json:"existing"`
	Skipped   []float64 `json:"skipped"`
}

func TestCreateSeriesFromSearch(t *testing.T) {
	ts, admin, librarian, limited, reader := metadataFixture(t)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"other","password":"a long password for other","role":"reader","library_ids":[1,2,3]}`, http.StatusCreated)
	exec(t, ts, `INSERT INTO libraries (id, name, root_path, kind, mode) VALUES (3, 'Managed', '/lib/managed', 'book', 'managed')`)
	exec(t, ts, `INSERT INTO user_libraries (user_id, library_id) SELECT id, 3 FROM users WHERE username IN ('librarian', 'reader', 'other')`)
	other := ts.login("other", "a long password for other")

	fake := metadatatest.New("lookup")
	fake.AddSeries(metadata.SeriesMetadata{
		Common:  metadata.Common{ExternalID: "series:x", Title: "Saga", Authors: []metadata.Person{{Name: "Ann Writer"}}},
		Status:  metadata.StatusOngoing,
		Volumes: []metadata.VolumeMetadata{{Number: 1}, {Number: 2}, {Number: 3}, {Number: 3.5}, {Number: 4, ReleaseDate: "2999-01-01"}},
	}).AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "bare", Title: "Bare"}})
	ts.meta.Registry.Register(fake.Factory())
	admin.mustDo("PUT", "/api/v1/metadata/providers/lookup", `{"enabled":true}`, http.StatusOK)

	hit := func(c *client) (seriesID *int64) {
		t.Helper()
		res := decodeJSON[struct {
			Items []struct {
				Key, Kind string
				SeriesID  *int64 `json:"series_id"`
				InLibrary bool   `json:"in_library"`
				Refs      []metadata.EntryRef
			}
		}](t, c.mustDo("GET", "/api/v1/requests/search?q=saga&type=book", "", http.StatusOK))
		for _, h := range res.Items {
			if h.Kind == "series" {
				if h.Key != "series:lookup:series:x" || len(h.Refs) != 1 || h.InLibrary != (h.SeriesID != nil) {
					t.Fatalf("hit: %+v", h)
				}
				return h.SeriesID
			}
		}
		t.Fatalf("no series hit: %+v", res)
		return nil
	}
	if hit(reader) != nil {
		t.Fatal("nothing in the library yet")
	}

	p := decodeJSON[previewResp](t, reader.mustDo("GET", "/api/v1/requests/series?type=book&ref=lookup:series:x&lang=de", "", http.StatusOK))
	if p.Title != "Saga" || p.Author != "Ann Writer" || p.Total != nil || len(p.Volumes) != 5 || p.SeriesID != nil ||
		p.LibraryID == nil || *p.LibraryID != 3 || p.Language != "de" || p.RequestStatus != "pending" || p.CanWatch ||
		!p.Volumes[3].Extra || !p.Volumes[3].Released || p.Volumes[4].Released {
		t.Fatalf("preview: %+v", p)
	}
	reader.mustDo("GET", "/api/v1/requests/series?type=book&ref=lookup:nothing", "", http.StatusNotFound)

	post := func(c *client, body string, want int) createdSeries {
		t.Helper()
		rec := c.mustDo("POST", "/api/v1/requests/series", `{"media_type":"book",`+body+`}`, want)
		return decodeJSON[createdSeries](t, rec)
	}
	for field, body := range map[string]string{
		"library_id": `"refs":[{"provider":"lookup","id":"series:x"}],"library_id":2,"numbers":[1]`,
		"refs":       `"refs":[],"library_id":3,"numbers":[1]`,
		"numbers":    `"refs":[{"provider":"lookup","id":"series:x"}],"library_id":3,"numbers":[]`,
		"total":      `"refs":[{"provider":"lookup","id":"series:x"}],"library_id":3,"numbers":[1],"total":5000`,
	} {
		rec := reader.mustDo("POST", "/api/v1/requests/series", `{"media_type":"book",`+body+`}`, http.StatusBadRequest)
		if !strings.Contains(rec.Body.String(), `"field":"`+field+`"`) {
			t.Errorf("%s: %s", field, rec.Body)
		}
	}
	// Nothing a reader chose can be requested: no series either.
	reader.mustDo("POST", "/api/v1/requests/series", `{"media_type":"book","refs":[{"provider":"lookup","id":"series:x"}],"library_id":3,"numbers":[4]}`, http.StatusBadRequest)
	limited.mustDo("POST", "/api/v1/requests/series", `{"media_type":"book","refs":[{"provider":"lookup","id":"series:x"}],"library_id":3,"numbers":[1]}`, http.StatusBadRequest)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM series WHERE library_id = 3`); n != 0 {
		t.Fatalf("series left behind: %d", n)
	}

	got := post(reader, `"refs":[{"provider":"lookup","id":"series:x"}],"library_id":3,"language":"de","numbers":[1,2,4,9],"watch":true`, http.StatusCreated)
	if !got.Created || got.Requested != 2 || fmt.Sprint(got.Skipped) != "[4 9]" {
		t.Fatalf("create: %+v", got)
	}
	if s := ts.queryString(t, `SELECT wanted || ' ' || language || ' ' || scan_key FROM series WHERE id = ?`, got.SeriesID); s != "2 de manual:saga" {
		t.Errorf("series: %q", s)
	}
	if countRows(t, ts, `SELECT COUNT(*) FROM series_watch`) != 0 {
		t.Error("a reader cannot watch")
	}
	path := fmt.Sprintf("/api/v1/series/%d", got.SeriesID)
	// Nobody else sees the wish until it is approved.
	other.mustDo("GET", path, "", http.StatusNotFound)
	reader.mustDo("GET", path, "", http.StatusOK)
	librarian.mustDo("GET", path, "", http.StatusOK)
	if hit(other) != nil || hit(reader) == nil {
		t.Error("series_id follows visibility")
	}
	for _, p := range []string{"/api/v1/libraries/3/series", "/api/v1/libraries/3/items", "/api/v1/libraries/3/authors", "/api/v1/search?q=saga",
		path + "/volumes-status", "/api/v1/libraries"} {
		reader.mustDo("GET", p, "", http.StatusOK)
	}
	reader.mustDo("DELETE", path, "", http.StatusForbidden)

	// Approved, it is a wish of the house.
	exec(t, ts, `UPDATE requests SET status = 'approved' WHERE id = (SELECT MIN(id) FROM requests)`)
	other.mustDo("GET", path, "", http.StatusOK)

	// The same series again: used, not created twice; the librarian takes it over.
	again := post(librarian, `"refs":[{"provider":"lookup","id":"series:x"}],"library_id":3,"numbers":[1,3,3.5],"watch":true`, http.StatusOK)
	if again.Created || again.SeriesID != got.SeriesID || again.Requested != 2 || again.Existing != 1 {
		t.Fatalf("again: %+v", again)
	}
	if ts.queryString(t, `SELECT wanted FROM series WHERE id = ?`, got.SeriesID) != "1" || countRows(t, ts, `SELECT COUNT(*) FROM series_watch`) != 1 {
		t.Error("not taken over")
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM requests WHERE volume IN (3, 3.5) AND status = 'approved'`); n != 2 {
		t.Errorf("requests of the librarian: %d", n)
	}

	// Staff may create a series without requests; the total typed in counts when the providers know none.
	bare := post(librarian, `"refs":[{"provider":"lookup","id":"bare"}],"library_id":3,"total":3,"numbers":[]`, http.StatusCreated)
	if s := ts.queryString(t, `SELECT total_volumes || ' ' || wanted FROM series WHERE id = ?`, bare.SeriesID); s != "3 1" {
		t.Errorf("bare: %q", s)
	}

	librarian.mustDo("DELETE", "/api/v1/series/1", "", http.StatusConflict)
	librarian.mustDo("DELETE", path, "", http.StatusOK)
	librarian.mustDo("GET", path, "", http.StatusNotFound)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM requests WHERE status <> 'cancelled'`); n != 0 {
		t.Errorf("requests left: %d", n)
	}
}

func TestOPDSLeavesOutSeriesWithoutBooks(t *testing.T) {
	e := newOPDSEnv(t)
	e.exec(`INSERT INTO series (library_id, title, wanted) VALUES (2, 'Wished for', 1)`)
	for _, path := range []string{"/opds/v1.2/libraries/2", "/opds/v1.2/search?q=wished"} {
		if f := e.atom("admin", path); hasTitle(f, "Wished for") {
			t.Errorf("%s: %v", path, f.titles())
		}
	}
}
