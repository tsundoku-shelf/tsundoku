package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/writeback"
)

// authorsFixture: library 1 (manga) is read-only, library 2 (books) is managed with write-back.
// "Haruichi Furudate" (1) has series 1 (library 1) and the standalone volume 2 (library 2); "FURUDATE Haruichi" (2) has
// series 2 (library 2, with a folder) and the volume 1 of series 1.
func authorsFixture(t *testing.T) (ts *testServer, librarian, limited, reader *client) {
	t.Helper()
	ts, _, librarian, limited, reader = metadataFixture(t)
	ts.meta.Writeback = &writeback.Writer{DB: ts.db, DataDir: ts.data}
	for _, q := range []string{
		`UPDATE libraries SET mode = 'managed' WHERE id = 2`,
		`UPDATE series SET folder = '/lib/books/Discworld', scan_key = 'Discworld' WHERE id = 2`,
		`INSERT INTO authors (id, name) VALUES (1, 'Haruichi Furudate'), (2, 'FURUDATE Haruichi'), (3, 'Someone Else')`,
		`INSERT INTO series_authors (series_id, author_id, role) VALUES (1, 1, 'writer')`,
		`INSERT INTO book_authors (book_id, author_id, role) VALUES (2, 1, 'author'), (1, 2, 'artist')`,
		`UPDATE series SET author_id = 2 WHERE id = 2`,
		`INSERT INTO book_authors (book_id, author_id, role) VALUES (2, 3, 'translator')`,
	} {
		exec(t, ts, q)
	}
	return
}

func TestAuthorEditRoles(t *testing.T) {
	ts, librarian, _, reader := authorsFixture(t)
	anon := ts.client()
	for _, r := range []struct{ method, path, body string }{
		{"PATCH", "/api/v1/authors/1", `{"born":"1979"}`},
		{"POST", "/api/v1/authors/1/merge", `{"from":[2]}`},
		{"DELETE", "/api/v1/authors/1/aliases/x", ""},
		{"GET", "/api/v1/authors/1/duplicates", ""},
		{"GET", "/api/v1/libraries/1/authors/duplicates", ""},
		{"GET", "/api/v1/authors/search?q=fur", ""},
	} {
		anon.mustDo(r.method, r.path, r.body, http.StatusUnauthorized)
		reader.mustDo(r.method, r.path, r.body, http.StatusForbidden)
	}
	librarian.mustDo("PATCH", "/api/v1/authors/99", `{"born":"1979"}`, http.StatusNotFound)
	librarian.mustDo("PATCH", "/api/v1/authors/1", `{"name":""}`, http.StatusBadRequest)
	librarian.mustDo("PATCH", "/api/v1/authors/1", `{"unknown":1}`, http.StatusBadRequest)
}

