package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/writeback"
)

func TestVolumesEditAnswers(t *testing.T) {
	ts, _, librarian, _, _ := volumesFixture(t)
	const url = "/api/v1/series/1/volumes"
	check := func(body string, code int, want string) {
		t.Helper()
		rec := librarian.mustDo("PUT", url, body, code)
		if got := strings.TrimSpace(rec.Body.String()); got != want {
			t.Errorf("%.80s: %s, want %s", body, got, want)
		}
	}
	bad := func(body, field, msg string) {
		t.Helper()
		check(body, 400, `{"error":"`+msg+`","field":"`+field+`"}`)
	}
	many := strings.Repeat(`{"number":1},`, 1000) + `{"number":1}`
	number := "a volume number must be between 0 and 10000"
	check(`{`, 400, `{"error":"invalid JSON"}`)
	bad(`{"total":-1,"volumes":[`+many+`]}`, "volumes", "too many volumes (at most 1000)")
	bad(`{"removed":[`+strings.Repeat(`1,`, 1000)+`1]}`, "volumes", "too many volumes (at most 1000)")
	bad(`{"total":10001,"volumes":[{"number":0}]}`, "total", "total volumes must be a whole number between 0 and 10000")
	bad(`{"volumes":[{"number":0,"release_date":"x"}]}`, "number", number)
	bad(`{"volumes":[{"number":3},{"number":3}]}`, "number", "a volume number appears twice")
	bad(`{"volumes":[{"number":3,"title":"`+strings.Repeat("x", 501)+`","author":"`+strings.Repeat("x", 401)+`"}]}`, "title", "a title is too long (at most 500 characters)")
	bad(`{"volumes":[{"number":3,"author":"`+strings.Repeat("x", 401)+`","release_date":"x"}]}`, "author", "an author is too long (at most 400 characters)")
	bad(`{"volumes":[{"number":3,"release_date":"x","new_number":0}]}`, "release_date", "a release date must look like 2019, 2019-05 or 2019-05-17")
	bad(`{"volumes":[{"number":3,"new_number":0,"book_id":99}]}`, "new_number", number)
	bad(`{"volumes":[{"number":3,"book_id":99}]}`, "book_id", "the book is not part of the series")
	bad(`{"volumes":[{"number":3,"book_id":2}],"removed":[0]}`, "book_id", "the book is not part of the series")
	bad(`{"total":5,"removed":[0]}`, "removed", number)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM series_manual_volumes`); n != 0 {
		t.Errorf("rejected input stored: %d", n)
	}
}

// All writes of one call are committed together: a failure in the last one (the hand-kept rows) leaves the total
// and the books as they were and queues nothing.
func TestVolumesEditAllOrNothing(t *testing.T) {
	for name, total := range map[string]string{"new total": `"total":8`, "reset total": `"reset_total":true`} {
		t.Run(name, func(t *testing.T) {
			ts, _, librarian, _, _ := volumesFixture(t)
			ts.meta.Writeback = &writeback.Writer{DB: ts.db, DataDir: ts.data}
			enableFake(t, librarian.ts.login("admin", "correct horse battery")) // a reset queues a refresh
			exec(t, ts, `UPDATE libraries SET mode = 'managed', writeback = 1 WHERE id = 1`)
			exec(t, ts, `UPDATE series SET folder = '/lib/manga/Berserk' WHERE id = 1`)
			exec(t, ts, `INSERT INTO series_manual_volumes (series_id, number, title, author, release_date, hidden, added) VALUES (1, 9, 'Old', '', '', 0, 1)`)
			exec(t, ts, `CREATE TRIGGER fail_manual BEFORE INSERT ON series_manual_volumes BEGIN SELECT RAISE(ABORT, 'no'); END`)
			body := `{` + total + `,"volumes":[{"number":2,"book_id":10,"title":"Edited"},{"number":3,"title":"New"}],"removed":[9]}`
			librarian.mustDo("PUT", "/api/v1/series/1/volumes", body, http.StatusInternalServerError)
			for q, want := range map[string]string{
				`SELECT total_volumes FROM series WHERE id = 1`:                   "6",
				`SELECT title FROM books WHERE id = 10`:                           "Berserk v02",
				`SELECT group_concat(number || title) FROM series_manual_volumes`: "9.0Old",
				`SELECT COUNT(*) FROM series_locked_fields`:                       "0",
				`SELECT COUNT(*) FROM book_locked_fields`:                         "0",
				`SELECT COUNT(*) FROM metadata_field_sources`:                     "0",
				`SELECT COUNT(*) FROM metadata_jobs`:                              "0",
			} {
				if got := ts.queryString(t, q); got != want {
					t.Errorf("%s: %s, want %s", q, got, want)
				}
			}

			// Without the failure the same call stores everything and queues the files.
			exec(t, ts, `DROP TRIGGER fail_manual`)
			librarian.mustDo("PUT", "/api/v1/series/1/volumes", body, http.StatusOK)
			if got := ts.queryString(t, `SELECT title FROM books WHERE id = 10`); got != "Edited" {
				t.Errorf("book: %s", got)
			}
			if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_jobs WHERE target_type = 'book' AND target_id = 10 AND kind = 'writeback'`); n != 1 {
				t.Errorf("write-back of the book: %d", n)
			}
			kind := "writeback"
			if name == "reset total" {
				kind = "refresh" // the refresh is queued after the write-back of the unlock and takes its place
			}
			if got := ts.queryString(t, `SELECT kind FROM metadata_jobs WHERE target_type = 'series' AND target_id = 1`); got != kind {
				t.Errorf("series job: %s, want %s", got, kind)
			}
		})
	}
}

