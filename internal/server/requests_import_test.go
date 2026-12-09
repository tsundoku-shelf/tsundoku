package server

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestImportSettingsAndRetryEndpoint(t *testing.T) {
	ts, admin, librarian, _, reader := metadataFixture(t)

	// Import targets: admins only; readonly libraries are no options.
	root := t.TempDir()
	mk := func(name, kind, mode string) int64 {
		dir := filepath.Join(root, name)
		os.MkdirAll(dir, 0o755)
		res, err := ts.db.Exec(`INSERT INTO libraries (name, root_path, kind, mode) VALUES (?, ?, ?, ?)`, name, dir, kind, mode)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	mk("Manga RO", "manga", "readonly")
	m1 := mk("Manga A", "manga", "managed")
	mk("Manga B", "manga", "managed")
	b1 := mk("Books", "book", "managed")
	reader.mustDo("GET", "/api/v1/requests/import-targets", "", http.StatusForbidden)
	librarian.mustDo("GET", "/api/v1/requests/import-targets", "", http.StatusForbidden)
	librarian.mustDo("PUT", "/api/v1/requests/import-targets", `{}`, http.StatusForbidden)

	type target struct {
		Selected  *int64 `json:"selected"`
		Effective *int64 `json:"effective"`
		Libraries []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"libraries"`
	}
	got := decodeJSON[map[string]target](t, admin.mustDo("GET", "/api/v1/requests/import-targets", "", http.StatusOK))
	if len(got["manga"].Libraries) != 2 || got["manga"].Effective != nil || got["book"].Effective == nil || *got["book"].Effective != b1 ||
		got["book"].Selected != nil || len(got["comic"].Libraries) != 0 {
		t.Fatalf("defaults: %+v", got)
	}
	admin.mustDo("PUT", "/api/v1/requests/import-targets", `{"manga": 1}`, http.StatusBadRequest) // the readonly one
	admin.mustDo("PUT", "/api/v1/requests/import-targets", `{"comic": `+itoa(m1)+`}`, http.StatusBadRequest)
	got = decodeJSON[map[string]target](t, admin.mustDo("PUT", "/api/v1/requests/import-targets", `{"manga": `+itoa(m1)+`}`, http.StatusOK))
	if got["manga"].Selected == nil || *got["manga"].Selected != m1 || *got["manga"].Effective != m1 {
		t.Fatalf("set: %+v", got)
	}
	got = decodeJSON[map[string]target](t, admin.mustDo("PUT", "/api/v1/requests/import-targets", `{"manga": null}`, http.StatusOK))
	if got["manga"].Selected != nil || got["manga"].Effective != nil {
		t.Fatalf("automatic: %+v", got)
	}

	// Clients: remove_after_import defaults by protocol and can be changed.
	var c struct {
		ID     int64 `json:"id"`
		Remove bool  `json:"remove_after_import"`
	}
	c = decodeJSON[struct {
		ID     int64 `json:"id"`
		Remove bool  `json:"remove_after_import"`
	}](t, admin.mustDo("POST", "/api/v1/requests/download-clients", `{"name":"SAB","kind":"sabnzbd","base_url":"http://127.0.0.1:1","api_key":"k"}`, http.StatusCreated))
	if !c.Remove {
		t.Fatal("usenet: on by default")
	}
	c2 := decodeJSON[struct {
		Remove bool `json:"remove_after_import"`
	}](t, admin.mustDo("PUT", "/api/v1/requests/download-clients/"+itoa(c.ID), `{"name":"SAB","kind":"sabnzbd","base_url":"http://127.0.0.1:1","remove_after_import":false}`, http.StatusOK))
	if c2.Remove {
		t.Fatal("switched off")
	}
	tc := decodeJSON[struct {
		Remove bool `json:"remove_after_import"`
	}](t, admin.mustDo("POST", "/api/v1/requests/download-clients", `{"name":"qB","kind":"qbittorrent","base_url":"http://127.0.0.1:1"}`, http.StatusCreated))
	if tc.Remove {
		t.Fatal("torrent: off by default")
	}

	// Retry: only for a request with a finished download; the reader sees no path and no retry.
	made := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", dune, http.StatusCreated))
	rid := itoa(made.Request.ID)
	librarian.mustDo("POST", "/api/v1/requests/"+rid+"/approve", "", http.StatusOK)
	librarian.mustDo("POST", "/api/v1/requests/"+rid+"/import", "", http.StatusConflict) // nothing downloaded
	ts.db.Exec(`UPDATE requests SET status = 'failed', status_detail = 'The downloaded files are not at /data/x', download_path = '/data/x' WHERE id = ?`, made.Request.ID)
	type view struct {
		Status   string `json:"status"`
		Detail   string `json:"status_detail"`
		CanRetry bool   `json:"can_retry_import"`
	}
	mine := decodeJSON[struct{ Items []view }](t, reader.mustDo("GET", "/api/v1/requests?filter=failed", "", http.StatusOK)).Items
	if len(mine) != 1 || mine[0].CanRetry || mine[0].Detail != "import failed" {
		t.Fatalf("reader view: %+v", mine)
	}
	counts := decodeJSON[struct{ Counts map[string]int }](t, reader.mustDo("GET", "/api/v1/requests?filter=done", "", http.StatusOK)).Counts
	if counts["failed"] != 1 || counts["done"] != 0 {
		t.Fatalf("a failed import counts as failed, not done: %+v", counts)
	}
	if n := len(decodeJSON[struct{ Items []view }](t, reader.mustDo("GET", "/api/v1/requests?filter=done", "", http.StatusOK)).Items); n != 0 {
		t.Fatalf("done still lists the failed request: %d", n)
	}
	reader.mustDo("POST", "/api/v1/requests/"+rid+"/import", "", http.StatusForbidden)
	staff := decodeJSON[struct{ Items []view }](t, librarian.mustDo("GET", "/api/v1/requests?filter=failed", "", http.StatusOK)).Items
	if len(staff) != 1 || !staff[0].CanRetry || staff[0].Detail != "The downloaded files are not at /data/x" {
		t.Fatalf("staff view: %+v", staff)
	}
	back := decodeJSON[view](t, librarian.mustDo("POST", "/api/v1/requests/"+rid+"/import", "", http.StatusOK))
	if back.Status != "importing" || back.Detail != "" {
		t.Fatalf("retry: %+v", back)
	}
}
