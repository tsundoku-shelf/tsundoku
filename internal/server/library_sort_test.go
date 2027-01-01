package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func sortedNames(t *testing.T, e *searchEnv, user, query string) []string {
	t.Helper()
	code, out := e.items(user, "/libraries/1/items"+query)
	if code != 200 {
		t.Fatalf("%s: status %d", query, code)
	}
	return out.names(out)
}

func wantOrder(t *testing.T, e *searchEnv, user, query string, want ...string) {
	t.Helper()
	if got := sortedNames(t, e, user, query); !slices.Equal(got, want) {
		t.Errorf("%s: got %v, want %v", query, got, want)
	}
}

// Library 1 of the fixture holds the series Drachenreiter (1), Tränen der Nacht (2, adult) and the volume Tränenmeer (3).
// Alpha, Beta and Gamma are added here: a series by an author, a series without author or dates, and a volume.
func sortFixture(t *testing.T) *searchEnv {
	e := newSearchEnv(t)
	e.exec(`UPDATE authors SET sort_name = 'Funke, Cornelia' WHERE id = 1`)
	e.exec(`INSERT INTO authors (id, name) VALUES (3, 'Anna Abel'), (4, 'zed Zorn')`)
	e.exec(`INSERT INTO series (id, library_id, title, author_id, year) VALUES (10, 1, 'Alpha', 4, 2001), (11, 1, 'Beta', NULL, NULL)`)
	e.exec(`INSERT INTO books (id, library_id, path, format, title, size_bytes, year, release_date, created_at) VALUES
		(20, 1, '/lib/m/gamma', 'epub', 'Gamma', 1, NULL, '1995-06-01', '2024-03-01 10:00:00')`)
	e.exec(`INSERT INTO book_authors (book_id, author_id, role) VALUES (20, 4, 'illustrator'), (20, 3, 'author'), (20, 1, 'author')`)
	// Volumes of the series: Drachenreiter 1 (id 1, 2), Alpha 10 (ids 30, 31), Tränen der Nacht (none).
	e.exec(`UPDATE books SET created_at = '2024-01-01 00:00:00', year = 1990 WHERE id = 1`)
	e.exec(`UPDATE books SET created_at = '2024-05-01 00:00:00', year = 2010 WHERE id = 2`)
	e.exec(`INSERT INTO books (id, series_id, library_id, path, format, title, number, size_bytes, year, created_at) VALUES
		(30, 10, 1, '/lib/m/a1', 'cbz', 'A1', 1, 1, 2003, '2024-02-01 00:00:00'),
		(31, 10, 1, '/lib/m/a2', 'cbz', 'A2', 2, 1, 2002, '2024-02-02 00:00:00')`)
	e.exec(`UPDATE books SET created_at = '2024-03-05 00:00:00' WHERE id = 3`)
	return e
}

func TestLibraryItemsSortFields(t *testing.T) {
	e := sortFixture(t)
	// Default and invalid values keep the alphabetical order.
	title := []string{"s:Alpha", "s:Beta", "s:Drachenreiter", "b:Gamma", "s:Tränen der Nacht", "b:Tränenmeer"}
	wantOrder(t, e, "admin", "", title...)
	wantOrder(t, e, "admin", "?sort=nonsense&order=sideways", title...)
	wantOrder(t, e, "admin", "?sort=title&order=desc", "b:Tränenmeer", "s:Tränen der Nacht", "b:Gamma", "s:Drachenreiter", "s:Beta", "s:Alpha")

	// Author: sort name (Funke) vs name (Abel, zed Zorn) case-insensitively; Gamma's first author is Abel (lowest
	// id among "author" roles is 1, Funke). Tränen and Tränenmeer have none: last, by title, in both directions.
	// Drachenreiter -> "funke, cornelia", Gamma -> author id 1 -> "funke, cornelia"; ties by title.
	wantOrder(t, e, "admin", "?sort=author", "s:Drachenreiter", "b:Gamma", "s:Alpha", "s:Beta", "s:Tränen der Nacht", "b:Tränenmeer")
	wantOrder(t, e, "admin", "?sort=author&order=desc", "s:Alpha", "s:Drachenreiter", "b:Gamma", "s:Beta", "s:Tränen der Nacht", "b:Tränenmeer")

	// Added: newest volume of a series, or the volume itself. Drachenreiter 05-01, Gamma 03-01 (2024), Tränenmeer 03-05,
	// Alpha 02-02; Beta and Tränen der Nacht have no volumes and come last.
	wantOrder(t, e, "admin", "?sort=added", "s:Drachenreiter", "b:Tränenmeer", "b:Gamma", "s:Alpha", "s:Beta", "s:Tränen der Nacht")
	wantOrder(t, e, "admin", "?sort=added&order=asc", "s:Alpha", "b:Gamma", "b:Tränenmeer", "s:Drachenreiter", "s:Beta", "s:Tränen der Nacht")

	// Year: Alpha 2001 (own), Drachenreiter min volume 1990, Gamma from the release date 1995; the rest has none.
	wantOrder(t, e, "admin", "?sort=year", "s:Alpha", "b:Gamma", "s:Drachenreiter", "s:Beta", "s:Tränen der Nacht", "b:Tränenmeer")
	wantOrder(t, e, "admin", "?sort=year&order=asc", "s:Drachenreiter", "b:Gamma", "s:Alpha", "s:Beta", "s:Tränen der Nacht", "b:Tränenmeer")

	// The response reports the effective sort and order.
	rec := httptestGet(e, "admin", "/libraries/1/items?sort=bogus&order=asc")
	var meta struct {
		Sort, Order string
		Total       int
	}
	if err := json.Unmarshal(rec, &meta); err != nil || meta.Sort != "title" || meta.Order != "asc" || meta.Total != 6 {
		t.Errorf("meta: %+v %v", meta, err)
	}
	rec = httptestGet(e, "admin", "/libraries/1/items?sort=read")
	if err := json.Unmarshal(rec, &meta); err != nil || meta.Sort != "read" || meta.Order != "desc" {
		t.Errorf("meta: %+v %v", meta, err)
	}
}

