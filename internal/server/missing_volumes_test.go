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
	if l.ids() != "[3 1]" || l.MissingTotal != 5 || l.Unknown != 2 {
		t.Fatalf("librarian: %s %+v", l.ids(), l)
	}
	b := l.Items[1]
	if b.LibraryID != 1 || b.Title != "Berserk" || b.Author != "Kentaro Miura" || b.AuthorID == nil || *b.AuthorID != 50 || b.MediaType != "manga" ||
		b.CoverURL != "/api/v1/series/1/cover" || b.Total == nil || *b.Total != 6 || b.Have != 3 || b.Finished || fmt.Sprint(b.Missing) != "[3 5 6]" ||
		b.Requested == nil || len(b.Requested) != 0 || len(b.Titles) != 1 || b.Titles["3"] == "" ||
		b.Next == nil || b.Next.Number != 7 || b.Next.Date != "2999-01-06" || b.Next.Title != "Die Eklipse" {
		t.Fatalf("berserk: %+v", b)
	}
	if z := l.Items[0]; z.Author != "" || z.AuthorID != nil || z.Titles == nil || len(z.Titles) != 0 || z.Next != nil || z.Have != 0 {
		t.Fatalf("zeta: %+v", z)
	}
	if a := missing(t, admin, ""); a.ids() != "[3 1]" {
		t.Fatalf("admin: %+v", a)
	}

	// Libraries, kinds and bad values.
	if got := missing(t, limited, ""); got.ids() != "[1]" || got.Unknown != 1 || got.MissingTotal != 3 {
		t.Fatalf("limited: %+v", got)
	}
	if got := missing(t, limited, "?library=2"); got.ids() != "[]" || got.Items == nil || got.Unknown != 0 {
		t.Fatalf("foreign library: %+v", got)
	}
	for q, want := range map[string]string{"?library=1": "[1]", "?library=2": "[3]", "?kind=book": "[3]", "?kind=manga": "[1]", "?kind=comic": "[]", "?library=1&kind=book": "[]"} {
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
	if b := l.Items[0]; fmt.Sprint(b.Missing) != "[6]" || len(b.Requested) != 2 || b.Requested[0].Number != 3 || !b.Requested[0].Mine ||
		b.Requested[0].Status != "approved" || b.Requested[1].Number != 5 || b.Requested[1].Mine || b.Titles["3"] == "" || l.MissingTotal != 1 {
		t.Fatalf("requested: %+v", b)
	}
	exec(`INSERT INTO requests (user_id, media_type, title, volume, series_id, status) VALUES (1, 'manga', 'Berserk', 0.5, 1, 'approved')`)
	librarian.mustDo("POST", "/api/v1/series/1/request-missing", "", http.StatusCreated)
	l = missing(t, librarian, "?library=1")
	if l.ids() != "[1]" || len(l.Items[0].Missing) != 0 || l.Items[0].Missing == nil || len(l.Items[0].Requested) != 3 || l.MissingTotal != 0 {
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
	if got := missing(t, librarian, "?library=1"); got.ids() != "[]" {
		t.Fatalf("extra only: %+v", got)
	}
	// Marked complete disappears and is not counted as unknown.
	exec(`UPDATE series SET marked_complete = 1 WHERE id IN (3, 4)`)
	if got := missing(t, librarian, ""); got.ids() != "[]" || got.Unknown != 1 {
		t.Fatalf("complete: %+v", got)
	}
	// Age limit: rated 16 and unrated series are hidden below it.
	exec(`UPDATE series SET marked_complete = 0`)
	exec(`UPDATE series SET age_rating = '6' WHERE id = 4`)
	exec(`UPDATE users SET max_age_rating = 12 WHERE username = 'librarian'`)
	if got := missing(t, librarian, ""); got.ids() != "[]" || got.Unknown != 1 {
		t.Fatalf("age limit: %+v", got)
	}
	exec(`UPDATE users SET max_age_rating = 16 WHERE username = 'librarian'`)
	if got := missing(t, librarian, ""); got.ids() != "[3]" {
		t.Fatalf("age 16: %+v", got)
	}
}
