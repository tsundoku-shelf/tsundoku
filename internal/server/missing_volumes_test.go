package server

import (
	"fmt"
	"net/http"
	"testing"
)

type missingList struct {
	Items []struct {
		SeriesID  int64             `json:"series_id"`
		LibraryID int64             `json:"library_id"`
		Title     string            `json:"title"`
		Author    string            `json:"author"`
		AuthorID  *int64            `json:"author_id"`
		MediaType string            `json:"media_type"`
		CoverURL  string            `json:"cover_url"`
		Total     *int              `json:"total"`
		Have      int               `json:"have"`
		Unknown   bool              `json:"unknown"`
		Shelf     []float64         `json:"shelf"`
		Expected  *int              `json:"expected"`
		Finished  bool              `json:"finished"`
		Missing   []float64         `json:"missing"`
		Titles    map[string]string `json:"titles"`
		Requested []struct {
			Number float64 `json:"number"`
			Status string  `json:"status"`
			Mine   bool    `json:"mine"`
		} `json:"requested"`
		Next *struct {
			Number float64 `json:"number"`
			Date   string  `json:"date"`
			Title  string  `json:"title"`
		} `json:"next"`
	} `json:"items"`
	MissingTotal int `json:"missing_total"`
	Unknown      int `json:"unknown"`
}

func missing(t *testing.T, c *client, query string) missingList {
	t.Helper()
	return decodeJSON[missingList](t, c.mustDo("GET", "/api/v1/missing-volumes"+query, "", http.StatusOK))
}

func (l missingList) ids() string {
	out := []int64{}
	for _, i := range l.Items {
		out = append(out, i.SeriesID)
	}
	return fmt.Sprint(out)
}

