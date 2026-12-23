package metadata_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
)

type env struct {
	t    *testing.T
	db   *sql.DB
	dir  string
	svc  *metadata.Service
	box  *secrets.Box
	now  atomic.Int64 // unix seconds of the queue's clock
	stop context.CancelFunc
}

func newEnv(t *testing.T) *env {
	t.Helper()
	conn, dir := openDB(t)
	box, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, db: conn, dir: dir, box: box}
	e.now.Store(time.Now().Unix())
	e.svc = metadata.NewService(conn, dir, box)
	e.svc.PollInterval = 10 * time.Millisecond
	e.svc.MaintenanceInterval = 20 * time.Millisecond
	e.svc.Workers = 3
	e.svc.Queue.Now = func() time.Time { return time.Unix(e.now.Load(), 0) }
	exec(t, conn, `INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'Manga', '/m', 'manga'), (2, 'Books', '/b', 'book')`)
	return e
}

// enable registers the provider and switches it on.
func (e *env) enable(f *metadatatest.Fake) {
	e.t.Helper()
	e.svc.Registry.Register(f.Factory())
	on := true
	if err := e.svc.Registry.Update(context.Background(), f.ID, metadata.ConfigUpdate{Enabled: &on}); err != nil {
		e.t.Fatal(err)
	}
}

// start runs the workers until the test ends.
func (e *env) start() {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	e.stop = cancel
	e.svc.Start(ctx)
	e.t.Cleanup(func() { cancel(); e.svc.Wait() })
}

// idle waits until no job is queued or running (failed ones do not count).
func (e *env) idle() {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		c, err := e.svc.Queue.Counts(context.Background())
		if err != nil {
			e.t.Fatal(err)
		}
		if c.Queued+c.Running == 0 && c.Delayed == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatal("jobs did not finish")
}

func (e *env) str(q string, args ...any) string {
	e.t.Helper()
	var s sql.NullString
	if err := e.db.QueryRow(q, args...).Scan(&s); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
	return s.String
}

// series adds a series with the year of berserk(): an automatic match needs more than the title to
// go on (see Decide), and the fixtures' providers say 1989.
func (e *env) series(id int64, title string, lib int) {
	exec(e.t, e.db, `INSERT INTO series (id, library_id, title, sort_title, year) VALUES (?, ?, ?, ?, 1989)`, id, lib, title, title)
}

func berserk() metadata.SeriesMetadata {
	return metadata.SeriesMetadata{
		Common: metadata.Common{
			ExternalID: "30002", Title: "Berserk (AniList)", OriginalTitle: "ベルセルク", AltTitles: []string{"Berserk of Gluttony?"},
			Summary: "Guts, a lone mercenary.", Publisher: "Hakusensha", Year: 1989, Language: "ja",
			Genres: []string{"Action", "Fantasy"}, Tags: []string{"Dark Fantasy"}, AgeRating: "18",
			Authors:     []metadata.Person{{Name: "Kentaro Miura", Role: "writer"}, {Name: "Kentaro Miura", Role: "artist"}},
			ExternalIDs: map[string]string{"mal": "2"},
		},
		Status: "ongoing", TotalVolumes: 41,
	}
}

