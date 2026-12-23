package server

import (
	"fmt"
	"net/http"
	"testing"
)

type volEditRow struct {
	Number float64 `json:"number"`
	Status string  `json:"status"`
	Owned  *struct {
		ID          int64    `json:"id"`
		Title       string   `json:"title"`
		Authors     []string `json:"authors"`
		ReleaseDate string   `json:"release_date"`
		Edited      bool     `json:"edited"`
	} `json:"owned"`
	Provider struct {
		Title       string   `json:"title"`
		ReleaseDate string   `json:"release_date"`
		Sources     []string `json:"sources"`
	} `json:"provider"`
	Manual struct {
		Title       string `json:"title"`
		Author      string `json:"author"`
		ReleaseDate string `json:"release_date"`
	} `json:"manual"`
	Hidden bool `json:"hidden"`
	Added  bool `json:"added"`
}

type volEdit struct {
	Total         int  `json:"total"`
	TotalManual   bool `json:"total_manual"`
	TotalLocked   bool `json:"total_locked"`
	ProviderTotal *struct {
		Value    int    `json:"value"`
		Provider string `json:"provider"`
	} `json:"provider_total"`
	Rows     []volEditRow `json:"rows"`
	Unlisted []struct {
		Number      float64 `json:"number"`
		Title       string  `json:"title"`
		ReleaseDate string  `json:"release_date"`
	} `json:"unlisted"`
}

func (v volEdit) row(n float64) *volEditRow {
	for i := range v.Rows {
		if v.Rows[i].Number == n {
			return &v.Rows[i]
		}
	}
	return nil
}

func TestVolumesEditPermissions(t *testing.T) {
	_, _, librarian, limited, reader := volumesFixture(t)
	anon := librarian.ts.client()
	anon.mustDo("GET", "/api/v1/series/1/volumes-edit", "", http.StatusUnauthorized)
	reader.mustDo("GET", "/api/v1/series/1/volumes-edit", "", http.StatusForbidden)
	reader.mustDo("PUT", "/api/v1/series/1/volumes", `{"volumes":[]}`, http.StatusForbidden)
	librarian.mustDo("GET", "/api/v1/series/1/volumes-edit", "", http.StatusOK)
	// A series of a library the librarian may not see does not exist for them.
	limited.mustDo("GET", "/api/v1/series/2/volumes-edit", "", http.StatusNotFound)
	limited.mustDo("PUT", "/api/v1/series/2/volumes", `{"volumes":[]}`, http.StatusNotFound)
	librarian.mustDo("GET", "/api/v1/series/99/volumes-edit", "", http.StatusNotFound)
}