func TestCreateAndDeleteSeriesAnswers(t *testing.T) {
	ts, _, librarian, _, reader := metadataFixture(t)
	exec(t, ts, `INSERT INTO libraries (id, name, root_path, kind, mode) VALUES (3, 'Managed', '/lib/managed', 'book', 'managed')`)
	exec(t, ts, `INSERT INTO user_libraries (user_id, library_id) SELECT id, 3 FROM users WHERE username IN ('librarian', 'reader')`)
	fake := metadatatest.New("lookup")
	fake.AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "x", Title: "Saga", Authors: []metadata.Person{{Name: "Ann Writer"}}},
		Volumes: []metadata.VolumeMetadata{{Number: 1}, {Number: 2}}})
	ts.meta.Registry.Register(fake.Factory())
	librarian.ts.login("admin", "correct horse battery").mustDo("PUT", "/api/v1/metadata/providers/lookup", `{"enabled":true}`, http.StatusOK)

	check := func(c *client, body string, code int, want string) {
		t.Helper()
		rec := c.mustDo("POST", "/api/v1/requests/series", body, code)
		if got := strings.TrimSpace(rec.Body.String()); got != want {
			t.Errorf("%.80s: %s, want %s", body, got, want)
		}
	}
	bad := func(c *client, body, field, msg string) {
		t.Helper()
		check(c, body, 400, `{"error":"`+msg+`","field":"`+field+`"}`)
	}
	var many []string
	for i := range 201 {
		many = append(many, fmt.Sprint(i+1))
	}
	check(reader, `{`, 400, `{"error":"invalid JSON"}`)
	bad(reader, `{"media_type":"film","total":0}`, "media_type", "unknown media type")
	bad(reader, `{"media_type":"book","numbers":[`+strings.Join(many, ",")+`],"total":0}`, "numbers", "too many volumes at once")
	bad(reader, `{"media_type":"book","total":0}`, "numbers", "choose at least one volume")
	bad(librarian, `{"media_type":"book","total":1001,"language":"xx-nope"}`, "total", "the number of volumes must be between 1 and 1000")
	bad(librarian, `{"media_type":"book","language":"??","library_id":99}`, "language", "unknown language")
	bad(librarian, `{"media_type":"book","library_id":2}`, "library_id", "choose a managed library of this type")
	bad(librarian, `{"media_type":"book"}`, "library_id", "choose a managed library of this type")
	librarian.mustDo("POST", "/api/v1/requests/series", `{"media_type":"book","library_id":3,"refs":[{"provider":"lookup","id":"none"}]}`, http.StatusNotFound)
	bad(reader, `{"media_type":"book","library_id":3,"refs":[{"provider":"lookup","id":"x"}],"numbers":[7]}`, "numbers", "none of these volumes can be requested")

	// Hidden and owned volumes of an existing series are skipped.
	exec(t, ts, `INSERT INTO series (id, library_id, title, scan_key) VALUES (5, 3, 'Saga', 'manual:saga')`)
	exec(t, ts, `INSERT INTO series_provider_ids (series_id, provider, value) VALUES (5, 'lookup', 'x')`)
	exec(t, ts, `INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES (50, 3, 5, '/lib/managed/s1.epub', 'epub', 'S1', 1, 1)`)
	rec := librarian.mustDo("POST", "/api/v1/requests/series", `{"media_type":"book","library_id":3,"refs":[{"provider":"lookup","id":"x"}],"numbers":[2,1,2]}`, 200)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"created":false,"existing":0,"library_id":3,"requested":1,"series_id":5,"skipped":[1]}` {
		t.Errorf("existing: %s", got)
	}

	// Removing.
	del := func(id string, code int, want string) {
		t.Helper()
		rec := librarian.mustDo("DELETE", "/api/v1/series/"+id, "", code)
		if got := strings.TrimSpace(rec.Body.String()); got != want {
			t.Errorf("delete %s: %s, want %s", id, got, want)
		}
	}
	del("5", 409, `{"error":"only a series without books can be removed"}`)
	librarian.mustDo("DELETE", "/api/v1/series/99", "", http.StatusNotFound)
	exec(t, ts, `DELETE FROM books WHERE id = 50`)
	exec(t, ts, `INSERT INTO authors (id, name) VALUES (90, 'Orphan')`)
	exec(t, ts, `UPDATE series SET author_id = 90 WHERE id = 5`)
	files := []string{library.SeriesCoverPath(ts.data, 5), library.SeriesBannerPath(ts.data, 5)}
	for _, p := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	del("5", 200, `{"ok":true}`)
	for _, p := range files {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s left: %v", p, err)
		}
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM authors WHERE id = 90`); n != 0 {
		t.Error("orphan author left")
	}
	if got := ts.queryString(t, `SELECT group_concat(status) FROM requests`); got != "cancelled" {
		t.Errorf("requests: %s", got)
	}
}