func TestEndToEndAutoMatch(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `UPDATE series SET publisher = 'My Publisher', summary = NULL WHERE id = 1`)
	exec(t, e.db, `INSERT INTO series_locked_fields VALUES (1, 'status')`) // as written by <lockedfield> in series.nfo

	p := metadatatest.New("anilist").AddSeries(berserk())
	e.enable(p)
	e.start()
	if _, err := e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1}); err != nil {
		t.Fatal(err)
	}
	e.idle()

	if got := e.str(`SELECT title FROM series WHERE id = 1`); got != "Berserk" {
		t.Errorf("the title from the folder was replaced: %q", got)
	}
	if got := e.str(`SELECT summary FROM series WHERE id = 1`); got != "Guts, a lone mercenary." {
		t.Errorf("summary: %q", got)
	}
	if got := e.str(`SELECT publisher FROM series WHERE id = 1`); got != "My Publisher" {
		t.Errorf("a local value was overwritten: %q", got)
	}
	if got := e.str(`SELECT COALESCE(status, 'unset') FROM series WHERE id = 1`); got != "unset" {
		t.Errorf("locked field was written: %q", got)
	}
	for q, want := range map[string]string{
		`SELECT original_title FROM series WHERE id = 1`:                                                             "ベルセルク",
		`SELECT total_volumes FROM series WHERE id = 1`:                                                              "41",
		`SELECT group_concat(value) FROM (SELECT value FROM series_tags WHERE kind = 'genre' ORDER BY value)`:        "Action,Fantasy",
		`SELECT value FROM series_tags WHERE kind = 'tag'`:                                                           "Dark Fantasy",
		`SELECT group_concat(a.name || ':' || sa.role) FROM series_authors sa JOIN authors a ON a.id = sa.author_id`: "Kentaro Miura:writer,Kentaro Miura:artist",
		`SELECT a.name FROM series s JOIN authors a ON a.id = s.author_id WHERE s.id = 1`:                            "Kentaro Miura",
		`SELECT value FROM series_provider_ids WHERE provider = 'anilist'`:                                           "30002",
		`SELECT value FROM series_provider_ids WHERE provider = 'mal'`:                                               "2",
		`SELECT status FROM metadata_matches WHERE provider = 'anilist'`:                                             "auto",
		`SELECT external_id FROM metadata_matches WHERE provider = 'anilist'`:                                        "30002",
		`SELECT provider FROM metadata_field_sources WHERE field = 'summary'`:                                        "anilist",
		`SELECT metadata_refreshed_at IS NOT NULL FROM series WHERE id = 1`:                                          "1",
	} {
		if got := e.str(q); got != want {
			t.Errorf("%s\n got %q, want %q", q, got, want)
		}
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_field_sources WHERE field IN ('title', 'publisher', 'status')`); n != 0 {
		t.Errorf("%d fields attributed to a provider that it did not write", n)
	}

	// A refresh uses the pinned ID: no second search, and the cache is not needed for that.
	searches := p.Calls("SearchSeries")
	if err := e.svc.Refresh(context.Background(), metadata.Target{Type: metadata.TargetSeries, ID: 1}); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if p.Calls("SearchSeries") != searches || p.Calls("GetSeries") < 2 {
		t.Errorf("refresh searched again: search %d, get %d", p.Calls("SearchSeries"), p.Calls("GetSeries"))
	}
}

func TestPinnedIDSkipsSearch(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Some folder name", 1)
	exec(t, e.db, `INSERT INTO series_provider_ids VALUES (1, 'anilist', '30002')`) // from <uniqueid> in series.nfo
	p := metadatatest.New("anilist").AddSeries(berserk())
	e.enable(p)
	e.start()
	e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1})
	e.idle()
	if p.Calls("SearchSeries") != 0 || p.Calls("GetSeries") != 1 {
		t.Errorf("search %d, get %d", p.Calls("SearchSeries"), p.Calls("GetSeries"))
	}
	if got := e.str(`SELECT status FROM metadata_matches`); got != "confirmed" {
		t.Errorf("status %q", got)
	}
	if got := e.str(`SELECT summary FROM series WHERE id = 1`); got == "" {
		t.Error("metadata not applied")
	}
}

func TestPendingReviewAndConfirm(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Naruto", 1)
	p := metadatatest.New("anilist")
	p.AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "a", Title: "Naruto", Year: 1999, Summary: "Original series"}})
	p.AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "b", Title: "Naruto", Year: 1999, Summary: "Other edition"}})
	e.enable(p)
	e.start()
	ctx := context.Background()
	target := metadata.Target{Type: metadata.TargetSeries, ID: 1}
	e.svc.Queue.Enqueue(ctx, metadata.JobMatch, 0, false, target)
	e.idle()

	if got := e.str(`SELECT status FROM metadata_matches`); got != "pending" {
		t.Fatalf("status %q", got)
	}
	if got := e.str(`SELECT COALESCE(summary, '') FROM series WHERE id = 1`); got != "" {
		t.Errorf("applied without a decision: %q", got)
	}
	// Nothing is searched again for pending entries by a plain match job.
	searches := p.Calls("SearchSeries")
	e.svc.Queue.Enqueue(ctx, metadata.JobMatch, 0, false, target)
	e.idle()
	if p.Calls("SearchSeries") != searches {
		t.Error("pending match searched again")
	}

	// The review list is a query on the partial index.
	rows, err := e.db.Query(`EXPLAIN QUERY PLAN SELECT target_id FROM metadata_matches WHERE library_id = 1 AND status = 'pending' ORDER BY target_type, target_id, provider`)
	if err != nil {
		t.Fatal(err)
	}
	var plan string
	for rows.Next() {
		var a, b, c int
		var d string
		rows.Scan(&a, &b, &c, &d)
		plan += d
	}
	rows.Close()
	if !strings.Contains(plan, "idx_metadata_matches_review") {
		t.Errorf("review query plan: %s", plan)
	}

	ms, err := e.svc.Matches(ctx, target)
	if err != nil || len(ms) != 1 || len(ms[0].Candidates) != 2 {
		t.Fatalf("matches %+v %v", ms, err)
	}
	for _, bad := range []struct{ action, id string }{{"confirm", "zzz"}, {"confirm", ""}, {"nonsense", "a"}} {
		var inv *metadata.InvalidError
		if _, err := e.svc.Resolve(ctx, target, "anilist", bad.action, bad.id); !errors.As(err, &inv) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if _, err := e.svc.Resolve(ctx, target, "nope", "confirm", "a"); err == nil {
		t.Error("unknown provider accepted")
	}
	m, err := e.svc.Resolve(ctx, target, "anilist", "confirm", "b")
	if err != nil || m.Status != "confirmed" || m.ExternalID != "b" {
		t.Fatalf("%+v %v", m, err)
	}
	e.idle()
	if got := e.str(`SELECT summary FROM series WHERE id = 1`); got != "Other edition" {
		t.Errorf("summary %q", got)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_matches WHERE status = 'pending'`); n != 0 {
		t.Errorf("%d pending", n)
	}
	if got := e.str(`SELECT value FROM series_provider_ids WHERE provider = 'anilist'`); got != "b" {
		t.Errorf("provider id %q", got)
	}

	// Reject: no more automatic matching, and the pinned ID is forgotten.
	if m, err = e.svc.Resolve(ctx, target, "anilist", "reject", ""); err != nil || m.Status != "rejected" {
		t.Fatalf("%+v %v", m, err)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM series_provider_ids`); n != 0 {
		t.Errorf("provider id kept after reject")
	}
	searches = p.Calls("SearchSeries")
	e.svc.Refresh(ctx, target)
	e.idle()
	if p.Calls("SearchSeries") != searches {
		t.Error("rejected match searched again")
	}
	// Manual ID.
	if m, err = e.svc.Resolve(ctx, target, "anilist", "set", "a"); err != nil || m.Status != "confirmed" {
		t.Fatalf("%+v %v", m, err)
	}
	e.idle()
	if got := e.str(`SELECT external_id FROM metadata_matches`); got != "a" {
		t.Errorf("external id %q", got)
	}
}

func TestNoMatchBelowThreshold(t *testing.T) {
	e := newEnv(t)
	e.series(1, "My Obscure Self-Published Zine", 1)
	e.enable(metadatatest.New("anilist").AddSeries(berserk()))
	e.start()
	e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1})
	e.idle()
	if got := e.str(`SELECT status FROM metadata_matches`); got != "none" {
		t.Errorf("status %q", got)
	}
	if got := e.str(`SELECT metadata_refreshed_at IS NOT NULL FROM series`); got != "1" {
		t.Errorf("entry not marked as processed")
	}
}

func TestPriorityDecidesBetweenProviders(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	a := metadatatest.New("a").AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "1", Title: "Berserk", Year: 1989, Summary: "from a", Publisher: "Pub A"}})
	b := metadatatest.New("b").AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "9", Title: "Berserk", Year: 1989, Summary: "from b", Language: "en"}})
	e.enable(a)
	e.enable(b)
	ctx := context.Background()
	if err := e.svc.Registry.SetPriority(ctx, metadata.MediaManga, []string{"b", "a"}); err != nil {
		t.Fatal(err)
	}
	e.start()
	e.svc.Queue.Enqueue(ctx, metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1})
	e.idle()
	if got := e.str(`SELECT summary FROM series`); got != "from b" {
		t.Errorf("summary %q", got)
	}
	// Fields only a has are still filled in.
	if got := e.str(`SELECT publisher FROM series`); got != "Pub A" {
		t.Errorf("publisher %q", got)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_matches WHERE status = 'auto'`); n != 2 {
		t.Errorf("%d matches", n)
	}

	// Swapping the priority and refreshing replaces what b wrote.
	if err := e.svc.Registry.SetPriority(ctx, metadata.MediaManga, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	e.svc.Refresh(ctx, metadata.Target{Type: metadata.TargetSeries, ID: 1})
	e.idle()
	if got := e.str(`SELECT summary FROM series`); got != "from a" {
		t.Errorf("summary after priority change: %q", got)
	}
}

