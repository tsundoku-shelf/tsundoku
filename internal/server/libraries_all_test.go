package server

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
)

// getList reads a paged list as the given test user.
func (e *searchEnv) getList(user, path string) (total int, ids []int64, covers map[int64][]string) {
	e.t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("X-Test-User", user)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		e.t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body)
	}
	var out struct {
		Total int `json:"total"`
		Items []struct {
			ID           int64    `json:"id"`
			VolumeCovers []string `json:"volume_covers"`
			Summary      *string  `json:"summary"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		e.t.Fatal(err)
	}
	covers = map[int64][]string{}
	for _, it := range out.Items {
		ids = append(ids, it.ID)
		covers[it.ID] = it.VolumeCovers
		if it.Summary != nil {
			e.t.Errorf("%s: list item %d carries a summary", path, it.ID)
		}
	}
	return out.Total, ids, covers
}

// limit=all returns every series and standalone book in one response, beyond the 500 cap of a normal page, with the
// same volume covers and the same visibility rules as paging.
func TestListAllWithoutLimit(t *testing.T) {
	e := newSearchEnv(t)
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	const nSeries, nBooks = 700, 650
	for i := 0; i < nSeries; i++ {
		id := 100 + i
		rating := any(nil)
		if i%7 == 0 {
			rating = "Adult"
		}
		tx.Exec(`INSERT INTO series (id, library_id, title, age_rating) VALUES (?, 1, ?, ?)`, id, fmt.Sprintf("S%04d", i), rating)
		for v := 1; v <= 8; v++ {
			tx.Exec(`INSERT INTO books (series_id, library_id, path, format, title, number, size_bytes, has_cover)
				VALUES (?, 1, ?, 'cbz', ?, ?, 1, 1)`, id, fmt.Sprintf("/lib/m/%d/%d", id, v), fmt.Sprintf("v%d", v), v)
		}
	}
	for i := 0; i < nBooks; i++ {
		tx.Exec(`INSERT INTO books (library_id, path, format, title, size_bytes) VALUES (1, ?, 'epub', ?, 1)`,
			fmt.Sprintf("/lib/m/solo%d", i), fmt.Sprintf("B%04d", i))
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	total, ids, covers := e.getList("admin", "/libraries/1/series?limit=all")
	wantSeries := nSeries + 2 // fixture has two series in library 1
	if total != wantSeries || len(ids) != wantSeries {
		t.Fatalf("admin series: total %d, got %d, want %d", total, len(ids), wantSeries)
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			t.Fatalf("series %d twice", id)
		}
		seen[id] = true
	}
	// Eight volumes, all below the cap: every one has its own cover URL (the fan shows up to maxVolumeCovers = FAN_MAX).
	if got := covers[100]; len(got) != 8 || got[0] == "" || got[7] == "" {
		t.Errorf("volume covers of series 100 = %v", got)
	}
	// Same covers as a normal page.
	_, pageIDs, pageCovers := e.getList("admin", "/libraries/1/series?limit=50")
	for _, id := range pageIDs {
		if fmt.Sprint(pageCovers[id]) != fmt.Sprint(covers[id]) {
			t.Errorf("series %d: page covers %v, all covers %v", id, pageCovers[id], covers[id])
		}
	}

	// Books: all standalone ones (nBooks + the fixture's Tränenmeer), without series volumes.
	total, ids, _ = e.getList("admin", "/libraries/1/books?standalone=1&limit=all")
	if total != nBooks+1 || len(ids) != nBooks+1 {
		t.Errorf("admin standalone books: total %d, got %d, want %d", total, len(ids), nBooks+1)
	}
	// A normal request is still capped.
	if _, ids, _ = e.getList("admin", "/libraries/1/books?standalone=1&limit=9999"); len(ids) != 500 {
		t.Errorf("capped page has %d items", len(ids))
	}

	// Visibility is the same: the kid does not see the adult-rated series (every 7th, plus the fixture's one).
	adult := (nSeries+6)/7 + 1
	total, ids, _ = e.getList("kid", "/libraries/1/series?limit=all")
	if want := wantSeries - adult; total != want || len(ids) != want {
		t.Errorf("kid series: total %d, got %d, want %d", total, len(ids), want)
	}
	// A library the reader may not see stays hidden.
	req := httptest.NewRequest("GET", "/libraries/2/series?limit=all", nil)
	req.Header.Set("X-Test-User", "reader")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != 404 {
		t.Errorf("library 2 for reader = %d", rec.Code)
	}
}