func searchHits(c ...metadata.Candidate) func(context.Context, metadata.Query) ([]metadata.Candidate, error) {
	return func(context.Context, metadata.Query) ([]metadata.Candidate, error) { return c, nil }
}

// The ways a search hit counts as being in the library, and what does not count.
func TestRequestsSearchInLibrary(t *testing.T) {
	ts, admin, _, _, reader := metadataFixture(t)
	fake := metadatatest.New("lookup")
	fake.SearchBookFn = searchHits(
		metadata.Candidate{ExternalID: "book-id", Title: "Other name"},
		metadata.Candidate{ExternalID: "wished-id", Title: "Wished"},
		metadata.Candidate{ExternalID: "a", Title: "Standalone", Authors: []string{"Jane Doe"}},
		metadata.Candidate{ExternalID: "b", Title: "Signed", Authors: []string{"Doe Jane"}},
		metadata.Candidate{ExternalID: "c", Title: "Foreign", Authors: []string{"Jane Doe"}},
		metadata.Candidate{ExternalID: "d", Title: "Adult"},
	)
	ts.meta.Registry.Register(fake.Factory())
	admin.mustDo("PUT", "/api/v1/metadata/providers/lookup", `{"enabled":true}`, http.StatusOK)
	exec(t, ts, `INSERT INTO book_provider_ids (book_id, provider, value) VALUES (2, 'lookup', 'book-id')`)
	exec(t, ts, `INSERT INTO series (id, library_id, title, wanted) VALUES (8, 2, 'Wished', 1)`)
	exec(t, ts, `INSERT INTO series_provider_ids (series_id, provider, value) VALUES (8, 'lookup', 'wished-id')`)
	exec(t, ts, `INSERT INTO books (id, library_id, path, format, title, size_bytes) VALUES
		(20, 2, '/lib/books/s', 'epub', 'Signed', 1), (21, 2, '/lib/books/f', 'epub', 'Foreign', 1)`)
	exec(t, ts, `INSERT INTO books (id, library_id, path, format, title, size_bytes, age_rating) VALUES (22, 2, '/lib/books/ad', 'epub', 'Adult', 1, '18')`)
	exec(t, ts, `INSERT INTO authors (id, name) VALUES (80, 'Jane Doe'), (81, 'John Roe')`)
	exec(t, ts, `INSERT INTO book_authors (book_id, author_id) VALUES (20, 80), (21, 81)`)
	found := func() string {
		t.Helper()
		res := decodeJSON[searchResp](t, reader.mustDo("GET", "/api/v1/requests/search?q=x&type=book", "", http.StatusOK))
		var out []string
		for _, h := range res.Items {
			if h.InLibrary {
				out = append(out, h.ProviderID)
			}
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	if got := found(); got != "a,b,book-id,d" {
		t.Errorf("in library: %s", got)
	}
	exec(t, ts, `UPDATE users SET max_age_rating = 12, allow_unrated = 1 WHERE username = 'reader'`)
	if got := found(); got != "a,b,book-id" {
		t.Errorf("with age limit: %s", got)
	}
}

// The refresh of a new series is queued even if a later step fails: a retry finds the series and would not queue
// it anymore.
func TestCreateSeriesAlwaysQueuesRefresh(t *testing.T) {
	setup := func(t *testing.T) (*testServer, *client) {
		ts, _, librarian, _, _ := metadataFixture(t)
		exec(t, ts, `INSERT INTO libraries (id, name, root_path, kind, mode) VALUES (3, 'Managed', '/lib/managed', 'book', 'managed')`)
		exec(t, ts, `INSERT INTO user_libraries (user_id, library_id) SELECT id, 3 FROM users WHERE username = 'librarian'`)
		fake := metadatatest.New("lookup")
		fake.AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "x", Title: "Saga"},
			Volumes: []metadata.VolumeMetadata{{Number: 1}}})
		ts.meta.Registry.Register(fake.Factory())
		librarian.ts.login("admin", "correct horse battery").mustDo("PUT", "/api/v1/metadata/providers/lookup", `{"enabled":true}`, http.StatusOK)
		return ts, librarian
	}
	const body = `{"media_type":"book","library_id":3,"refs":[{"provider":"lookup","id":"x"}],"numbers":[1],"watch":true}`
	const queued = `SELECT COUNT(*) FROM metadata_jobs j JOIN series s ON s.id = j.target_id
		WHERE j.target_type = 'series' AND j.kind = 'refresh' AND s.title = 'Saga'`

	t.Run("a later step fails", func(t *testing.T) {
		ts, librarian := setup(t)
		exec(t, ts, `CREATE TRIGGER fail_request BEFORE INSERT ON requests BEGIN SELECT RAISE(ABORT, 'no'); END`)
		librarian.mustDo("POST", "/api/v1/requests/series", body, http.StatusInternalServerError)
		if n := countRows(t, ts, queued); n != 1 {
			t.Errorf("refresh jobs: %d", n)
		}
	})
	t.Run("queueing fails", func(t *testing.T) {
		ts, librarian := setup(t)
		exec(t, ts, `CREATE TRIGGER fail_job BEFORE INSERT ON metadata_jobs BEGIN SELECT RAISE(ABORT, 'no'); END`)
		librarian.mustDo("POST", "/api/v1/requests/series", body, http.StatusInternalServerError)
		if n := countRows(t, ts, `SELECT COUNT(*) FROM requests`); n != 1 {
			t.Errorf("requests: %d", n)
		}
		if n := countRows(t, ts, `SELECT COUNT(*) FROM series_watch`); n != 1 {
			t.Errorf("watches: %d", n)
		}
	})
}