func TestRetryOnTemporaryError(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	p := metadatatest.New("anilist").AddSeries(berserk())
	p.SetErr(&metadata.HTTPError{Status: 503, URL: "https://example.invalid"})
	e.enable(p)
	e.start()
	e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1})

	deadline := time.Now().Add(5 * time.Second)
	for count(t, e.db, `SELECT COUNT(*) FROM metadata_jobs WHERE attempts = 1 AND state = 'queued'`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("job was not retried later")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := e.str(`SELECT last_error FROM metadata_jobs`); !strings.Contains(got, "503") {
		t.Errorf("last_error %q", got)
	}
	// The retry is not due yet.
	time.Sleep(50 * time.Millisecond)
	if p.Calls("SearchSeries") != 1 {
		t.Errorf("retried before the backoff passed: %d searches", p.Calls("SearchSeries"))
	}
	// The provider recovers, time passes.
	p.SetErr(nil)
	e.now.Add(3 * 3600)
	e.idle()
	if got := e.str(`SELECT status FROM metadata_matches`); got != "auto" {
		t.Errorf("status %q", got)
	}

	// A permanent error (bad credentials) parks the job at once. It is one only for a provider
	// that has credentials.
	key := "secret"
	if err := e.svc.Registry.Update(context.Background(), p.ID, metadata.ConfigUpdate{Credentials: &key}); err != nil {
		t.Fatal(err)
	}
	e.series(2, "Berserk", 1)
	p.SetErr(&metadata.HTTPError{Status: 401, URL: "https://example.invalid"})
	e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 2})
	deadline = time.Now().Add(5 * time.Second)
	for count(t, e.db, `SELECT COUNT(*) FROM metadata_jobs WHERE state = 'failed'`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("job did not fail")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A provider without credentials has none that could be rejected: 401 and 403 are a block, they must
// not pause the provider "until the admin fixes the credentials". With credentials they do.
func TestAuthErrorsPauseOnlyProvidersWithCredentials(t *testing.T) {
	for _, withKey := range []bool{false, true} {
		e := newEnv(t)
		e.series(1, "Berserk", 1)
		p := metadatatest.New("anilist").AddSeries(berserk())
		p.SetErr(&metadata.HTTPError{Status: 403, URL: "https://example.invalid"})
		e.enable(p)
		if withKey {
			key := "secret"
			if err := e.svc.Registry.Update(context.Background(), p.ID, metadata.ConfigUpdate{Credentials: &key}); err != nil {
				t.Fatal(err)
			}
		}
		e.start()
		e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1})
		deadline := time.Now().Add(5 * time.Second)
		for p.Calls("SearchSeries") == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)
		act, err := e.svc.Registry.Active(context.Background(), metadata.MediaManga)
		if err != nil {
			t.Fatal(err)
		}
		if paused := len(act) == 0; paused != withKey {
			t.Errorf("credentials %v: provider paused = %v", withKey, paused)
		}
		if failed := count(t, e.db, `SELECT COUNT(*) FROM metadata_jobs WHERE state = 'failed'`); (failed == 1) != withKey {
			t.Errorf("credentials %v: %d failed jobs", withKey, failed)
		}
	}
}

