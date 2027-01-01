package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type homeBooks []struct {
	ID int64 `json:"id"`
}

func (h homeBooks) ids() string {
	out := []int64{}
	for _, b := range h {
		out = append(out, b.ID)
	}
	return fmt.Sprint(out)
}

// homeFixture: library 1 (which the reader may see) and library 2 (which they may not).
func homeFixture(t *testing.T) (ts *testServer, admin, reader *client, readerID int64) {
	t.Helper()
	ts = newTestServer(t)
	admin = ts.admin()
	exec(t, ts, `INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'a', '/a', 'manga'), (2, 'b', '/b', 'book')`)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password","role":"reader","library_ids":[1],"max_age_rating":12,"allow_unrated":true}`, http.StatusCreated)
	reader = ts.login("reader", "reader password")
	if err := ts.db.QueryRow(`SELECT id FROM users WHERE username = 'reader'`).Scan(&readerID); err != nil {
		t.Fatal(err)
	}
	return
}

func homeBook(t *testing.T, ts *testServer, id, lib int, series any, number any, age any) {
	t.Helper()
	exec(t, ts, `INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes, age_rating)
		VALUES (?, ?, ?, ?, 'cbz', ?, ?, 1, ?)`, id, lib, series, fmt.Sprint("/p/", id), fmt.Sprintf("t%03d", id), number, age)
}

func progress(t *testing.T, ts *testServer, user, book int64, percent float64, at string) {
	t.Helper()
	exec(t, ts, `INSERT OR REPLACE INTO read_progress (user_id, book_id, locator, percent, completed, updated_at)
		VALUES (?, ?, 'x', ?, ?, ?)`, user, book, percent, percent == 1, at)
}

func TestNextBooks(t *testing.T) {
	ts, admin, reader, uid := homeFixture(t)
	exec(t, ts, `INSERT INTO series (id, library_id, title) VALUES (1, 1, 'A'), (2, 1, 'B'), (3, 1, 'C'), (4, 2, 'D'), (5, 1, 'E')`)
	for i := range 5 {
		homeBook(t, ts, 10+i, 1, 1, i+1, nil) // A: 1..5
		homeBook(t, ts, 20+i, 1, 2, i+1, nil) // B
	}
	homeBook(t, ts, 19, 1, 1, nil, nil) // no number
	homeBook(t, ts, 30, 1, 3, 1, nil)
	homeBook(t, ts, 31, 1, 3, 2, 18) // above the reader's age limit
	homeBook(t, ts, 32, 1, 3, 3, nil)
	homeBook(t, ts, 40, 2, 4, 1, nil)
	homeBook(t, ts, 41, 2, 4, 2, nil)
	homeBook(t, ts, 50, 1, 5, 1, nil) // completed, nothing after it
	get := func(c *client, q string) string {
		return decodeJSON[homeBooks](t, c.mustDo("GET", "/api/v1/books/next"+q, "", 200)).ids()
	}
	if got := reader.mustDo("GET", "/api/v1/books/next", "", 200).Body.String(); strings.TrimSpace(got) != "[]" {
		t.Fatalf("empty: %s", got)
	}
	// A: 4 read long ago, 2 read last: next is 3.
	progress(t, ts, uid, 13, 1, "2025-01-01 10:00:00")
	progress(t, ts, uid, 11, 1, "2025-02-01 10:00:00")
	// B: 1 and 2 marked at once: next is 3.
	progress(t, ts, uid, 20, 1, "2025-03-01 10:00:00")
	progress(t, ts, uid, 21, 1, "2025-03-01 10:00:00")
	progress(t, ts, uid, 30, 1, "2025-01-15 10:00:00")
	progress(t, ts, uid, 40, 1, "2025-04-01 10:00:00")
	progress(t, ts, uid, 50, 1, "2025-05-01 10:00:00")
	if got := get(reader, ""); got != "[22 12 32]" {
		t.Errorf("next: %s", got)
	}
	if got := get(reader, "?limit=1"); got != "[22]" {
		t.Errorf("limit: %s", got)
	}
	if got := get(admin, ""); got != "[]" { // progress is per user
		t.Errorf("admin: %s", got)
	}
	// A zeroed row is unread; a volume in progress takes the series out.
	progress(t, ts, uid, 22, 0, "2025-05-01 10:00:00")
	progress(t, ts, uid, 14, 0.3, "2025-05-01 10:00:00")
	if got := get(reader, ""); got != "[22 32]" {
		t.Errorf("in progress: %s", got)
	}
}