func TestAuthorRenameConflictAndAliases(t *testing.T) {
	ts, librarian, _, _ := authorsFixture(t)

	// The name of another author, in other case: 409 with the id, nothing changed.
	rec := librarian.mustDo("PATCH", "/api/v1/authors/1", `{"name":"furudate haruichi"}`, http.StatusConflict)
	var conflict struct {
		Code     string `json:"code"`
		AuthorID int64  `json:"author_id"`
		Name     string `json:"name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil || conflict.AuthorID != 2 || conflict.Code != "author_exists" || conflict.Name != "FURUDATE Haruichi" {
		t.Fatalf("%s", rec.Body)
	}
	if got := ts.queryString(t, `SELECT name FROM authors WHERE id = 1`); got != "Haruichi Furudate" {
		t.Fatalf("name = %q", got)
	}

	librarian.mustDo("PATCH", "/api/v1/authors/1", `{"name":"Furudate, Haruichi","born":"1979-03-17","website":"https://example.org"}`, http.StatusOK)
	rec = librarian.mustDo("GET", "/api/v1/authors/1", "", http.StatusOK)
	var got struct {
		Author struct {
			Name     string   `json:"name"`
			SortName string   `json:"sort_name"`
			Born     string   `json:"born"`
			Aliases  []string `json:"aliases"`
		} `json:"author"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Author.Name != "Furudate, Haruichi" || got.Author.Born != "1979-03-17" || len(got.Author.Aliases) != 1 || got.Author.Aliases[0] != "Haruichi Furudate" {
		t.Fatalf("%s", rec.Body)
	}

	// Remove the spelling (an escaped name in the path).
	librarian.mustDo("DELETE", "/api/v1/authors/1/aliases/"+url.PathEscape("Nobody"), "", http.StatusNotFound)
	librarian.mustDo("DELETE", "/api/v1/authors/1/aliases/"+url.PathEscape("Haruichi Furudate"), "", http.StatusNoContent)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM author_aliases`); n != 0 {
		t.Errorf("%d aliases", n)
	}
}

func TestAuthorDuplicatesAndMerge(t *testing.T) {
	ts, librarian, limited, _ := authorsFixture(t)

	rec := librarian.mustDo("GET", "/api/v1/authors/1/duplicates", "", http.StatusOK)
	var dups struct {
		Items []struct {
			ID          int64  `json:"id"`
			Match       string `json:"match"`
			SeriesCount int    `json:"series_count"`
			Libraries   []struct {
				ID int64 `json:"id"`
			} `json:"libraries"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &dups); err != nil || len(dups.Items) != 1 || dups.Items[0].ID != 2 || dups.Items[0].Match != "same" || len(dups.Items[0].Libraries) != 2 {
		t.Fatalf("%s", rec.Body)
	}
	rec = librarian.mustDo("GET", "/api/v1/libraries/1/authors/duplicates", "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"likely":true`) || strings.Count(rec.Body.String(), `"aliases"`) != 2 {
		t.Fatalf("%s", rec.Body)
	}
	rec = librarian.mustDo("GET", "/api/v1/authors/search?q=furudate", "", http.StatusOK)
	if strings.Count(rec.Body.String(), `"aliases"`) != 2 {
		t.Fatalf("%s", rec.Body)
	}
	// A librarian who only has library 1 sees both authors there, but not the other one's works in library 2.
	limited.mustDo("GET", "/api/v1/authors/3/duplicates", "", http.StatusNotFound)

	// Merge. The name must be one of the spellings.
	librarian.mustDo("POST", "/api/v1/authors/1/merge", `{"from":[2],"name":"Somebody"}`, http.StatusBadRequest)
	librarian.mustDo("POST", "/api/v1/authors/1/merge", `{"from":[]}`, http.StatusBadRequest)
	librarian.mustDo("POST", "/api/v1/authors/1/merge", `{"from":[77]}`, http.StatusNotFound)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_jobs`); n != 0 {
		t.Fatalf("%d jobs queued by refused requests", n)
	}
	librarian.mustDo("POST", "/api/v1/authors/1/merge", `{"from":[2],"name":"FURUDATE Haruichi"}`, http.StatusOK)

	if n := countRows(t, ts, `SELECT COUNT(*) FROM authors WHERE id = 2`); n != 0 {
		t.Error("merged author still there")
	}
	if got := ts.queryString(t, `SELECT name FROM authors WHERE id = 1`); got != "FURUDATE Haruichi" {
		t.Errorf("name = %q", got)
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM author_aliases WHERE author_id = 1`); n != 1 {
		t.Errorf("%d aliases", n)
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM series WHERE author_id = 1`); n != 1 {
		t.Errorf("series 2 not moved")
	}

	// Write-back: only the managed library 2 (series 2 with a folder, volume 2 without a series). Library 1 is read-only:
	// series 1 and volume 1 are not queued, so no file there can change.
	rows, err := ts.db.Query(`SELECT target_type || ':' || target_id FROM metadata_jobs WHERE kind = 'writeback' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var jobs []string
	for rows.Next() {
		var s string
		rows.Scan(&s)
		jobs = append(jobs, s)
	}
	if strings.Join(jobs, ",") != "book:2,series:2" {
		t.Errorf("write-back jobs = %v", jobs)
	}
}

// Without write-back in the library nothing is queued either.
func TestAuthorRenameNoWritebackWhenSwitchedOff(t *testing.T) {
	ts, librarian, _, _ := authorsFixture(t)
	exec(t, ts, `UPDATE libraries SET writeback = 0`)
	librarian.mustDo("PATCH", "/api/v1/authors/1", `{"name":"H. Furudate"}`, http.StatusOK)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_jobs`); n != 0 {
		t.Errorf("%d jobs", n)
	}
	exec(t, ts, `UPDATE libraries SET writeback = 1`)
	librarian.mustDo("PATCH", "/api/v1/authors/1", `{"name":"Haruichi F."}`, http.StatusOK)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_jobs WHERE kind = 'writeback'`); n == 0 {
		t.Errorf("nothing queued in the managed library")
	}
}