func TestShutdownReleasesRunningJob(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	started := make(chan struct{})
	p := metadatatest.New("slow")
	p.SearchSeriesFn = func(ctx context.Context, q metadata.Query) ([]metadata.Candidate, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	e.enable(p)
	e.start()
	e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1})
	<-started
	e.stop()
	done := make(chan struct{})
	go func() { e.svc.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("workers did not stop")
	}
	var state string
	var attempts int
	e.db.QueryRow(`SELECT state, attempts FROM metadata_jobs`).Scan(&state, &attempts)
	if state != "queued" || attempts != 0 {
		t.Errorf("job after shutdown: %s, %d attempts", state, attempts)
	}
}

func TestAfterScanQueuesOnlyWithProviders(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	e.series(2, "Done", 1)
	exec(t, e.db, `UPDATE series SET metadata_refreshed_at = datetime('now') WHERE id = 2`)
	ctx := context.Background()

	e.svc.AfterScan(ctx, 1)
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_jobs`); n != 0 {
		t.Fatalf("%d jobs without any provider", n)
	}
	e.svc.Registry.Register(metadatatest.New("anilist").Factory()) // registered but not enabled
	e.svc.AfterScan(ctx, 1)
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_jobs`); n != 0 {
		t.Fatalf("%d jobs with a disabled provider", n)
	}
	on := true
	e.svc.Registry.Update(ctx, "anilist", metadata.ConfigUpdate{Enabled: &on})
	e.svc.AfterScan(ctx, 1)
	e.svc.AfterScan(ctx, 1) // a second scan does not queue twice
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_jobs WHERE target_type = 'series' AND target_id = 1`); n != 1 {
		t.Fatalf("%d jobs", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_jobs`); n != 1 {
		t.Fatalf("%d jobs: processed series were queued again", n)
	}
	// The other library has the same providers but its entries are books.
	e.svc.AfterScan(ctx, 2)
}