func TestBooksByAuthor(t *testing.T) {
	ts, _, reader, uid := homeFixture(t)
	exec(t, ts, `INSERT INTO authors (id, name) VALUES (1, 'Ann Old'), (2, 'Bea New'), (3, 'Tom Translator')`)
	exec(t, ts, `INSERT INTO series (id, library_id, title, author_id) VALUES (1, 1, 'Zed', 1), (2, 1, 'The Apple', NULL), (3, 1, 'Started', 1), (4, 2, 'Hidden', 1)`)
	homeBook(t, ts, 1, 1, nil, nil, nil) // read, by Ann
	homeBook(t, ts, 2, 1, nil, nil, nil) // read, by Bea, translated by Tom
	homeBook(t, ts, 3, 1, nil, nil, nil) // unread, by Ann
	homeBook(t, ts, 4, 1, nil, nil, 18)  // by Ann, too old for the reader
	homeBook(t, ts, 5, 2, nil, nil, nil) // by Bea, in the hidden library
	homeBook(t, ts, 6, 1, nil, nil, nil) // by Tom
	homeBook(t, ts, 10, 1, 1, 2, nil)
	homeBook(t, ts, 11, 1, 1, 1, nil)
	homeBook(t, ts, 20, 1, 2, 1, nil)
	homeBook(t, ts, 30, 1, 3, 1, nil)
	homeBook(t, ts, 31, 1, 3, 2, nil)
	homeBook(t, ts, 40, 2, 4, 1, nil)
	for book, author := range map[int]int{1: 1, 2: 2, 3: 1, 4: 1, 5: 2} {
		exec(t, ts, `INSERT INTO book_authors (book_id, author_id) VALUES (?, ?)`, book, author)
	}
	exec(t, ts, `INSERT INTO book_authors (book_id, author_id, role) VALUES (2, 3, 'translator'), (6, 3, 'author')`)
	exec(t, ts, `INSERT INTO series_authors (series_id, author_id, role) VALUES (2, 1, 'writer')`)

	reader.mustDo("GET", "/api/v1/books/by-author", "", http.StatusNoContent)
	progress(t, ts, uid, 1, 1, "2025-01-01 10:00:00")
	progress(t, ts, uid, 2, 0.5, "2025-02-01 10:00:00") // Bea has nothing the reader may see
	progress(t, ts, uid, 30, 1, "2024-01-01 10:00:00")
	type byAuthor struct {
		Author struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"author"`
		Items homeBooks `json:"items"`
	}
	out := decodeJSON[byAuthor](t, reader.mustDo("GET", "/api/v1/books/by-author", "", 200))
	// Apple (without its article), t003, Zed.
	if out.Author.ID != 1 || out.Author.Name != "Ann Old" || out.Items.ids() != "[20 3 11]" {
		t.Errorf("by author: %+v", out)
	}
	out = decodeJSON[byAuthor](t, reader.mustDo("GET", "/api/v1/books/by-author?limit=1", "", 200))
	if out.Items.ids() != "[20]" {
		t.Errorf("limit: %+v", out)
	}
}

func TestHomeVolumes(t *testing.T) {
	ts, admin, reader, _ := homeFixture(t)
	get := func(c *client) (upcoming, almost string) {
		type homeVolumes struct {
			Upcoming []upcomingVolumeJSON `json:"upcoming"`
			Almost   []almostSeriesJSON   `json:"almost"`
		}
		rec := c.mustDo("GET", "/api/v1/home/volumes", "", 200)
		if strings.Contains(rec.Body.String(), "null") {
			t.Errorf("null in %s", rec.Body)
		}
		out := decodeJSON[homeVolumes](t, rec)
		for _, u := range out.Upcoming {
			upcoming += fmt.Sprintf("%d:%v:%s:%s;", u.SeriesID, u.Number, u.Date, u.VolumeTitle)
		}
		for _, a := range out.Almost {
			almost += fmt.Sprintf("%d:%d/%d:%v;", a.SeriesID, a.Have, a.Total, a.Missing)
		}
		return
	}
	ts.client().mustDo("GET", "/api/v1/home/volumes", "", http.StatusUnauthorized)
	if u, a := get(reader); u != "" || a != "" {
		t.Fatalf("empty: %q %q", u, a)
	}
	book := 100
	series := func(id, lib int, total any, owned int, age any) {
		exec(t, ts, `INSERT INTO series (id, library_id, title, total_volumes, age_rating) VALUES (?, ?, ?, ?, ?)`,
			id, lib, fmt.Sprint("s", id), total, age)
		for n := 1; n <= owned; n++ {
			book++
			homeBook(t, ts, book, lib, id, n, nil)
		}
	}
	series(1, 1, 10, 9, nil)  // one short, 90 %
	series(2, 1, 5, 4, nil)   // one short, 80 %
	series(3, 1, 5, 3, nil)   // two short, 60 %
	series(4, 1, 8, 4, nil)   // four short
	series(5, 1, 4, 2, nil)   // only half
	series(6, 1, 5, 4, nil)   // marked complete
	series(7, 2, 5, 4, nil)   // hidden library
	series(8, 1, 5, 4, 18)    // age limit
	series(9, 1, nil, 1, nil) // announced only
	exec(t, ts, `UPDATE series SET marked_complete = 1 WHERE id = 6`)
	exec(t, ts, `INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES
		(9, 2, '2998', 'fake', 'Year'), (9, 3, '2998-01-01', 'fake', ''), (1, 11, '2998-12-05', 'fake', 'Day'),
		(2, 6, '2998-03', 'fake', ''), (7, 6, '2997-01-01', 'fake', ''), (8, 6, '2997-01-01', 'fake', ''), (6, 6, '2997-01-01', 'fake', '')`)
	u, a := get(reader)
	if u != "2:6:2998-03:;1:11:2998-12-05:Day;9:2:2998:Year;" {
		t.Errorf("upcoming: %s", u)
	}
	if a != "" { // readers are not told about gaps
		t.Errorf("reader almost: %s", a)
	}
	// A librarian with the same restrictions gets them, within what they may see.
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"librarian","password":"librarian password","role":"librarian","library_ids":[1],"max_age_rating":12,"allow_unrated":true}`, http.StatusCreated)
	lu, a := get(ts.login("librarian", "librarian password"))
	if lu != u || a != "1:9/10:[10];2:4/5:[5];3:3/5:[4 5];" {
		t.Errorf("librarian: %s %s", lu, a)
	}
	if _, a := get(admin); a != "1:9/10:[10];2:4/5:[5];7:4/5:[5];8:4/5:[5];3:3/5:[4 5];" {
		t.Errorf("admin: %s", a)
	}
}