func TestVolumesEditUnlisted(t *testing.T) {
	ts, _, librarian, _, _ := volumesFixture(t)
	v := decodeJSON[volEdit](t, librarian.mustDo("GET", "/api/v1/series/1/volumes-edit", "", http.StatusOK))
	if v.Unlisted == nil || len(v.Unlisted) != 0 {
		t.Fatalf("unlisted: %+v", v.Unlisted)
	}
	// Undated volumes the plan does not count have no row, but are listed apart.
	if _, err := ts.db.Exec(`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title)
		VALUES (1, 2.5, '', 'fake', 'Zwischenband'), (1, 0, '', 'fake', '')`); err != nil {
		t.Fatal(err)
	}
	v = decodeJSON[volEdit](t, librarian.mustDo("GET", "/api/v1/series/1/volumes-edit", "", http.StatusOK))
	if fmt.Sprint(v.Unlisted) != "[{0  } {2.5 Zwischenband }]" || v.row(0) != nil || v.row(2.5) != nil {
		t.Fatalf("unlisted: %+v, rows: %+v", v.Unlisted, v.Rows)
	}
	// A series marked as complete still lists its missing and hidden volumes.
	if _, err := ts.db.Exec(`UPDATE series SET marked_complete = 1 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	librarian.mustDo("PUT", "/api/v1/series/1/volumes", `{"volumes":[{"number":5,"hidden":true}]}`, http.StatusOK)
	v = decodeJSON[volEdit](t, librarian.mustDo("GET", "/api/v1/series/1/volumes-edit", "", http.StatusOK))
	if r := v.row(3); r == nil || r.Status != "missing" {
		t.Fatalf("row 3: %+v", r)
	}
	if r := v.row(5); r == nil || !r.Hidden {
		t.Fatalf("row 5: %+v", r)
	}
}

func TestVolumesEditRoundTrip(t *testing.T) {
	ts, admin, librarian, _, reader := volumesFixture(t)
	v := decodeJSON[volEdit](t, librarian.mustDo("GET", "/api/v1/series/1/volumes-edit", "", http.StatusOK))
	if v.Total != 6 || len(v.Rows) != 8 {
		t.Fatalf("rows: %+v", v)
	}
	if r := v.row(1); r.Status != "owned" || r.Owned == nil || r.Owned.ID != 1 {
		t.Fatalf("row 1: %+v", r)
	}
	if r := v.row(3); r.Status != "missing" || r.Provider.Title != "Der Schwarze Schwertkämpfer" || len(r.Provider.Sources) != 1 || r.Provider.Sources[0] != "fake" {
		t.Fatalf("row 3: %+v", r)
	}
	if r := v.row(7); r.Status != "announced" || r.Provider.ReleaseDate != "2999-01-06" {
		t.Fatalf("row 7: %+v", r)
	}
	if r := v.row(4.5); r.Status != "owned" {
		t.Fatalf("row 4.5: %+v", r)
	}

	// Title and date by hand, a volume beyond the total, and a wrong provider volume hidden.
	body := `{"volumes":[
		{"number":3,"title":"Mein Titel","author":"A, B","release_date":"2001-02"},
		{"number":5,"hidden":true},
		{"number":9,"title":"Neu","added":true,"release_date":"2999-01"}]}`
	v = decodeJSON[volEdit](t, librarian.mustDo("PUT", "/api/v1/series/1/volumes", body, http.StatusOK))
	if r := v.row(3); r.Manual.Title != "Mein Titel" || r.Manual.Author != "A, B" || r.Manual.ReleaseDate != "2001-02" || r.Provider.Title != "Der Schwarze Schwertkämpfer" {
		t.Fatalf("row 3: %+v", r)
	}
	if r := v.row(5); !r.Hidden || r.Status != "" {
		t.Fatalf("row 5: %+v", r)
	}
	if r := v.row(9); !r.Added || r.Status != "announced" {
		t.Fatalf("row 9: %+v", r)
	}
	// The series page sees it: 5 is no gap, 9 is announced, 3 has the hand title.
	s := volumes(t, reader, 1, http.StatusOK)
	if fmt.Sprint(s.Missing) != "[3 6]" || s.Titles["3"] != "Mein Titel" || len(s.Announced) != 2 || s.Announced[1].Number != 9 {
		t.Fatalf("status: %+v", s)
	}
	// A metadata run replaces the known volumes; the hand list stays.
	if _, err := ts.db.Exec(`DELETE FROM series_known_volumes`); err != nil {
		t.Fatal(err)
	}
	if s := volumes(t, reader, 1, http.StatusOK); s.Titles["3"] != "Mein Titel" || fmt.Sprint(s.Missing) != "[3 6]" {
		t.Fatalf("after a run: %+v", s)
	}
	// Empty overrides unset a row; a hidden volume comes back.
	body = `{"volumes":[{"number":3},{"number":5,"hidden":false}],"removed":[9]}`
	v = decodeJSON[volEdit](t, librarian.mustDo("PUT", "/api/v1/series/1/volumes", body, http.StatusOK))
	if r := v.row(3); r.Manual.Title != "" || r.Hidden || v.row(5).Hidden || v.row(9) != nil {
		t.Fatalf("reset: %+v", v)
	}
	var n int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM series_manual_volumes`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows left: %d %v", n, err)
	}
	_ = admin
}

func TestVolumesEditValidation(t *testing.T) {
	_, _, librarian, _, _ := volumesFixture(t)
	for _, body := range []string{
		`{"volumes":[{"number":0}]}`,
		`{"volumes":[{"number":-1}]}`,
		`{"volumes":[{"number":10001}]}`,
		`{"volumes":[{"number":3},{"number":3}]}`,
		`{"volumes":[{"number":3,"release_date":"May 2020"}]}`,
		`{"volumes":[{"number":3,"title":"` + fmt.Sprintf("%0600d", 1) + `"}]}`,
		`{"volumes":[{"number":1,"book_id":2}]}`,
		`{"total":-3}`,
		`{"total":2.5}`,
		`{"volumes":[],"bogus":1}`,
	} {
		librarian.mustDo("PUT", "/api/v1/series/1/volumes", body, http.StatusBadRequest)
	}
}