func TestMissingVolumes(t *testing.T) {
	ts, admin, librarian, limited, reader := volumesFixture(t)
	exec := func(q string) {
		t.Helper()
		if _, err := ts.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// Series 3 (book library) has two gaps and sorts before Berserk by its sort title; series 4 is unknown.
	exec(`INSERT INTO authors (id, name) VALUES (50, 'Kentaro Miura')`)
	exec(`UPDATE series SET author_id = 50 WHERE id = 1`)
	exec(`INSERT INTO series (id, library_id, title, sort_title, total_volumes, age_rating) VALUES
		(3, 2, 'The Zeta', 'aaa', 2, '16'), (4, 1, 'Unknown', NULL, NULL, NULL)`)
	ts.client().mustDo("GET", "/api/v1/missing-volumes", "", http.StatusUnauthorized)
	reader.mustDo("GET", "/api/v1/missing-volumes", "", http.StatusForbidden)

	l := missing(t, librarian, "")
	// Unknown: Discworld and series 4.
	if l.ids() != "[3 1 2 4]" || l.MissingTotal != 5 || l.Unknown != 2 {
		t.Fatalf("librarian: %s %+v", l.ids(), l)
	}
	for _, u := range l.Items[2:] {
		if !u.Unknown || u.Total != nil || u.Expected != nil || u.Have != 0 || u.Shelf == nil || len(u.Shelf) != 0 ||
			u.Missing == nil || len(u.Missing) != 0 || u.Requested == nil || u.Titles == nil {
			t.Fatalf("unknown: %+v", u)
		}
	}
	b := l.Items[1]
	if b.Unknown || fmt.Sprint(b.Shelf) != "[1 2 4]" || b.Expected == nil || *b.Expected != 6 {
		t.Fatalf("berserk shelf: %+v", b)
	}
	if b.LibraryID != 1 || b.Title != "Berserk" || b.Author != "Kentaro Miura" || b.AuthorID == nil || *b.AuthorID != 50 || b.MediaType != "manga" ||
		b.CoverURL != "/api/v1/series/1/cover" || b.Total == nil || *b.Total != 6 || b.Have != 3 || b.Finished || fmt.Sprint(b.Missing) != "[3 5 6]" ||
		b.Requested == nil || len(b.Requested) != 0 || len(b.Titles) != 1 || b.Titles["3"] == "" ||
		b.Next == nil || b.Next.Number != 7 || b.Next.Date != "2999-01-06" || b.Next.Title != "Die Eklipse" {
		t.Fatalf("berserk: %+v", b)
	}
	if z := l.Items[0]; z.Author != "" || z.AuthorID != nil || z.Titles == nil || len(z.Titles) != 0 || z.Next != nil || z.Have != 0 {
		t.Fatalf("zeta: %+v", z)
	}
	if a := missing(t, admin, ""); a.ids() != "[3 1 2 4]" {
		t.Fatalf("admin: %+v", a)
	}

	// Libraries, kinds and bad values.
	if got := missing(t, limited, ""); got.ids() != "[1 4]" || got.Unknown != 1 || got.MissingTotal != 3 {
		t.Fatalf("limited: %+v", got)
	}
	if got := missing(t, limited, "?library=2"); got.ids() != "[]" || got.Items == nil || got.Unknown != 0 {
		t.Fatalf("foreign library: %+v", got)
	}
	for q, want := range map[string]string{"?library=1": "[1 4]", "?library=2": "[3 2]", "?kind=book": "[3 2]", "?kind=manga": "[1 4]", "?kind=comic": "[]", "?library=1&kind=book": "[]"} {
		if got := missing(t, librarian, q); got.ids() != want {
			t.Errorf("%s: %s, want %s", q, got.ids(), want)
		}
	}
	for _, q := range []string{"?library=0", "?library=-1", "?library=x", "?library=", "?kind=x", "?kind="} {
		librarian.mustDo("GET", "/api/v1/missing-volumes"+q, "", http.StatusBadRequest)
	}

	// A requested volume moves from missing to requested; a requested extra is not shown.
	librarian.mustDo("POST", "/api/v1/series/1/request-missing", `{"numbers":[3]}`, http.StatusCreated)
	admin.mustDo("POST", "/api/v1/series/1/request-missing", `{"numbers":[4.5,5]}`, http.StatusCreated)
	l = missing(t, librarian, "?library=1")
	if l.ids() != "[1 4]" {
		t.Fatalf("requested ids: %s", l.ids())
	}
	if b := l.Items[0]; fmt.Sprint(b.Missing) != "[6]" || len(b.Requested) != 2 || b.Requested[0].Number != 3 || !b.Requested[0].Mine ||
		b.Requested[0].Status != "approved" || b.Requested[1].Number != 5 || b.Requested[1].Mine || b.Titles["3"] == "" || l.MissingTotal != 1 {
		t.Fatalf("requested: %+v", b)
	}
	exec(`INSERT INTO requests (user_id, media_type, title, volume, series_id, status) VALUES (1, 'manga', 'Berserk', 0.5, 1, 'approved')`)
	librarian.mustDo("POST", "/api/v1/series/1/request-missing", "", http.StatusCreated)
	l = missing(t, librarian, "?library=1")
	if l.ids() != "[1 4]" || len(l.Items[0].Missing) != 0 || l.Items[0].Missing == nil || len(l.Items[0].Requested) != 3 || l.MissingTotal != 0 {
		t.Fatalf("all requested: %+v", l)
	}
	// An owned volume disappears, also while its request is still active.
	exec(`INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES (30, 1, 1, '/lib/manga/b3.cbz', 'cbz', 'v3', 3, 1)`)
	l = missing(t, librarian, "?library=1")
	if b := l.Items[0]; len(b.Requested) != 2 || b.Requested[0].Number != 5 || b.Have != 4 || len(b.Titles) != 0 {
		t.Fatalf("owned: %+v", b)
	}
	// Only a requested extra: the series does not appear.
	exec(`UPDATE requests SET status = 'cancelled' WHERE volume <> 0.5`)
	exec(`INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES
		(31, 1, 1, '/lib/manga/b5.cbz', 'cbz', 'v5', 5, 1), (32, 1, 1, '/lib/manga/b6.cbz', 'cbz', 'v6', 6, 1)`)
	if got := missing(t, librarian, "?library=1"); got.ids() != "[4]" {
		t.Fatalf("extra only: %+v", got)
	}
	// Marked complete disappears and is not counted as unknown.
	exec(`UPDATE series SET marked_complete = 1 WHERE id IN (3, 4)`)
	if got := missing(t, librarian, ""); got.ids() != "[2]" || got.Unknown != 1 {
		t.Fatalf("complete: %+v", got)
	}
	// Age limit: rated 16 and unrated series are hidden below it.
	exec(`UPDATE series SET marked_complete = 0`)
	exec(`UPDATE series SET age_rating = '6' WHERE id = 4`)
	exec(`UPDATE users SET max_age_rating = 12 WHERE username = 'librarian'`)
	if got := missing(t, librarian, ""); got.ids() != "[4]" || got.Unknown != 1 {
		t.Fatalf("age limit: %+v", got)
	}
	exec(`UPDATE users SET max_age_rating = 16 WHERE username = 'librarian'`)
	if got := missing(t, librarian, ""); got.ids() != "[3 4]" {
		t.Fatalf("age 16: %+v", got)
	}
}

func TestMissingVolumesUnknown(t *testing.T) {
	ts, _, librarian, _, _ := volumesFixture(t)
	exec := func(q string) {
		t.Helper()
		if _, err := ts.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO series (id, library_id, title, status, volumes_checked_at) VALUES
		(10, 1, 'A checked', NULL, datetime('now')), (11, 1, 'B listed', NULL, NULL), (12, 1, 'C hand', NULL, NULL),
		(13, 1, 'D single', NULL, NULL), (14, 1, 'E ended', 'ended', NULL), (15, 1, 'F ongoing', 'ongoing', NULL),
		(16, 1, 'G other name', NULL, NULL), (17, 1, 'H requested', NULL, NULL)`)
	exec(`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (11, 1, '', 'fake', '')`)
	exec(`INSERT INTO series_manual_volumes (series_id, number, title, author, release_date, hidden, added) VALUES (12, 1, '', '', '', 0, 1)`)
	exec(`INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES
		(40, 1, 13, '/lib/manga/D single.cbz', 'cbz', 'x', NULL, 1), (41, 1, 14, '/lib/manga/whatever.cbz', 'cbz', 'x', 1, 1),
		(42, 1, 15, '/lib/manga/F ongoing.cbz', 'cbz', 'x', 1, 1), (43, 1, 16, '/lib/manga/G v01.cbz', 'cbz', 'x', 1, 1),
		(44, 1, 17, '/lib/manga/H requested.cbz', 'cbz', 'x', NULL, 1)`)
	exec(`INSERT INTO requests (user_id, media_type, title, volume, series_id, status) VALUES (1, 'manga', 'H requested', 2, 17, 'approved')`)
	l := missing(t, librarian, "?library=1")
	// B and C have a known list (one missing volume each) and are not unknown; D and E are one-shots.
	if l.ids() != "[10 11 1 12 15 16 17]" || l.Unknown != 4 {
		t.Fatalf("%s unknown %d", l.ids(), l.Unknown)
	}
	for _, i := range l.Items {
		want := i.SeriesID == 10 || i.SeriesID == 15 || i.SeriesID == 16 || i.SeriesID == 17
		if i.Unknown != want {
			t.Errorf("series %d: unknown %v", i.SeriesID, i.Unknown)
		}
	}
	if f := l.Items[4]; f.Have != 1 || fmt.Sprint(f.Shelf) != "[1]" || f.Expected != nil {
		t.Errorf("ongoing: %+v", f)
	}
	// A known list whose volumes are all there is neither listed nor unknown.
	exec(`INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES
		(45, 1, 11, '/lib/manga/B1.cbz', 'cbz', 'x', 1, 1), (46, 1, 12, '/lib/manga/C1.cbz', 'cbz', 'x', 1, 1)`)
	if got := missing(t, librarian, "?library=1"); got.ids() != "[10 1 15 16 17]" || got.Unknown != 4 {
		t.Fatalf("%s unknown %d", got.ids(), got.Unknown)
	}
}

func TestMissingVolumesExpected(t *testing.T) {
	ts, _, librarian, _, _ := volumesFixture(t)
	exec := func(q string) {
		t.Helper()
		if _, err := ts.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// The total lags behind the list: 1 to 3 are owned, 4 is missing.
	exec(`INSERT INTO series (id, library_id, title, total_volumes) VALUES (20, 1, 'Lagging', 3)`)
	exec(`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (20, 4, '2001', 'fake', '')`)
	exec(`INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES
		(50, 1, 20, '/l/1', 'cbz', 'x', 1, 1), (51, 1, 20, '/l/2', 'cbz', 'x', 2, 1), (52, 1, 20, '/l/3', 'cbz', 'x', 3, 1)`)
	l := missing(t, librarian, "?library=1")
	if g := l.Items[1]; g.SeriesID != 20 || g.Have != 3 || *g.Total != 3 || g.Expected == nil || *g.Expected != 4 || fmt.Sprint(g.Missing) != "[4]" {
		t.Fatalf("lagging: %+v", g)
	}
	// Finished: a number beyond the total is an extra. Fractions, zero and hidden numbers are not on the shelf,
	// and an announced volume within the total is expected.
	exec(`UPDATE series SET status = 'ended', total_volumes = 5 WHERE id = 20`)
	exec(`DELETE FROM series_known_volumes WHERE series_id = 20`)
	exec(`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (20, 5, '2999-01-01', 'fake', '')`)
	exec(`INSERT INTO series_manual_volumes (series_id, number, title, author, release_date, hidden, added) VALUES (20, 2, '', '', '', 1, 0)`)
	exec(`INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES
		(53, 1, 20, '/l/0', 'cbz', 'x', 0, 1), (54, 1, 20, '/l/15', 'cbz', 'x', 1.5, 1), (55, 1, 20, '/l/9', 'cbz', 'x', 9, 1)`)
	l = missing(t, librarian, "?library=1")
	if g := l.Items[1]; g.SeriesID != 20 || fmt.Sprint(g.Shelf) != "[1 3]" || g.Have != 2 || fmt.Sprint(g.Missing) != "[4]" || *g.Expected != 4 {
		t.Fatalf("finished: %+v", g)
	}
}

func TestRefreshUnknownVolumes(t *testing.T) {
	ts, admin, librarian, limited, reader := volumesFixture(t)
	const path = "/api/v1/missing-volumes/refresh"
	queued := func(c *client, query string) int {
		t.Helper()
		return decodeJSON[struct {
			Queued int `json:"queued"`
		}](t, c.mustDo("POST", path+query, "", http.StatusAccepted)).Queued
	}
	jobs := func() (got string) {
		t.Helper()
		if err := ts.db.QueryRow(`SELECT COALESCE(group_concat(target_id), '') FROM
			(SELECT target_id FROM metadata_jobs WHERE target_type = 'series' ORDER BY target_id)`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	ts.client().mustDo("POST", path, "", http.StatusUnauthorized)
	reader.mustDo("POST", path, "", http.StatusForbidden)
	librarian.mustDo("POST", path+"?library=x", "", http.StatusBadRequest)
	librarian.mustDo("POST", path+"?kind=x", "", http.StatusBadRequest)
	// Discworld is unknown, but no provider is enabled.
	librarian.mustDo("POST", path, "", http.StatusConflict)
	// Nothing unknown: nothing to report.
	if n := queued(librarian, "?library=1"); n != 0 {
		t.Fatalf("none: %d", n)
	}
	enableFake(t, admin)
	if _, err := ts.db.Exec(`INSERT INTO series (id, library_id, title, age_rating) VALUES (30, 1, 'Kids', '6'), (31, 1, 'Teens', '16')`); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.db.Exec(`UPDATE users SET max_age_rating = 12 WHERE username = 'limited'`); err != nil {
		t.Fatal(err)
	}
	// Library access (not Discworld) and age limit (not Teens).
	if n := queued(limited, ""); n != 1 || jobs() != "30" {
		t.Fatalf("limited: %d %q", n, jobs())
	}
	if n := queued(librarian, "?kind=book"); n != 1 || jobs() != "2,30" {
		t.Fatalf("kind: %d %q", n, jobs())
	}
	if n := queued(librarian, ""); n != 3 || jobs() != "2,30,31" {
		t.Fatalf("all: %d %q", n, jobs())
	}
}