// The home page's ring needs the user's own progress in the lists that may hold started and read books.
func TestHomeListsProgress(t *testing.T) {
	ts, admin, reader, uid := homeFixture(t)
	exec(t, ts, `INSERT INTO series (id, library_id, title) VALUES (1, 1, 'A')`)
	homeBook(t, ts, 1, 1, 1, 1, nil)
	homeBook(t, ts, 2, 1, 1, 2, nil)
	// A later arrival, so it counts as a new volume.
	exec(t, ts, `UPDATE books SET created_at = '2024-01-01 10:00:00' WHERE id = 1`)
	exec(t, ts, `UPDATE books SET created_at = '2024-02-01 10:00:00' WHERE id = 2`)
	progress(t, ts, uid, 2, 0.4, "2025-01-01 10:00:00")
	progress(t, ts, 1, 1, 1, "2025-01-01 10:00:00") // the admin's
	if uid == 1 {
		t.Fatal("the reader must not be user 1")
	}
	type books []struct {
		ID       int64 `json:"id"`
		Progress *struct {
			Percent float64 `json:"percent"`
		} `json:"progress"`
	}
	get := func(c *client, path string) string {
		out := []string{}
		for _, b := range decodeJSON[books](t, c.mustDo("GET", path, "", 200)) {
			p := "-"
			if b.Progress != nil {
				p = fmt.Sprint(b.Progress.Percent)
			}
			out = append(out, fmt.Sprint(b.ID, ":", p))
		}
		return strings.Join(out, " ")
	}
	for _, tc := range []struct{ path, reader, admin string }{
		{"/api/v1/books/recent", "2:0.4 1:-", "2:- 1:1"},
		{"/api/v1/books/new-volumes", "2:0.4", "2:-"},
	} {
		if got := get(reader, tc.path); got != tc.reader {
			t.Errorf("%s, reader: %s", tc.path, got)
		}
		if got := get(admin, tc.path); got != tc.admin {
			t.Errorf("%s, admin: %s", tc.path, got)
		}
	}
}