func httptestGet(e *searchEnv, user, path string) []byte {
	e.t.Helper()
	req, _ := http.NewRequest("GET", path, nil)
	req.Header.Set("X-Test-User", user)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec.Body.Bytes()
}

// "Read" is per user, a series counts its most recently read volume, and never-read items stay last in both directions.
func TestLibraryItemsSortRead(t *testing.T) {
	e := sortFixture(t)
	e.exec(`INSERT INTO read_progress (user_id, book_id, locator, percent, updated_at) VALUES
		(1, 1, 'x', 0.5, '2024-06-01 00:00:00'), (1, 2, 'x', 0.5, '2024-06-03 00:00:00'),
		(1, 20, 'x', 0.1, '2024-06-02 00:00:00'), (1, 31, 'x', 0.1, '2024-05-01 00:00:00'),
		(2, 3, 'x', 0.1, '2024-07-01 00:00:00')`)
	wantOrder(t, e, "admin", "?sort=read", "s:Drachenreiter", "b:Gamma", "s:Alpha", "s:Beta", "s:Tränen der Nacht", "b:Tränenmeer")
	wantOrder(t, e, "admin", "?sort=read&order=asc", "s:Alpha", "b:Gamma", "s:Drachenreiter", "s:Beta", "s:Tränen der Nacht", "b:Tränenmeer")
	// Another user's progress does not count: the reader only read Tränenmeer.
	wantOrder(t, e, "reader", "?sort=read", "b:Tränenmeer", "s:Alpha", "s:Beta", "s:Drachenreiter", "b:Gamma", "s:Tränen der Nacht")
}

// Volumes a user may not see do not count towards a series' dates.
func TestLibraryItemsSortVisibility(t *testing.T) {
	e := sortFixture(t)
	// An adult volume added last to Alpha; the kid (age limit) must not see Alpha move up.
	e.exec(`UPDATE series SET age_rating = 'Everyone' WHERE id = 10`)
	e.exec(`UPDATE books SET age_rating = 'Adult', created_at = '2025-01-01 00:00:00' WHERE id = 31`)
	wantOrder(t, e, "admin", "?sort=added", "s:Alpha", "s:Drachenreiter", "b:Tränenmeer", "b:Gamma", "s:Beta", "s:Tränen der Nacht")
	wantOrder(t, e, "kid", "?sort=added", "s:Drachenreiter", "b:Tränenmeer", "b:Gamma", "s:Alpha", "s:Beta")
}