func TestPeriodicRefreshOfStaleEntries(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	e.series(2, "Fresh", 1)
	exec(t, e.db, `UPDATE series SET metadata_refreshed_at = datetime('now', '-30 days') WHERE id = 1`)
	exec(t, e.db, `UPDATE series SET metadata_refreshed_at = datetime('now', '-1 hours') WHERE id = 2`)
	p := metadatatest.New("anilist").AddSeries(berserk())
	e.enable(p)
	e.svc.RefreshInterval = 7 * 24 * time.Hour
	e.start()
	deadline := time.Now().Add(5 * time.Second)
	for count(t, e.db, `SELECT COUNT(*) FROM metadata_matches WHERE target_id = 1`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("stale series was not refreshed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.idle()
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_matches WHERE target_id = 2`); n != 0 {
		t.Error("a fresh series was refreshed")
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM series WHERE metadata_refreshed_at > datetime('now', '-1 minutes')`); n != 1 {
		t.Errorf("refreshed_at not updated")
	}
}

func TestCoversAndVolumes(t *testing.T) {
	var img bytes.Buffer
	src := image.NewRGBA(image.Rect(0, 0, 40, 60))
	for x := range 40 {
		for y := range 60 {
			src.Set(x, y, color.RGBA{200, 30, 30, 255})
		}
	}
	png.Encode(&img, src)
	var coverHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		coverHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write(img.Bytes())
	}))
	defer srv.Close()

	e := newEnv(t)
	e.svc.AllowPrivateHosts = true // the stub servers listen on loopback
	e.series(1, "Berserk", 1)
	exec(t, e.db, `INSERT INTO books (id, series_id, library_id, path, format, title, number, size_bytes, has_cover) VALUES
		(1, 1, 1, '/m/1', 'cbz', 'Berserk v01', 1, 1, 0),
		(2, 1, 1, '/m/2', 'cbz', 'Berserk v02', 2, 1, 1),
		(3, 1, 1, '/m/3', 'cbz', 'Berserk v03', 3, 1, 0)`)
	exec(t, e.db, `UPDATE books SET isbn = '9783551761088' WHERE id = 3`) // from the file
	md := berserk()
	md.Volumes = []metadata.VolumeMetadata{
		{Number: 1, ISBN: "978-3-551-76100-2", ReleaseDate: "1990-01-10", CoverURL: srv.URL + "/v1.png"},
		{Number: 2, ISBN: "9783551761019", CoverURL: srv.URL + "/v2.png"},
		{Number: 3, ISBN: "9783551761025", CoverURL: srv.URL + "/v3.png"},
	}
	p := metadatatest.New("anilist").AddSeries(md)
	e.enable(p)
	e.start()
	e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1})
	e.idle()

	// Volume 1 gets cover, ISBN (normalized) and date; volume 2 keeps its own cover; volume 3 keeps its file ISBN.
	if got := e.str(`SELECT isbn FROM books WHERE id = 1`); got != "9783551761002" {
		t.Errorf("isbn of volume 1: %q", got)
	}
	if got := e.str(`SELECT release_date FROM books WHERE id = 1`); got != "1990-01-10" {
		t.Errorf("release date: %q", got)
	}
	if got := e.str(`SELECT year FROM books WHERE id = 1`); got != "1990" {
		t.Errorf("year: %q", got)
	}
	if got := e.str(`SELECT isbn FROM books WHERE id = 3`); got != "9783551761088" {
		t.Errorf("the ISBN from the file was replaced: %q", got)
	}
	if got := e.str(`SELECT isbn FROM books WHERE id = 2`); got != "9783551761019" {
		t.Errorf("isbn of volume 2: %q", got)
	}
	for _, id := range []int64{1, 3} {
		if _, err := os.Stat(library.BookCoverPath(e.dir, id)); err != nil {
			t.Errorf("cover of volume %d: %v", id, err)
		}
	}
	if _, err := os.Stat(library.BookCoverPath(e.dir, 2)); err == nil {
		t.Error("the cover of volume 2 comes from the file and must not be replaced")
	}
	if got := e.str(`SELECT has_cover FROM books WHERE id = 1`); got != "1" {
		t.Errorf("has_cover %q", got)
	}
	// The series has no cover of its own but its volumes have: no extra series cover.
	if _, err := os.Stat(library.SeriesCoverPath(e.dir, 1)); err == nil {
		t.Error("series cover downloaded although volumes have covers")
	}
	hits := coverHits.Load()
	if hits != 2 {
		t.Errorf("%d cover downloads, want 2", hits)
	}
	// A refresh does not download again: the URL is unchanged.
	e.svc.Refresh(context.Background(), metadata.Target{Type: metadata.TargetSeries, ID: 1})
	e.idle()
	if coverHits.Load() != hits {
		t.Errorf("refresh downloaded covers again")
	}
	// Provider data is written inside the data folder only: no stray files.
	var stray []string
	filepath.WalkDir(e.dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasPrefix(d.Name(), ".tmp-") {
			stray = append(stray, p)
		}
		return nil
	})
	if len(stray) > 0 {
		t.Errorf("temp files left: %v", stray)
	}
}