func TestVolumesEditOwnedBookBecomesManualAndLocked(t *testing.T) {
	ts, _, librarian, _, _ := volumesFixture(t)
	body := `{"volumes":[{"number":2,"book_id":10,"title":"Die Brandmarke","author":"Kentaro Miura, Studio Gaga","release_date":"1991-03-01"}]}`
	v := decodeJSON[volEdit](t, librarian.mustDo("PUT", "/api/v1/series/1/volumes", body, http.StatusOK))
	if r := v.row(2); r.Owned == nil || r.Owned.Title != "Die Brandmarke" || r.Owned.ReleaseDate != "1991-03-01" || fmt.Sprint(r.Owned.Authors) != "[Kentaro Miura Studio Gaga]" {
		t.Fatalf("row 2: %+v", r)
	}
	var kind string
	if err := ts.db.QueryRow(`SELECT kind FROM metadata_field_sources WHERE target_type = 'book' AND target_id = 10 AND field = 'title'`).Scan(&kind); err != nil || kind != "manual" {
		t.Fatalf("title source: %q %v", kind, err)
	}
	var locked int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM book_locked_fields WHERE book_id = 10 AND field IN ('title', 'authors', 'release_date')`).Scan(&locked); err != nil || locked != 3 {
		t.Fatalf("locked: %d %v", locked, err)
	}
	if r := v.row(2); !r.Owned.Edited || v.row(1).Owned.Edited {
		t.Fatalf("edited flags: %+v %+v", r.Owned, v.row(1).Owned)
	}
	// Nothing in the hand-kept table for an owned volume; unchanged fields are not locked.
	var n int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM series_manual_volumes`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("manual rows: %d %v", n, err)
	}
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM book_locked_fields WHERE book_id = 10 AND field = 'number'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("number locked: %d %v", n, err)
	}
	// Renumbering the book moves the volume.
	body = `{"volumes":[{"number":2,"new_number":3,"book_id":10,"title":"Die Brandmarke","author":"Kentaro Miura, Studio Gaga","release_date":"1991-03-01"}]}`
	v = decodeJSON[volEdit](t, librarian.mustDo("PUT", "/api/v1/series/1/volumes", body, http.StatusOK))
	if r := v.row(3); r.Status != "owned" || r.Owned == nil || r.Owned.ID != 10 {
		t.Fatalf("renumbered: %+v", v.row(3))
	}
	// A hidden flag on an owned number is ignored.
	v = decodeJSON[volEdit](t, librarian.mustDo("PUT", "/api/v1/series/1/volumes", `{"volumes":[{"number":4,"hidden":true}]}`, http.StatusOK))
	if r := v.row(4); r.Hidden || r.Status != "owned" {
		t.Fatalf("owned hidden: %+v", r)
	}
}

func TestVolumesEditTotal(t *testing.T) {
	ts, _, librarian, _, reader := volumesFixture(t)
	if _, err := ts.db.Exec(`INSERT INTO metadata_field_sources (target_type, target_id, field, provider, kind) VALUES ('series', 1, 'total_volumes', 'fake', 'provider')`); err != nil {
		t.Fatal(err)
	}
	v := decodeJSON[volEdit](t, librarian.mustDo("GET", "/api/v1/series/1/volumes-edit", "", http.StatusOK))
	if v.ProviderTotal == nil || v.ProviderTotal.Value != 6 || v.ProviderTotal.Provider != "fake" || v.TotalManual {
		t.Fatalf("provider total: %+v", v)
	}
	v = decodeJSON[volEdit](t, librarian.mustDo("PUT", "/api/v1/series/1/volumes", `{"total":8,"volumes":[]}`, http.StatusOK))
	if v.Total != 8 || !v.TotalManual || !v.TotalLocked || v.ProviderTotal != nil || v.row(8) == nil || v.row(8).Status != "missing" {
		t.Fatalf("manual total: %+v", v)
	}
	if s := volumes(t, reader, 1, http.StatusOK); fmt.Sprint(s.Missing) != "[3 5 6 8]" {
		t.Fatalf("missing: %v", s.Missing)
	}
	// Resetting hands the total back to the providers: no lock, no manual origin.
	v = decodeJSON[volEdit](t, librarian.mustDo("PUT", "/api/v1/series/1/volumes", `{"reset_total":true,"volumes":[]}`, http.StatusOK))
	if v.TotalManual || v.TotalLocked {
		t.Fatalf("after reset: %+v", v)
	}
}
