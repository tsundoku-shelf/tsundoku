package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// TestHiddenItems calls the endpoints that check one library, series or book as users who may not see it:
// "limited" has no access to library 2, "aged" has an age limit that hides series 3 and book 3 of library 1.
// Every such item must be answered like one that does not exist. The admin gets another answer for the same
// request, so the item is there and only hidden.
func TestHiddenItems(t *testing.T) {
	ts, admin, _, limited, _ := metadataFixture(t)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"aged","password":"a long password for aged","role":"librarian","library_ids":[1,2],"max_age_rating":12,"allow_unrated":true}`, http.StatusCreated)
	aged := ts.login("aged", "a long password for aged")
	limited.password = "a long password for limited"

	exec(t, ts, `INSERT INTO series (id, library_id, title, age_rating) VALUES (3, 1, 'Adults only', '16+')`)
	exec(t, ts, `INSERT INTO books (id, library_id, series_id, path, format, title, size_bytes) VALUES (3, 1, 3, '/lib/manga/a1.cbz', 'cbz', 'Adults only v01', 1)`)
	exec(t, ts, `INSERT INTO series_watch (series_id) VALUES (1), (2), (3)`)
	for _, p := range []string{
		library.BookCoverPath(ts.data, 2), library.BookCoverPath(ts.data, 3),
		library.SeriesCoverPath(ts.data, 2), library.SeriesCoverPath(ts.data, 3),
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("jpeg"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	const (
		noLibrary     = `{"error":"library not found"}`
		noSeries      = `{"error":"series not found"}`
		noBook        = `{"error":"book not found"}`
		unknownSeries = `{"error":"unknown series","field":"series_id"}`
		unknownLib    = `{"error":"unknown library"}`
		plain         = `404 page not found`
	)
	type call struct {
		user         *client
		method, path string
		body         string
		status       int
		answer       string
		noControl    bool // the admin's request starts work, or would get the same answer for another reason
	}
	var calls []call
	// add lists a request for something in library 2 (as "limited") or above the age limit (as "aged").
	add := func(user *client, method, path, body string, status int, answer string) {
		calls = append(calls, call{user: user, method: method, path: path, body: body, status: status, answer: answer})
	}

	for _, path := range []string{"/scan", "/series", "/items", "/series-picker"} {
		add(limited, "GET", "/api/v1/libraries/2"+path, "", http.StatusNotFound, noLibrary)
	}
	add(limited, "POST", "/api/v1/auth/app-passwords", withPassword(`{"kind":"kobo","name":"x","libraries":[1,2]}`, limited.password), http.StatusBadRequest, unknownLib)

	for _, h := range []struct {
		user         *client
		series, book int
	}{{limited, 2, 2}, {aged, 3, 3}} {
		s, b := fmt.Sprintf("/api/v1/series/%d", h.series), fmt.Sprintf("/api/v1/books/%d", h.book)

		add(h.user, "GET", s+"/scan", "", http.StatusNotFound, noSeries)
		calls = append(calls, call{user: h.user, method: "POST", path: s + "/scan", status: http.StatusNotFound, answer: noSeries, noControl: true})
		add(h.user, "PUT", s+"/read", `{"read":true}`, http.StatusNotFound, noSeries)
		add(h.user, "GET", s+"/cover", "", http.StatusNotFound, plain)
		add(h.user, "GET", s+"/volumes-status", "", http.StatusNotFound, noSeries)
		add(h.user, "GET", s+"/metadata/matches", "", http.StatusNotFound, noSeries)
		add(h.user, "POST", "/api/v1/requests", fmt.Sprintf(`{"media_type":"manga","title":"Wish %d","series_id":%d}`, h.series, h.series), http.StatusBadRequest, unknownSeries)
		add(h.user, "PUT", fmt.Sprintf("/api/v1/reader/settings/series:%d", h.series), `{}`, http.StatusNotFound, noSeries)
		add(h.user, "DELETE", fmt.Sprintf("/api/v1/reader/settings/series:%d", h.series), "", http.StatusNotFound, noSeries)

		add(h.user, "GET", b+"/cover", "", http.StatusNotFound, plain)
		add(h.user, "GET", b+"/conversion", "", http.StatusNotFound, noBook)
		add(h.user, "POST", b+"/convert", "", http.StatusNotFound, noBook)
		add(h.user, "GET", b+"/metadata/matches", "", http.StatusNotFound, noBook)
		add(h.user, "PUT", b+"/series", `{"new_title":"X"}`, http.StatusNotFound, noBook)
		add(h.user, "PUT", fmt.Sprintf("/api/v1/reader/settings/book:%d", h.book), `{}`, http.StatusNotFound, noBook)
		add(h.user, "DELETE", fmt.Sprintf("/api/v1/reader/settings/book:%d", h.book), "", http.StatusNotFound, noBook)
	}
	// A visible book cannot join a hidden series. A series of another library is refused to everyone.
	calls = append(calls, call{user: limited, method: "PUT", path: "/api/v1/books/1/series", body: `{"series_id":2}`, status: http.StatusNotFound, answer: noSeries, noControl: true})
	add(aged, "PUT", "/api/v1/books/1/series", `{"series_id":3}`, http.StatusNotFound, noSeries)
	// Deleting comes last: the admin's request really deletes the book.
	add(limited, "DELETE", "/api/v1/books/2", "", http.StatusNotFound, noBook)
	add(aged, "DELETE", "/api/v1/books/3", "", http.StatusNotFound, noBook)

	for _, c := range calls {
		rec := c.user.do(c.method, c.path, c.body)
		if got := strings.TrimSpace(rec.Body.String()); rec.Code != c.status || got != c.answer {
			t.Errorf("hidden: %s %s %s: got %d %s, want %d %s", c.method, c.path, c.body, rec.Code, got, c.status, c.answer)
		}
	}

	// The list of watched series leaves hidden ones out instead of failing.
	for name, w := range map[string]struct {
		user *client
		want string
	}{"limited": {limited, "[1 3]"}, "aged": {aged, "[1 2]"}, "admin": {admin, "[1 2 3]"}} {
		list := decodeJSON[struct {
			Items []struct {
				SeriesID int `json:"series_id"`
			} `json:"items"`
		}](t, w.user.mustDo("GET", "/api/v1/requests/watched", "", http.StatusOK))
		var ids []int
		for _, it := range list.Items {
			ids = append(ids, it.SeriesID)
		}
		slices.Sort(ids)
		if got := fmt.Sprint(ids); got != w.want {
			t.Errorf("watched by %s: got %s, want %s", name, got, w.want)
		}
	}

	admin.password = adminPassword
	for _, c := range calls {
		if c.noControl {
			continue
		}
		body := c.body
		if strings.HasSuffix(c.path, "/app-passwords") {
			body = withPassword(`{"kind":"kobo","name":"x","libraries":[1,2]}`, admin.password)
		}
		rec := admin.do(c.method, c.path, body)
		if got := strings.TrimSpace(rec.Body.String()); got == c.answer {
			t.Errorf("admin: %s %s %s: got the answer for a hidden item: %d %s", c.method, c.path, body, rec.Code, got)
		}
	}
}
