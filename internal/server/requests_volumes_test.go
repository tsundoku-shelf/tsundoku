package server

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

type volStatus struct {
	Total     *int      `json:"total"`
	Owned     []float64 `json:"owned"`
	Missing   []float64 `json:"missing"`
	Requested []struct {
		Number    float64  `json:"number"`
		RequestID int64    `json:"request_id"`
		Status    string   `json:"status"`
		Progress  *float64 `json:"progress"`
		Mine      bool     `json:"mine"`
	} `json:"requested"`
	Announced []struct {
		Number float64 `json:"number"`
		Date   string  `json:"date"`
		Title  string  `json:"title"`
	} `json:"announced"`
	Extras []struct {
		Number float64 `json:"number"`
		Date   string  `json:"date"`
		Title  string  `json:"title"`
	} `json:"extras"`
	MarkedComplete bool              `json:"marked_complete"`
	Watched        bool              `json:"watched"`
	WatchedBy      string            `json:"watched_by"`
	CanWatch       bool              `json:"can_watch"`
	Finished       bool              `json:"finished"`
	Complete       bool              `json:"complete"`
	Titles         map[string]string `json:"titles"`
}

// volumesFixture: series 1 "Berserk" (manga library 1) owns volumes 1, 2 and 4 and has 6 volumes in
// the metadata, volume 7 announced. Series 2 sits in the book library 2.
func volumesFixture(t *testing.T) (ts *testServer, admin, librarian, limited, reader *client) {
	t.Helper()
	ts, admin, librarian, limited, reader = metadataFixture(t)
	for _, q := range []string{
		`UPDATE books SET number = 1 WHERE id = 1`,
		`INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES
			(10, 1, 1, '/lib/manga/b2.cbz', 'cbz', 'Berserk v02', 2, 1), (11, 1, 1, '/lib/manga/b4.cbz', 'cbz', 'Berserk v04', 4, 1),
			(12, 1, 1, '/lib/manga/b45.cbz', 'cbz', 'Berserk v04.5', 4.5, 1)`,
		`UPDATE series SET total_volumes = 6, volumes_checked_at = datetime('now') WHERE id = 1`,
		`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (1, 7, '2999-01-06', 'fake', 'Die Eklipse'), (1, 3, '', 'fake', 'Der Schwarze Schwertkämpfer'), (1, 4.5, '', 'fake', '')`,
	} {
		if _, err := ts.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return
}

func volumes(t *testing.T, c *client, id int, want int) volStatus {
	t.Helper()
	return decodeJSON[volStatus](t, c.mustDo("GET", fmt.Sprintf("/api/v1/series/%d/volumes-status", id), "", want))
}

func TestVolumesStatus(t *testing.T) {
	_, admin, _, limited, reader := volumesFixture(t)
	v := volumes(t, reader, 1, http.StatusOK)
	if fmt.Sprint(v.Owned) != "[1 2 4 4.5]" || fmt.Sprint(v.Missing) != "[3 5 6]" || v.Total == nil || *v.Total != 6 {
		t.Fatalf("status: %+v", v)
	}
	if len(v.Announced) != 1 || v.Announced[0].Number != 7 || v.Announced[0].Date != "2999-01-06" || v.Announced[0].Title != "Die Eklipse" {
		t.Fatalf("announced: %+v", v.Announced)
	}
	if len(v.Titles) != 2 || v.Titles["3"] != "Der Schwarze Schwertkämpfer" || v.Titles["7"] != "Die Eklipse" {
		t.Fatalf("titles: %+v", v.Titles)
	}
	if v.Watched || v.CanWatch {
		t.Fatalf("reader: %+v", v)
	}
	if v := volumes(t, admin, 1, http.StatusOK); !v.CanWatch {
		t.Fatalf("admin: %+v", v)
	}
	// A series without volume information has no gaps.
	if v := volumes(t, reader, 2, http.StatusOK); len(v.Missing) != 0 || v.Total != nil || v.Titles == nil || len(v.Titles) != 0 {
		t.Fatalf("unknown total: %+v", v)
	}
	volumes(t, reader, 99, http.StatusNotFound)
	// A series in a library the user may not see does not exist for them.
	volumes(t, limited, 2, http.StatusNotFound)
}

func TestRequestMissing(t *testing.T) {
	ts, admin, librarian, limited, reader := volumesFixture(t)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"trusted","password":"a long password for trusted","role":"reader","library_ids":[1],"auto_approve_requests":true}`, http.StatusCreated)
	trusted := ts.login("trusted", "a long password for trusted")
	anon := ts.client()
	anon.mustDo("POST", "/api/v1/series/1/request-missing", "", http.StatusUnauthorized)
	limited.mustDo("POST", "/api/v1/series/2/request-missing", "", http.StatusNotFound)
	reader.mustDo("POST", "/api/v1/series/1/request-missing", `{"numbers":[1],"bogus":1}`, http.StatusBadRequest)

	// A reader's request for one volume waits for approval; owned and unknown numbers are skipped.
	type resp struct {
		Created  []reqItem `json:"created"`
		Existing int       `json:"existing"`
		Skipped  []float64 `json:"skipped"`
	}
	r1 := decodeJSON[resp](t, reader.mustDo("POST", "/api/v1/series/1/request-missing", `{"numbers":[3, 1, 99, 7]}`, http.StatusCreated))
	if len(r1.Created) != 1 || r1.Created[0].Status != "pending" || fmt.Sprint(r1.Skipped) != "[1 99 7]" {
		t.Fatalf("reader: %+v", r1)
	}
	if v := volumes(t, reader, 1, http.StatusOK); fmt.Sprint(v.Missing) != "[5 6]" || len(v.Requested) != 1 || v.Requested[0].Number != 3 ||
		v.Requested[0].Status != "pending" || !v.Requested[0].Mine {
		t.Fatalf("after one request: %+v", v)
	}
	// Asking again for the same volume creates nothing.
	r2 := decodeJSON[resp](t, reader.mustDo("POST", "/api/v1/series/1/request-missing", `{"numbers":[3]}`, http.StatusOK))
	if len(r2.Created) != 0 || fmt.Sprint(r2.Skipped) != "[3]" {
		t.Fatalf("dedupe: %+v", r2)
	}
	// Without numbers: all that is still missing, auto approved for a trusted user, linked to the series with the series' data.
	r3 := decodeJSON[resp](t, trusted.mustDo("POST", "/api/v1/series/1/request-missing", "", http.StatusCreated))
	if len(r3.Created) != 2 || r3.Created[0].Status != "approved" || *r3.Created[0].Volume != 5 || *r3.Created[1].Volume != 6 {
		t.Fatalf("all: %+v", r3)
	}
	var mt, title, author string
	var series, user int64
	var vol float64
	if err := ts.db.QueryRow(`SELECT media_type, title, volume, series_id, user_id, status FROM requests WHERE id = ?`, r3.Created[0].ID).
		Scan(&mt, &title, &vol, &series, &user, &author); err != nil || mt != "manga" || title != "Berserk" || vol != 5 || series != 1 || author != "approved" {
		t.Fatalf("row: %v %v %v %v %v %v %v", mt, title, vol, series, user, author, err)
	}
	// Nothing is missing any more: a call is an empty success. Hidden requests of other users still count as requested.
	r4 := decodeJSON[resp](t, librarian.mustDo("POST", "/api/v1/series/1/request-missing", "", http.StatusOK))
	if len(r4.Created) != 0 {
		t.Fatalf("empty: %+v", r4)
	}
	v := volumes(t, librarian, 1, http.StatusOK)
	if len(v.Missing) != 0 || len(v.Requested) != 3 {
		t.Fatalf("requested: %+v", v)
	}
	// Progress of a download is passed on.
	if _, err := ts.db.Exec(`UPDATE requests SET status = 'downloading', download_progress = 0.4 WHERE id = ?`, r3.Created[0].ID); err != nil {
		t.Fatal(err)
	}
	for _, r := range volumes(t, reader, 1, http.StatusOK).Requested {
		if r.Number == 5 && (r.Progress == nil || *r.Progress != 0.4 || r.Mine) {
			t.Fatalf("progress: %+v", r)
		}
	}
	// A cancelled request opens the gap again.
	librarian.mustDo("POST", fmt.Sprintf("/api/v1/requests/%d/cancel", r3.Created[1].ID), "", http.StatusOK)
	if v := volumes(t, reader, 1, http.StatusOK); fmt.Sprint(v.Missing) != "[6]" {
		t.Fatalf("after cancel: %+v", v)
	}
}

func TestWatchPermissions(t *testing.T) {
	ts, admin, librarian, limited, reader := volumesFixture(t)
	anon := ts.client()
	anon.mustDo("PUT", "/api/v1/series/1/watch", `{"on":true}`, http.StatusUnauthorized)
	reader.mustDo("PUT", "/api/v1/series/1/watch", `{"on":true}`, http.StatusForbidden)
	reader.mustDo("GET", "/api/v1/requests/watched", "", http.StatusForbidden)
	limited.mustDo("PUT", "/api/v1/series/2/watch", `{"on":true}`, http.StatusNotFound)
	librarian.mustDo("PUT", "/api/v1/series/99/watch", `{"on":true}`, http.StatusNotFound)
	librarian.mustDo("PUT", "/api/v1/series/1/watch", `{}`, http.StatusBadRequest)

	librarian.mustDo("PUT", "/api/v1/series/1/watch", `{"on":true}`, http.StatusOK)
	librarian.mustDo("PUT", "/api/v1/series/1/watch", `{"on":true}`, http.StatusOK) // idempotent
	if v := volumes(t, reader, 1, http.StatusOK); !v.Watched || v.WatchedBy != "" || v.CanWatch {
		t.Fatalf("reader sees: %+v", v) // readers see that it is watched, not by whom
	}
	if v := volumes(t, admin, 1, http.StatusOK); !v.Watched || v.WatchedBy != "librarian" {
		t.Fatalf("admin sees: %+v", v)
	}
	list := decodeJSON[struct {
		Items []struct {
			SeriesID int64 `json:"series_id"`
			Title    string
			Next     *struct {
				Number float64 `json:"number"`
				Date   string  `json:"date"`
			} `json:"next"`
			Missing int `json:"missing"`
		} `json:"items"`
	}](t, librarian.mustDo("GET", "/api/v1/requests/watched", "", http.StatusOK))
	if len(list.Items) != 1 || list.Items[0].SeriesID != 1 || list.Items[0].Next == nil || list.Items[0].Next.Number != 7 || list.Items[0].Missing != 3 {
		t.Fatalf("watched: %+v", list)
	}
	// A librarian sees only the watched series of the libraries they may see.
	admin.mustDo("PUT", "/api/v1/series/2/watch", `{"on":true}`, http.StatusOK)
	type items struct {
		Items []struct{} `json:"items"`
	}
	if l := decodeJSON[items](t, limited.mustDo("GET", "/api/v1/requests/watched", "", http.StatusOK)); len(l.Items) != 1 {
		t.Fatalf("limited: %+v", l)
	}
	if l := decodeJSON[items](t, admin.mustDo("GET", "/api/v1/requests/watched", "", http.StatusOK)); len(l.Items) != 2 {
		t.Fatalf("admin: %+v", l)
	}
	admin.mustDo("PUT", "/api/v1/series/2/watch", `{"on":false}`, http.StatusOK)
	librarian.mustDo("PUT", "/api/v1/series/1/watch", `{"on":false}`, http.StatusOK)
	if v := volumes(t, reader, 1, http.StatusOK); v.Watched {
		t.Fatalf("off: %+v", v)
	}
}

func TestWatcherRequestsOnlyNewVolumes(t *testing.T) {
	ts, _, librarian, _, reader := volumesFixture(t)
	// Switching the watch on goes by the real clock, so the release has to lie in its future.
	now := time.Date(2099, 12, 3, 12, 0, 0, 0, time.UTC)
	ts.dl.Now = func() time.Time { return now }
	count := func() int {
		var n int
		if err := ts.db.QueryRow(`SELECT COUNT(*) FROM requests`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	setKnown := func(date string) {
		if _, err := ts.db.Exec(`UPDATE series_known_volumes SET release_date = ? WHERE series_id = 1 AND number = 7`, date); err != nil {
			t.Fatal(err)
		}
	}
	setKnown("2099-12-20")

	// Watching starts with gaps 3, 5 and 6 and the announced 7: old gaps stay manual, nothing is requested now.
	librarian.mustDo("PUT", "/api/v1/series/1/watch", `{"on":true}`, http.StatusOK)
	ts.dl.CheckWatched(t.Context())
	if count() != 0 {
		t.Fatalf("requests right after watching: %d", count())
	}
	// Before the release date still nothing.
	now = time.Date(2099, 12, 19, 12, 0, 0, 0, time.UTC)
	ts.dl.CheckWatched(t.Context())
	if count() != 0 {
		t.Fatalf("requests before the release: %d", count())
	}
	// On the release date volume 7 is requested, approved, in the name of whoever watches, and only once.
	now = time.Date(2099, 12, 20, 6, 0, 0, 0, time.UTC)
	ts.dl.CheckWatched(t.Context())
	ts.dl.CheckWatched(t.Context())
	ts.dl.SeriesRefreshed(t.Context(), 1)
	if count() != 1 {
		t.Fatalf("requests on the release day: %d", count())
	}
	var vol float64
	var status, who string
	var series int64
	if err := ts.db.QueryRow(`SELECT r.volume, r.status, u.username, r.series_id FROM requests r JOIN users u ON u.id = r.user_id`).Scan(&vol, &status, &who, &series); err != nil ||
		vol != 7 || status != "approved" || who != "librarian" || series != 1 {
		t.Fatalf("request: %v %v %v %v %v", vol, status, who, series, err)
	}
	if v := volumes(t, reader, 1, http.StatusOK); fmt.Sprint(v.Missing) != "[3 5 6]" || len(v.Requested) != 1 {
		t.Fatalf("after: %+v", v)
	}
	// Cancelling it does not bring it back: a volume is asked for once.
	if _, err := ts.db.Exec(`UPDATE requests SET status = 'cancelled'`); err != nil {
		t.Fatal(err)
	}
	ts.dl.CheckWatched(t.Context())
	if count() != 1 {
		t.Fatalf("requested again: %d", count())
	}
	// A volume that appears in a later refresh (the total grows) is new too, a different series is untouched.
	if _, err := ts.db.Exec(`UPDATE series SET total_volumes = 8 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	ts.dl.SeriesRefreshed(t.Context(), 1)
	if count() != 2 {
		t.Fatalf("requests after the total grew: %d", count())
	}
	var n int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM requests WHERE series_id = 1 AND volume = 8 AND status = 'approved'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("volume 8: %d %v", n, err)
	}
	// Not watched any more: nothing happens.
	librarian.mustDo("PUT", "/api/v1/series/1/watch", `{"on":false}`, http.StatusOK)
	if _, err := ts.db.Exec(`UPDATE series SET total_volumes = 9 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	ts.dl.CheckWatched(t.Context())
	if count() != 2 {
		t.Fatalf("requests of an unwatched series: %d", count())
	}
}

func TestWatcherWithoutVolumeInfoSetsBaselineFirst(t *testing.T) {
	ts, _, librarian, _, _ := volumesFixture(t)
	if _, err := ts.db.Exec(`UPDATE series SET total_volumes = NULL, volumes_checked_at = NULL WHERE id = 1;
		DELETE FROM series_known_volumes`); err != nil {
		t.Fatal(err)
	}
	librarian.mustDo("PUT", "/api/v1/series/1/watch", `{"on":true}`, http.StatusOK)
	ts.dl.CheckWatched(t.Context())
	// The metadata arrives later: what it lists as released is the starting point, not "new".
	if _, err := ts.db.Exec(`UPDATE series SET total_volumes = 6, volumes_checked_at = datetime('now') WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	ts.dl.SeriesRefreshed(t.Context(), 1)
	var n int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM requests`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("requests: %d %v", n, err)
	}
	var b float64
	if err := ts.db.QueryRow(`SELECT baseline FROM series_watch WHERE series_id = 1`).Scan(&b); err != nil || b != 6 {
		t.Fatalf("baseline: %v %v", b, err)
	}
	if _, err := ts.db.Exec(`UPDATE series SET total_volumes = 7 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	ts.dl.SeriesRefreshed(t.Context(), 1)
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM requests WHERE volume = 7`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("volume 7: %d %v", n, err)
	}
}

func TestVolumesStatusFinishedFlags(t *testing.T) {
	ts, admin, _, _, _ := volumesFixture(t)
	exec := func(q string) {
		t.Helper()
		if _, err := ts.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// Unknown status: not finished, gaps and an announced volume: not complete.
	if v := volumes(t, admin, 1, http.StatusOK); v.Finished || v.Complete || !v.CanWatch {
		t.Fatalf("unknown status: %+v", v)
	}
	// Finished with gaps: finished, not complete, the switch stays possible for staff.
	exec(`UPDATE series SET status = 'ended' WHERE id = 1`)
	if v := volumes(t, admin, 1, http.StatusOK); !v.Finished || v.Complete || !v.CanWatch {
		t.Fatalf("finished with gaps: %+v", v)
	}
	// Finished and every volume owned: complete, no switch.
	exec(`DELETE FROM series_known_volumes WHERE number = 7`)
	exec(`INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES
		(20, 1, 1, '/lib/manga/b3.cbz', 'cbz', 'v3', 3, 1), (21, 1, 1, '/lib/manga/b5.cbz', 'cbz', 'v5', 5, 1), (22, 1, 1, '/lib/manga/b6.cbz', 'cbz', 'v6', 6, 1)`)
	if v := volumes(t, admin, 1, http.StatusOK); !v.Finished || !v.Complete || v.CanWatch || len(v.Missing) != 0 {
		t.Fatalf("finished and complete: %+v", v)
	}
	// Complete but status unknown: still a normal series.
	exec(`UPDATE series SET status = NULL WHERE id = 1`)
	if v := volumes(t, admin, 1, http.StatusOK); v.Finished || !v.Complete || !v.CanWatch {
		t.Fatalf("complete, unknown status: %+v", v)
	}
}

func TestWatchEndsForFinishedCompleteSeries(t *testing.T) {
	ts, _, librarian, _, _ := volumesFixture(t)
	watched := func() int {
		var n int
		if err := ts.db.QueryRow(`SELECT COUNT(*) FROM series_watch`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	exec := func(q string) {
		t.Helper()
		if _, err := ts.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	librarian.mustDo("PUT", "/api/v1/series/1/watch", `{"on":true}`, http.StatusOK)
	// Finished, but volumes are still missing: the watch stays.
	exec(`UPDATE series SET status = 'ended' WHERE id = 1`)
	ts.dl.CheckWatched(t.Context())
	if watched() != 1 {
		t.Fatal("watch dropped although volumes are missing")
	}
	// Complete, status unknown: the watch stays.
	exec(`DELETE FROM series_known_volumes WHERE number = 7`)
	exec(`INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES
		(20, 1, 1, '/lib/manga/b3.cbz', 'cbz', 'v3', 3, 1), (21, 1, 1, '/lib/manga/b5.cbz', 'cbz', 'v5', 5, 1), (22, 1, 1, '/lib/manga/b6.cbz', 'cbz', 'v6', 6, 1)`)
	exec(`UPDATE series SET status = NULL WHERE id = 1`)
	ts.dl.SeriesRefreshed(t.Context(), 1)
	if watched() != 1 {
		t.Fatal("watch dropped for an unknown status")
	}
	// Finished and complete: the refresh hook switches the watch off.
	exec(`UPDATE series SET status = 'ended' WHERE id = 1`)
	ts.dl.SeriesRefreshed(t.Context(), 1)
	if watched() != 0 {
		t.Fatal("watch of a finished, complete series stays")
	}
}

func TestExtraVolumes(t *testing.T) {
	ts, admin, librarian, _, reader := volumesFixture(t)
	exec := func(q string) {
		t.Helper()
		if _, err := ts.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// 0.5 is always an extra; 8 and the announced 7 beyond the total of a finished series are too.
	exec(`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (1, 0.5, '2001-01-01', 'fake', 'Prequel'), (1, 8, '2016-07-31', 'fake', 'Extra')`)
	exec(`UPDATE series SET status = 'ended' WHERE id = 1`)
	v := volumes(t, reader, 1, http.StatusOK)
	if fmt.Sprint(v.Missing) != "[3 5 6]" || len(v.Announced) != 0 || len(v.Extras) != 3 || v.Extras[0].Number != 0.5 || v.Extras[1].Number != 7 || v.Extras[2].Number != 8 {
		t.Fatalf("status with extras: %+v", v)
	}
	// Titles of the known volumes come with the extras.
	if v.Extras[0].Title != "Prequel" || v.Extras[1].Title != "Die Eklipse" || v.Extras[2].Title != "Extra" {
		t.Fatalf("extra titles: %+v", v.Extras)
	}
	// Requesting all gaps leaves the extras alone, naming one asks for it.
	type resp struct {
		Created []reqItem `json:"created"`
		Skipped []float64 `json:"skipped"`
	}
	r := decodeJSON[resp](t, librarian.mustDo("POST", "/api/v1/series/1/request-missing", "", http.StatusCreated))
	if len(r.Created) != 3 {
		t.Fatalf("all gaps: %+v", r)
	}
	r = decodeJSON[resp](t, librarian.mustDo("POST", "/api/v1/series/1/request-missing", `{"numbers":[8]}`, http.StatusCreated))
	if len(r.Created) != 1 || *r.Created[0].Volume != 8 {
		t.Fatalf("an extra by number: %+v", r)
	}
	// The watcher never requests extras, however recent they are.
	librarian.mustDo("PUT", "/api/v1/series/1/watch", `{"on":true}`, http.StatusOK)
	exec(`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (1, 6.5, '2026-01-01', 'fake', ''), (1, 9, '2026-01-01', 'fake', '')`)
	var before int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM requests`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	ts.dl.CheckWatched(t.Context())
	ts.dl.SeriesRefreshed(t.Context(), 1)
	var after int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM requests`).Scan(&after); err != nil || after != before {
		t.Fatalf("watcher requested an extra: %d -> %d %v", before, after, err)
	}

	// Marking as complete: staff only, empties every list and ends the watch.
	reader.mustDo("PUT", "/api/v1/series/1/complete", `{"on":true}`, http.StatusForbidden)
	librarian.mustDo("PUT", "/api/v1/series/1/complete", `{}`, http.StatusBadRequest)
	librarian.mustDo("PUT", "/api/v1/series/99/complete", `{"on":true}`, http.StatusNotFound)
	librarian.mustDo("PUT", "/api/v1/series/1/complete", `{"on":true}`, http.StatusOK)
	v = volumes(t, admin, 1, http.StatusOK)
	if !v.MarkedComplete || !v.Complete || v.CanWatch || v.Watched || len(v.Missing) != 0 || len(v.Announced) != 0 || len(v.Extras) != 0 {
		t.Fatalf("marked complete: %+v", v)
	}
	var watches int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM series_watch`).Scan(&watches); err != nil || watches != 0 {
		t.Fatalf("watch of a complete series: %d %v", watches, err)
	}
	librarian.mustDo("PUT", "/api/v1/series/1/watch", `{"on":true}`, http.StatusConflict)
	if r := decodeJSON[resp](t, admin.mustDo("POST", "/api/v1/series/1/request-missing", "", http.StatusOK)); len(r.Created) != 0 {
		t.Fatalf("request-missing of a complete series: %+v", r)
	}
	// Taking the mark away restores the lists.
	admin.mustDo("PUT", "/api/v1/series/1/complete", `{"on":false}`, http.StatusOK)
	v = volumes(t, admin, 1, http.StatusOK)
	if v.MarkedComplete || len(v.Extras) == 0 {
		t.Fatalf("unmarked: %+v", v)
	}
}