func TestLibrarySortPreference(t *testing.T) {
	_, admin, reader, _ := readerFixture(t)
	get := func(c *client) map[string]map[string]any {
		var m map[string]map[string]any
		if err := json.Unmarshal(c.mustDo("GET", "/api/v1/library-sort", "", 200).Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	if m := get(reader); len(m) != 0 {
		t.Fatalf("fresh: %v", m)
	}
	reader.mustDo("PUT", "/api/v1/library-sort/1", `{"sort":"author","order":"desc"}`, http.StatusNoContent)
	reader.mustDo("PUT", "/api/v1/library-sort/all", `{"sort":"read"}`, http.StatusNoContent) // order defaults
	reader.mustDo("PUT", "/api/v1/library-sort/1", `{"sort":"year","order":"asc"}`, http.StatusNoContent)
	m := get(reader)
	if len(m) != 2 || m["1"]["sort"] != "year" || m["1"]["order"] != "asc" || m["all"]["sort"] != "read" || m["all"]["order"] != "desc" {
		t.Errorf("reader: %v", m)
	}
	if m := get(admin); len(m) != 0 { // isolated between users
		t.Errorf("admin sees %v", m)
	}
	admin.mustDo("PUT", "/api/v1/library-sort/2", `{"sort":"added","order":"asc"}`, http.StatusNoContent)
	if m := get(reader); len(m) != 2 {
		t.Errorf("reader after admin: %v", m)
	}

	// Validation.
	reader.mustDo("PUT", "/api/v1/library-sort/1", `{"sort":"size","order":"asc"}`, http.StatusBadRequest)
	reader.mustDo("PUT", "/api/v1/library-sort/1", `{"sort":"title","order":"up"}`, http.StatusBadRequest)
	reader.mustDo("PUT", "/api/v1/library-sort/1", `nope`, http.StatusBadRequest)
	reader.mustDo("PUT", "/api/v1/library-sort/abc", `{"sort":"title"}`, http.StatusBadRequest)
	reader.mustDo("PUT", "/api/v1/library-sort/01", `{"sort":"title"}`, http.StatusBadRequest)
	reader.mustDo("PUT", "/api/v1/library-sort/2", `{"sort":"title"}`, http.StatusNotFound) // not the reader's library
	reader.mustDo("PUT", "/api/v1/library-sort/99", `{"sort":"title"}`, http.StatusNotFound)
	if m := get(reader); m["1"]["sort"] != "year" {
		t.Errorf("invalid input changed the preference: %v", m)
	}

	// Reset.
	reader.mustDo("DELETE", "/api/v1/library-sort/1", "", http.StatusNoContent)
	if m := get(reader); len(m) != 1 || m["all"]["sort"] != "read" {
		t.Errorf("after delete: %v", m)
	}
	reader.mustDo("DELETE", "/api/v1/library-sort/1", "", http.StatusNoContent) // idempotent

	// A library's saved choices go with the library.
	admin.mustDo("DELETE", "/api/v1/libraries/2", "", http.StatusNoContent)
	if m := get(admin); len(m) != 0 {
		t.Errorf("after library delete: %v", m)
	}
	// No session.
	ts := newTestServer(t)
	ts.client().mustDo("GET", "/api/v1/library-sort", "", http.StatusUnauthorized)
}

func TestLibrarySortHideRead(t *testing.T) {
	_, admin, reader, _ := readerFixture(t)
	check := func(c *client, scope, sort string, hide bool) {
		t.Helper()
		var m map[string]sortPref
		if err := json.Unmarshal(c.mustDo("GET", "/api/v1/library-sort", "", 200).Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if m[scope].Sort != sort || m[scope].HideRead != hide {
			t.Errorf("scope %s: %+v, want sort %s, hide_read %v", scope, m[scope], sort, hide)
		}
	}
	// A new row without hide_read starts with the filter off.
	reader.mustDo("PUT", "/api/v1/library-sort/1", `{"sort":"title"}`, http.StatusNoContent)
	check(reader, "1", "title", false)
	reader.mustDo("PUT", "/api/v1/library-sort/1", `{"sort":"title","hide_read":true}`, http.StatusNoContent)
	reader.mustDo("PUT", "/api/v1/library-sort/all", `{"sort":"read","hide_read":true}`, http.StatusNoContent) // new row
	check(reader, "1", "title", true)
	check(reader, "all", "read", true)
	// Left out: kept.
	reader.mustDo("PUT", "/api/v1/library-sort/1", `{"sort":"year","order":"asc"}`, http.StatusNoContent)
	check(reader, "1", "year", true)
	// Per user.
	admin.mustDo("PUT", "/api/v1/library-sort/1", `{"sort":"added"}`, http.StatusNoContent)
	check(admin, "1", "added", false)
	check(reader, "1", "year", true)
	// Off again.
	reader.mustDo("PUT", "/api/v1/library-sort/1", `{"sort":"year","hide_read":false}`, http.StatusNoContent)
	check(reader, "1", "year", false)
	check(reader, "all", "read", true)
	reader.mustDo("PUT", "/api/v1/library-sort/1", `{"sort":"year","hide_read":"yes"}`, http.StatusBadRequest)
}

// A series without author_id falls back to its first series_authors entry: "author" role first, then the lowest id.
func TestLibraryItemsSortAuthorFallback(t *testing.T) {
	e := sortFixture(t)
	// Beta gets only series_authors: an illustrator (Abel, id 3) and an author (zed Zorn, id 4); the author wins.
	e.exec(`INSERT INTO series_authors (series_id, author_id, role) VALUES (11, 3, 'illustrator'), (11, 4, 'author')`)
	// Beta sorts as "zed zorn", like Alpha (author_id 4): ties by title. Without the fallback Beta would come last.
	wantOrder(t, e, "admin", "?sort=author", "s:Drachenreiter", "b:Gamma", "s:Alpha", "s:Beta", "s:Tränen der Nacht", "b:Tränenmeer")
	// With the illustrator only, Abel is the value and Beta moves to the front.
	e.exec(`DELETE FROM series_authors WHERE author_id = 4`)
	wantOrder(t, e, "admin", "?sort=author", "s:Beta", "s:Drachenreiter", "b:Gamma", "s:Alpha", "s:Tränen der Nacht", "b:Tränenmeer")
}
