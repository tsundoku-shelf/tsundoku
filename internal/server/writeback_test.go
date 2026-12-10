package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/writeback"
)

func TestLibraryWritebackSettingAndAction(t *testing.T) {
	ts, admin, librarian, _, reader := metadataFixture(t)
	ts.meta.Writeback = &writeback.Writer{DB: ts.db, DataDir: ts.data}
	// Library 2 is managed, library 1 stays read-only. Both have write-back switched on by default.
	exec(t, ts, `UPDATE libraries SET mode = 'managed' WHERE id = 2`)
	exec(t, ts, `INSERT INTO series (id, library_id, title, folder, scan_key) VALUES (10, 2, 'Discworld Folder', '/lib/books/x', 'x')`)

	rec := admin.mustDo("GET", "/api/v1/libraries/2", "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"writeback":true`) || !strings.Contains(rec.Body.String(), `"mode":"managed"`) {
		t.Fatalf("%s", rec.Body)
	}

	// Only admins change the setting.
	librarian.mustDo("PATCH", "/api/v1/libraries/2", `{"writeback":false}`, http.StatusForbidden)
	reader.mustDo("PATCH", "/api/v1/libraries/2", `{"writeback":false}`, http.StatusForbidden)
	admin.ts.client().mustDo("PATCH", "/api/v1/libraries/2", `{"writeback":false}`, http.StatusUnauthorized)
	admin.mustDo("PATCH", "/api/v1/libraries/99", `{"writeback":false}`, http.StatusNotFound)

	// The action: readers may not, librarians may, read-only libraries and disabled write-back answer 409.
	reader.mustDo("POST", "/api/v1/libraries/2/metadata/writeback", "", http.StatusForbidden)
	librarian.mustDo("POST", "/api/v1/libraries/1/metadata/writeback", "", http.StatusConflict)

	rec = admin.mustDo("PATCH", "/api/v1/libraries/2", `{"writeback":false}`, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"writeback":false`) {
		t.Fatalf("%s", rec.Body)
	}
	librarian.mustDo("POST", "/api/v1/libraries/2/metadata/writeback", "", http.StatusConflict)
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_jobs`); n != 0 {
		t.Fatalf("%d jobs queued by refused requests", n)
	}

	admin.mustDo("PATCH", "/api/v1/libraries/2", `{"writeback":true}`, http.StatusOK)
	rec = librarian.mustDo("POST", "/api/v1/libraries/2/metadata/writeback", "", http.StatusAccepted)
	if !strings.Contains(rec.Body.String(), `"queued":2`) { // the epub and the series folder
		t.Errorf("%s", rec.Body)
	}
	if n := countRows(t, ts, `SELECT COUNT(*) FROM metadata_jobs WHERE kind = 'writeback' AND not_before = 0`); n != 2 {
		t.Errorf("%d write-back jobs queued to run at once", n)
	}
	rec = librarian.mustDo("GET", "/api/v1/metadata/jobs", "", http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"writeback":2`) {
		t.Errorf("%s", rec.Body)
	}
}
