package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

type itemsResponse struct {
	Total int `json:"total"`
	Items []struct {
		Type   string `json:"type"`
		Series *struct {
			ID           int64    `json:"id"`
			Title        string   `json:"title"`
			Banner       int64    `json:"banner"`
			VolumeCovers []string `json:"volume_covers"`
			VolumeColors []string `json:"volume_colors"`
			VolumeTitles []string `json:"volume_titles"`
		} `json:"series"`
		Book *struct {
			ID         int64  `json:"id"`
			Title      string `json:"title"`
			CoverColor string `json:"cover_color"`
			Progress   *struct {
				Percent float64 `json:"percent"`
			} `json:"progress"`
		} `json:"book"`
	} `json:"items"`
}

func (e *searchEnv) items(user, path string) (int, itemsResponse) {
	e.t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	var out itemsResponse
	if rec.Code == 200 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			e.t.Fatal(err)
		}
	}
	return rec.Code, out
}

func (itemsResponse) names(r itemsResponse) []string {
	var out []string
	for _, it := range r.Items {
		if it.Series != nil {
			out = append(out, "s:"+it.Series.Title)
		} else {
			out = append(out, "b:"+it.Book.Title)
		}
	}
	return out
}

// The shelf list mixes series and standalone volumes and sorts them by title, ignoring case and leading articles.
func TestLibraryItemsMixedAndSorted(t *testing.T) {
	e := newSearchEnv(t)
	e.exec(`INSERT INTO series (id, library_id, title) VALUES (10, 1, 'Berserk'), (11, 1, 'the Aeon'), (12, 1, 'Zorro')`)
	e.exec(`INSERT INTO books (id, library_id, path, format, title, size_bytes, has_cover, cover_color) VALUES
		(20, 1, '/lib/m/a', 'epub', 'Der Anfang', 1, 1, '#aa3322'), (21, 1, '/lib/m/b', 'epub', 'cherry', 1, 0, NULL)`)
	e.exec(`INSERT INTO books (id, series_id, library_id, path, format, title, number, size_bytes, has_cover, cover_color)
		VALUES (30, 10, 1, '/lib/m/v1', 'cbz', 'The Black Swordsman', 1, 1, 1, '#112233'), (31, 10, 1, '/lib/m/v2', 'cbz', 'berserk', 2, 1, 1, '#223344')`)
	e.exec(`INSERT INTO read_progress (user_id, book_id, locator, percent) VALUES (1, 20, 'x', 0.4)`)

	code, out := e.items("admin", "/libraries/1/items")
	if code != 200 {
		t.Fatalf("status %d", code)
	}
	// "the Aeon" sorts under A ("Aeon, the"), "Der Anfang" as well ("Anfang, Der"): Aeon before Anfang.
	want := []string{"s:the Aeon", "b:Der Anfang", "s:Berserk", "b:cherry", "s:Drachenreiter", "s:Tränen der Nacht", "b:Tränenmeer", "s:Zorro"}
	got := out.names(out)
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order: got %v, want %v", got, want)
		}
	}
	if out.Total != len(want) {
		t.Errorf("total %d", out.Total)
	}
	for _, it := range out.Items {
		if it.Book != nil && it.Book.ID == 20 {
			if it.Book.CoverColor != "#aa3322" || it.Book.Progress == nil || it.Book.Progress.Percent != 0.4 {
				t.Errorf("book 20: %+v", it.Book)
			}
		}
		if it.Series != nil && it.Series.ID == 10 {
			if len(it.Series.VolumeColors) != 2 || it.Series.VolumeColors[0] != "#112233" || len(it.Series.VolumeCovers) != 2 {
				t.Errorf("series 10: %+v", it.Series)
			}
			// Parallel to the covers; a volume titled like the series keeps its title.
			if got := it.Series.VolumeTitles; len(got) != 2 || got[0] != "The Black Swordsman" || got[1] != "berserk" {
				t.Errorf("volume titles %q", got)
			}
		}
	}

	// Visibility: the kid does not get the adult series; a library the reader cannot see is hidden; no session, no list.
	_, kid := e.items("kid", "/libraries/1/items")
	for _, n := range kid.names(kid) {
		if n == "s:Tränen der Nacht" {
			t.Errorf("kid sees the adult series: %v", kid.names(kid))
		}
	}
	if code, _ := e.items("reader", "/libraries/2/items"); code != 404 {
		t.Errorf("library 2 for reader = %d", code)
	}
	if code, _ := e.items("", "/libraries/1/items"); code != 401 {
		t.Errorf("no session = %d", code)
	}
}