// Authors are global: a librarian restricted to library 1 may only change authors whose works all lie in library 1.
func TestAuthorEditScopeLimitedLibrarian(t *testing.T) {
	ts, librarian, limited, _ := authorsFixture(t)
	admin := ts.login("admin", adminPassword)
	// Author 4 only in library 1 (series 1); author 1 is in both libraries; author 3 only in library 2.
	exec(t, ts, `INSERT INTO authors (id, name) VALUES (4, 'Only Here')`)
	exec(t, ts, `INSERT INTO series_authors (series_id, author_id, role) VALUES (1, 4, 'writer')`)

	limited.mustDo("PATCH", "/api/v1/authors/4", `{"born":"1970"}`, http.StatusOK)
	rec := limited.mustDo("PATCH", "/api/v1/authors/1", `{"born":"1979"}`, http.StatusForbidden)
	if !strings.Contains(rec.Body.String(), `"code":"author_in_other_library"`) {
		t.Fatalf("%s", rec.Body)
	}
	limited.mustDo("DELETE", "/api/v1/authors/1/aliases/x", "", http.StatusForbidden)
	limited.mustDo("PATCH", "/api/v1/authors/3", `{"born":"1979"}`, http.StatusNotFound) // invisible
	limited.mustDo("POST", "/api/v1/authors/4/merge", `{"from":[1]}`, http.StatusForbidden)
	limited.mustDo("POST", "/api/v1/authors/4/merge", `{"from":[3]}`, http.StatusNotFound)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM authors WHERE id = 1`); n != 1 {
		t.Error("author 1 merged despite the refusal")
	}
	// The detail tells the UI.
	if body := limited.mustDo("GET", "/api/v1/authors/4", "", http.StatusOK).Body.String(); !strings.Contains(body, `"can_edit":true`) {
		t.Errorf("can_edit: %s", body)
	}
	if body := limited.mustDo("GET", "/api/v1/authors/1", "", http.StatusOK).Body.String(); !strings.Contains(body, `"can_edit":false`) {
		t.Errorf("can_edit: %s", body)
	}
	// A librarian with both libraries and an admin may.
	librarian.mustDo("PATCH", "/api/v1/authors/1", `{"born":"1979"}`, http.StatusOK)
	admin.mustDo("PATCH", "/api/v1/authors/1", `{"born":"1980"}`, http.StatusOK)
	admin.mustDo("POST", "/api/v1/authors/1/merge", `{"from":[2]}`, http.StatusOK)
}

// The libraries decide how author names are shown (naming_author), also for manga and comic libraries; the stored name
// stays in "name". Across libraries the sorted form needs every library of the author to ask for it.
func TestAuthorDisplayNameFollowsLibrary(t *testing.T) {
	ts, librarian, _, _ := authorsFixture(t)
	display := func(path string) string {
		var got struct {
			Items []struct {
				ID          int64  `json:"id"`
				Name        string `json:"name"`
				DisplayName string `json:"display_name"`
			} `json:"items"`
			Author struct {
				Name        string `json:"name"`
				DisplayName string `json:"display_name"`
			} `json:"author"`
		}
		rec := librarian.mustDo("GET", path, "", http.StatusOK)
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Author.Name != "" {
			return got.Author.Name + "|" + got.Author.DisplayName
		}
		var out []string
		for _, it := range got.Items {
			if it.ID == 1 {
				out = append(out, it.Name+"|"+it.DisplayName)
			}
		}
		return strings.Join(out, ",")
	}
	exec(t, ts, `UPDATE libraries SET naming_author = 'sorted' WHERE id = 1`) // manga
	if got := display("/api/v1/libraries/1/authors"); got != "Haruichi Furudate|Furudate, Haruichi" {
		t.Errorf("manga library: %q", got)
	}
	if got := display("/api/v1/libraries/2/authors"); got != "Haruichi Furudate|Haruichi Furudate" {
		t.Errorf("book library: %q", got)
	}
	if got := display("/api/v1/authors/1"); got != "Haruichi Furudate|Haruichi Furudate" {
		t.Errorf("one library asks for natural: %q", got)
	}
	exec(t, ts, `UPDATE libraries SET naming_author = 'sorted' WHERE id = 2`)
	if got := display("/api/v1/authors/1"); got != "Haruichi Furudate|Furudate, Haruichi" {
		t.Errorf("all libraries ask for sorted: %q", got)
	}
	if got := display("/api/v1/authors"); got != "Haruichi Furudate|Furudate, Haruichi" {
		t.Errorf("overview: %q", got)
	}
	var s struct {
		Series struct {
			Author *string `json:"author"`
		} `json:"series"`
	}
	json.Unmarshal(librarian.mustDo("GET", "/api/v1/series/2", "", http.StatusOK).Body.Bytes(), &s)
	if s.Series.Author == nil || *s.Series.Author != "FURUDATE, Haruichi" {
		t.Errorf("series author = %v", s.Series.Author)
	}
	var b struct {
		Authors []struct {
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
		} `json:"authors"`
	}
	json.Unmarshal(librarian.mustDo("GET", "/api/v1/books/2", "", http.StatusOK).Body.Bytes(), &b)
	if len(b.Authors) == 0 || b.Authors[0].Name != "Haruichi Furudate" || b.Authors[0].DisplayName != "Furudate, Haruichi" {
		t.Errorf("book authors = %+v", b.Authors)
	}
}