func TestStandaloneBookWithISBNAndSeriesCover(t *testing.T) {
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 10, 10)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(img.Bytes()) }))
	defer srv.Close()

	e := newEnv(t)
	e.svc.AllowPrivateHosts = true // the stub servers listen on loopback
	exec(t, e.db, `INSERT INTO books (id, library_id, path, format, title, size_bytes, isbn, year, page_count, page_count_source) VALUES
		(1, 2, '/b/1.epub', 'epub', 'Working title', 1, '3-16-148410-X', 2001, 111, 'estimate')`)
	e.series(1, "Cover Series", 2) // a series without any volume cover
	p := metadatatest.New("ol").AddBook(metadata.BookMetadata{
		Common: metadata.Common{ExternalID: "OL1", Title: "The Real Title", Summary: "A book.", Publisher: "Pub",
			Authors: []metadata.Person{{Name: "Jane Doe"}}, CoverURLs: []string{srv.URL + "/c.png"}},
		ISBN: "9783161484100", PageCount: 321,
	})
	// ISBN lookup is certain even if the title is completely different.
	p.Caps.SeriesSearch = false
	e.svc.Registry.Register(p.Factory())
	on := true
	e.svc.Registry.Update(context.Background(), "ol", metadata.ConfigUpdate{Enabled: &on})
	e.start()
	e.svc.AfterScan(context.Background(), 2)
	e.idle()
	for q, want := range map[string]string{
		`SELECT title FROM books WHERE id = 1`:                                     "Working title",
		`SELECT summary FROM books WHERE id = 1`:                                   "A book.",
		`SELECT page_count FROM books WHERE id = 1`:                                "111", // from the file, not the provider
		`SELECT publisher FROM books WHERE id = 1`:                                 "Pub",
		`SELECT year FROM books WHERE id = 1`:                                      "2001",
		`SELECT has_cover FROM books WHERE id = 1`:                                 "1",
		`SELECT status FROM metadata_matches WHERE target_type = 'book'`:           "auto",
		`SELECT value FROM book_provider_ids WHERE provider='ol'`:                  "OL1",
		`SELECT a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id`: "Jane Doe",
	} {
		if got := e.str(q); got != want {
			t.Errorf("%s\n got %q, want %q", q, got, want)
		}
	}
	if _, err := os.Stat(library.BookCoverPath(e.dir, 1)); err != nil {
		t.Error(err)
	}
	// The ISBN of the file was not valid-checked away: it stays as the file said.
	if got := e.str(`SELECT isbn FROM books WHERE id = 1`); got != "3-16-148410-X" {
		t.Errorf("isbn %q", got)
	}
	// The provider has no series search of its own; the series is matched through its book search.
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_matches WHERE target_type = 'series'`); n != 1 {
		t.Errorf("%d series matches", n)
	}
}

func TestSeriesCoverFromProviderWhenNothingElse(t *testing.T) {
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 10, 10)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(img.Bytes()) }))
	defer srv.Close()
	e := newEnv(t)
	e.svc.AllowPrivateHosts = true // the stub servers listen on loopback
	e.series(1, "Berserk", 1)
	md := berserk()
	md.CoverURLs = []string{srv.URL + "/series.png"}
	e.enable(metadatatest.New("anilist").AddSeries(md))
	e.start()
	e.svc.AfterScan(context.Background(), 1)
	e.idle()
	if _, err := os.Stat(library.SeriesCoverPath(e.dir, 1)); err != nil {
		t.Fatal(err)
	}
	if got := e.str(`SELECT cover_url FROM series WHERE id = 1`); got != srv.URL+"/series.png" {
		t.Errorf("cover_url %q", got)
	}
}

func TestSeriesBannerFromProvider(t *testing.T) {
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 40, 10)))
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.Write(img.Bytes()) }))
	defer srv.Close()
	e := newEnv(t)
	e.svc.AllowPrivateHosts = true // the stub servers listen on loopback
	e.series(1, "Berserk", 1)
	md := berserk()
	md.BannerURL = srv.URL + "/banner.png"
	e.enable(metadatatest.New("anilist").AddSeries(md))
	e.start()
	e.svc.AfterScan(context.Background(), 1)
	e.idle()
	if _, err := os.Stat(library.SeriesBannerPath(e.dir, 1)); err != nil {
		t.Fatal(err)
	}
	if got := e.str(`SELECT banner_source || ' ' || banner_url FROM series WHERE id = 1`); got != "anilist "+srv.URL+"/banner.png" {
		t.Errorf("banner columns %q", got)
	}
	if got := e.str(`SELECT banner_version > 0 FROM series WHERE id = 1`); got != "1" {
		t.Errorf("banner_version not set")
	}
	if hits.Load() != 1 {
		t.Errorf("banner downloaded %d times", hits.Load())
	}
}

// A picture URL from a provider response that points at a private address is not downloaded (SSRF guard).
func TestBackgroundPicturesRefusePrivateAddresses(t *testing.T) {
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 40, 10)))
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.Write(img.Bytes()) }))
	defer srv.Close()
	e := newEnv(t) // AllowPrivateHosts stays false
	e.series(1, "Berserk", 1)
	md := berserk()
	md.BannerURL = srv.URL + "/banner.png"
	md.CoverURLs = []string{srv.URL + "/cover.png"}
	e.enable(metadatatest.New("anilist").AddSeries(md))
	e.start()
	e.svc.AfterScan(context.Background(), 1)
	e.idle()
	if hits.Load() != 0 {
		t.Errorf("private host contacted %d times", hits.Load())
	}
	if _, err := os.Stat(library.SeriesBannerPath(e.dir, 1)); err == nil {
		t.Error("banner stored from a private address")
	}
	if _, err := os.Stat(library.SeriesCoverPath(e.dir, 1)); err == nil {
		t.Error("cover stored from a private address")
	}
}

// Kitsu (a banner finder) fills in when the matched provider has no picture, replaces a generated one, and never touches
// an upload or a picture file.
func TestSeriesBannerFromBannerFinder(t *testing.T) {
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 40, 10)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(img.Bytes()) }))
	defer srv.Close()
	e := newEnv(t)
	e.svc.AllowPrivateHosts = true // the stub servers listen on loopback
	e.series(1, "Berserk", 1)
	e.series(2, "Berserk Two", 1)
	exec(t, e.db, `UPDATE series SET banner_source = 'generated', banner_url = 'gen:1:1:1', banner_version = 5 WHERE id = 1`)
	exec(t, e.db, `UPDATE series SET banner_source = 'upload', banner_version = 5 WHERE id = 2`)
	e.enable(metadatatest.New("anilist").AddSeries(berserk())) // no BannerURL
	var asked metadata.Query
	kitsu := metadatatest.New("kitsu")
	kitsu.Caps = metadata.Capabilities{Banner: true}
	kitsu.Media = []metadata.MediaType{metadata.MediaManga}
	kitsu.BannerFn = func(_ context.Context, q metadata.Query) (string, error) { asked = q; return srv.URL + "/k.png", nil }
	e.enable(kitsu)
	e.start()
	e.svc.AfterScan(context.Background(), 1)
	e.idle()
	if got := e.str(`SELECT banner_source || ' ' || banner_url FROM series WHERE id = 1`); got != "kitsu "+srv.URL+"/k.png" {
		t.Errorf("banner columns %q", got)
	}
	if got := e.str(`SELECT banner_source FROM series WHERE id = 2`); got != "upload" {
		t.Errorf("upload replaced: %q", got)
	}
	if !slices.Contains(asked.AltTitles, "Berserk of Gluttony?") {
		t.Errorf("alternative titles not offered: %+v", asked)
	}
}

func TestKnownVolumesAreStoredAndHookRuns(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	var hooked atomic.Int32
	e.svc.AfterSeriesRefresh = func(_ context.Context, id int64) {
		if id == 1 {
			hooked.Add(1)
		}
	}
	md := berserk()
	md.Volumes = []metadata.VolumeMetadata{
		{Number: 1, Title: "Berserk, Vol. 1"}, {Number: 41, Title: "Berserk, Vol. 41: The Hawk", ReleaseDate: "2999-05-01"}, {Number: 10.5, ReleaseDate: "2001-01-01"}, {Number: 0},
		{Number: 1, Title: "The Black Swordsman"}, {Number: 2, Title: "Berserk"},
	}
	e.enable(metadatatest.New("anilist").AddSeries(md))
	e.start()
	if _, err := e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1}); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if got := e.str(`SELECT group_concat(trim(trim(number, '0'), '.') || '@' || release_date, ' ') FROM (SELECT * FROM series_known_volumes ORDER BY number)`); got != "1@ 2@ 10.5@2001-01-01 41@2999-05-01" {
		t.Errorf("known volumes: %q", got)
	}
	// Boilerplate titles are dropped, the first meaningful title per number stays, the series name alone is none.
	if got := e.str(`SELECT group_concat(trim(trim(number, '0'), '.') || '=' || title, '|') FROM (SELECT * FROM series_known_volumes ORDER BY number)`); got != "1=The Black Swordsman|2=|10.5=|41=The Hawk" {
		t.Errorf("known volume titles: %q", got)
	}
	if got := e.str(`SELECT volumes_checked_at IS NOT NULL FROM series WHERE id = 1`); got != "1" {
		t.Errorf("volumes_checked_at: %q", got)
	}
	// The hook runs right after the job is marked complete, so idle() can return a moment before it.
	for deadline := time.Now().Add(2 * time.Second); hooked.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	if hooked.Load() != 1 {
		t.Errorf("hook ran %d times", hooked.Load())
	}
}

func TestPlotSummaryWinsUnlessSwitchedOff(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	blurb := metadatatest.New("a").AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "1", Title: "Berserk", Year: 1989,
		Summary: "SPIEGEL-Bestseller. Guts zieht mit seinem Schwert durch das Land und kämpft gegen Dämonen.", SummaryKind: metadata.SummaryBlurb}})
	plot := metadatatest.New("b").AddSeries(metadata.SeriesMetadata{Common: metadata.Common{ExternalID: "9", Title: "Berserk", Year: 1989,
		Summary: "Guts wird als Kind von Söldnern aufgezogen.", SummaryKind: metadata.SummaryPlot}})
	e.enable(blurb)
	e.enable(plot)
	ctx := context.Background()
	if err := e.svc.Registry.SetPriority(ctx, metadata.MediaManga, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if st, err := e.svc.Settings(ctx); err != nil || !st.PreferPlotSummaries {
		t.Fatalf("default must prefer plots: %+v %v", st, err)
	}
	e.start()
	e.svc.Queue.Enqueue(ctx, metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1})
	e.idle()
	if got := e.str(`SELECT summary FROM series`); got != "Guts wird als Kind von Söldnern aufgezogen." {
		t.Errorf("the plot summary wins over the blurb of the higher priority: %q", got)
	}
	if got := e.str(`SELECT provider FROM metadata_field_sources WHERE field = 'summary'`); got != "b" {
		t.Errorf("owner %q", got)
	}

	// Switched off, the priority decides again; the blurb is cleaned on its way in.
	if err := e.svc.SetSettings(ctx, metadata.Settings{PreferPlotSummaries: false}); err != nil {
		t.Fatal(err)
	}
	e.svc.Refresh(ctx, metadata.Target{Type: metadata.TargetSeries, ID: 1})
	e.idle()
	if got := e.str(`SELECT summary FROM series`); got != "Guts zieht mit seinem Schwert durch das Land und kämpft gegen Dämonen." {
		t.Errorf("summary with the setting off: %q", got)
	}
}

// A match taken by hand settles the entry: pending suggestions of other providers leave the review queue.
func TestResolveSetClearsOtherPending(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Naruto", 1)
	e.enable(metadatatest.New("anilist").AddSeries(berserk()))
	e.start()
	ctx := context.Background()
	target := metadata.Target{Type: metadata.TargetSeries, ID: 1}
	for _, p := range []string{"other", "third"} {
		if _, err := e.db.Exec(`INSERT INTO metadata_matches (target_type, target_id, provider, library_id, score, status, candidates)
			VALUES ('series', 1, ?, 1, 0.5, 'pending', '[{"provider":"x","external_id":"1","title":"T"}]')`, p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.Resolve(ctx, target, "anilist", metadata.ActionSet, "42"); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_matches WHERE status = 'pending'`); n != 0 {
		t.Errorf("%d pending matches left in the review queue", n)
	}
	if got := e.str(`SELECT status FROM metadata_matches WHERE provider = 'anilist'`); got != "confirmed" {
		t.Errorf("anilist %q", got)
	}
}