func TestSeriesBannerEndpoint(t *testing.T) {
	e := newSearchEnv(t)
	get := func(user, path string) int {
		req := httptest.NewRequest("GET", path, nil)
		if user != "" {
			req.Header.Set("X-Test-User", user)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec.Code
	}
	// Series 1 and 2 (adult) have no picture yet.
	if c := get("admin", "/series/1/banner"); c != 404 {
		t.Errorf("no picture: %d", c)
	}
	e.exec(`UPDATE series SET banner_source = 'file', banner_version = 1700000000 WHERE id IN (1, 2)`)
	if c := get("admin", "/series/1/banner"); c != 404 {
		t.Errorf("version set but file missing: %d", c)
	}
	p := library.SeriesBannerPath(e.data, 1)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{1, 2} {
		if err := os.WriteFile(library.SeriesBannerPath(e.data, id), []byte("\xff\xd8jpeg"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if c := get("admin", "/series/1/banner"); c != 200 {
		t.Errorf("admin: %d", c)
	}
	if c := get("reader", "/series/1/banner"); c != 200 {
		t.Errorf("reader: %d", c)
	}
	if c := get("", "/series/1/banner"); c != 401 {
		t.Errorf("no session: %d", c)
	}
	// Same checks as the series cover: the reader has no access to library 2, the kid not to the adult series.
	e.exec(`UPDATE series SET banner_source = 'file', banner_version = 1 WHERE id = 3`)
	if c := get("reader", "/series/3/banner"); c != 404 {
		t.Errorf("library without access: %d", c)
	}
	if c := get("kid", "/series/2/banner"); c != 404 {
		t.Errorf("age-restricted series: %d", c)
	}
	// The series JSON announces the picture.
	_, out := e.items("admin", "/libraries/1/items")
	for _, it := range out.Items {
		if it.Series != nil && it.Series.ID == 1 && it.Series.Banner != 1700000000 {
			t.Errorf("banner version %d", it.Series.Banner)
		}
	}
}

// A series with one volume that is not going on is shown like a standalone volume: the shelf gets its volume as
// one_shot, with the reader's progress. The rule is the one the naming uses.
func TestLibraryItemsOneShot(t *testing.T) {
	e := newSearchEnv(t)
	e.exec(`INSERT INTO series (id, library_id, title, status, total_volumes) VALUES
		(10, 1, 'Ended One', 'ended', NULL), (11, 1, 'Ongoing One', 'ongoing', NULL),
		(12, 1, 'Total One', NULL, 1), (13, 1, 'Ended Two', 'ended', NULL), (14, 1, 'Stem One', NULL, NULL),
		(15, 1, 'Other Stem', NULL, NULL)`)
	e.exec(`INSERT INTO books (id, series_id, library_id, path, format, title, number, size_bytes, has_cover) VALUES
		(30, 10, 1, '/lib/m/Ended One/v1.cbz', 'cbz', 'Ended One', 1, 1, 1),
		(31, 11, 1, '/lib/m/Ongoing One/v1.cbz', 'cbz', 'Ongoing One', 1, 1, 1),
		(32, 12, 1, '/lib/m/Total One/v1.cbz', 'cbz', 'Total One', 1, 1, 1),
		(33, 13, 1, '/lib/m/Ended Two/v1.cbz', 'cbz', 'Ended Two 1', 1, 1, 1),
		(34, 13, 1, '/lib/m/Ended Two/v2.cbz', 'cbz', 'Ended Two 2', 2, 1, 1),
		(35, 14, 1, '/lib/m/Stem One/Stem One.cbz', 'cbz', 'Stem One', NULL, 1, 1),
		(36, 15, 1, '/lib/m/Other Stem/Something Else.cbz', 'cbz', 'Something Else', NULL, 1, 1)`)
	e.exec(`INSERT INTO read_progress (user_id, book_id, locator, percent) VALUES (1, 30, 'x', 0.25)`)

	req := httptest.NewRequest("GET", "/libraries/1/items", nil)
	req.Header.Set("X-Test-User", "admin")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	var out struct {
		Items []struct {
			Series *struct {
				Title   string `json:"title"`
				OneShot *struct {
					ID       int64  `json:"id"`
					Path     string `json:"path"`
					Progress *struct {
						Percent float64 `json:"percent"`
					} `json:"progress"`
				} `json:"one_shot"`
			} `json:"series"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, it := range out.Items {
		if it.Series == nil {
			continue
		}
		got[it.Series.Title] = it.Series.OneShot != nil
		if it.Series.Title == "Ended One" {
			os := it.Series.OneShot
			if os == nil || os.ID != 30 || os.Progress == nil || os.Progress.Percent != 0.25 {
				t.Errorf("Ended One: one_shot = %+v", os)
			}
		}
	}
	want := map[string]bool{"Ended One": true, "Ongoing One": false, "Total One": true, "Ended Two": false, "Stem One": true, "Other Stem": false}
	for title, w := range want {
		if g, ok := got[title]; !ok || g != w {
			t.Errorf("%s: one_shot set = %v (listed %v), want %v", title, g, ok, w)
		}
	}
}