// Confirming a candidate settles the entry like a match by hand does.
func TestResolveConfirmClearsOtherPending(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Naruto", 1)
	e.enable(metadatatest.New("anilist").AddSeries(berserk()))
	e.start()
	ctx := context.Background()
	target := metadata.Target{Type: metadata.TargetSeries, ID: 1}
	exec(t, e.db, `INSERT INTO metadata_matches (target_type, target_id, provider, library_id, score, status, candidates)
		VALUES ('series', 1, 'anilist', 1, 0.5, 'pending', '[{"provider":"anilist","external_id":"7","title":"T","score":0.5}]'),
		       ('series', 1, 'other', 1, 0.5, 'pending', '[{"provider":"other","external_id":"1","title":"T"}]')`)
	if _, err := e.svc.Resolve(ctx, target, "anilist", metadata.ActionConfirm, "7"); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_matches WHERE status = 'pending'`); n != 0 {
		t.Errorf("%d pending matches left", n)
	}
}

// A reject without provider declines the pending suggestions of all providers; other actions need one.
func TestResolveRejectAllProviders(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Naruto", 1)
	e.enable(metadatatest.New("anilist").AddSeries(berserk()))
	e.start()
	ctx := context.Background()
	target := metadata.Target{Type: metadata.TargetSeries, ID: 1}
	for _, p := range []string{"anilist", "other"} {
		exec(t, e.db, `INSERT INTO metadata_matches (target_type, target_id, provider, library_id, score, status, candidates)
			VALUES ('series', 1, ?, 1, 0.5, 'pending', '[{"provider":"x","external_id":"1","title":"T"}]')`, p)
	}
	for _, a := range []string{metadata.ActionConfirm, metadata.ActionSet} {
		var inv *metadata.InvalidError
		if _, err := e.svc.Resolve(ctx, target, "", a, "1"); !errors.As(err, &inv) {
			t.Errorf("%s without provider: %v", a, err)
		}
	}
	if _, err := e.svc.Resolve(ctx, target, "", metadata.ActionReject, ""); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_matches WHERE status = 'rejected'`); n != 2 {
		t.Errorf("%d rejected", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM metadata_matches WHERE status = 'pending'`); n != 0 {
		t.Errorf("%d pending", n)
	}
}

func TestSeriesJobRenumbersBooksByTitle(t *testing.T) {
	e := newEnv(t)
	e.series(1, "Berserk", 1)
	exec(t, e.db, `INSERT INTO books (id, library_id, series_id, path, format, title, number, size_bytes) VALUES
		(1, 1, 1, '/m/1.cbz', 'cbz', 'Der schwarze Schwertkämpfer', 1, 1),
		(2, 1, 1, '/m/2.cbz', 'cbz', 'Die Goldene Epoche', 0.5, 1)`)
	md := berserk()
	md.Volumes = []metadata.VolumeMetadata{
		{Number: 1, Title: "Berserk 1: Der schwarze Schwertkämpfer"}, {Number: 2, Title: "Berserk 2: Die Goldene Epoche"},
	}
	e.enable(metadatatest.New("anilist").AddSeries(md))
	e.start()
	if _, err := e.svc.Queue.Enqueue(context.Background(), metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 1}); err != nil {
		t.Fatal(err)
	}
	e.idle()
	if got := e.str(`SELECT group_concat(number, ' ') FROM (SELECT number FROM books ORDER BY id)`); got != "1.0 2.0" {
		t.Errorf("numbers: %q", got)
	}
	if got := e.str(`SELECT kind FROM metadata_field_sources WHERE target_type = 'book' AND target_id = 2 AND field = 'number'`); got != "provider" {
		t.Errorf("number source: %q", got)
	}
}
