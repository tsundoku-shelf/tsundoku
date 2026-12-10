package metadata_test

import (
	"errors"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestQueueDedupeAndUpgrade(t *testing.T) {
	conn, _ := openDB(t)
	q := metadata.NewQueue(conn)
	ctx := t.Context()
	s1 := metadata.Target{Type: metadata.TargetSeries, ID: 1}
	b1 := metadata.Target{Type: metadata.TargetBook, ID: 1}

	if n, err := q.Enqueue(ctx, metadata.JobMatch, metadata.PriorityNew, false, s1, b1); err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	// The same series and the book with the same ID are different targets, but never queued twice.
	if _, err := q.Enqueue(ctx, metadata.JobMatch, metadata.PriorityStale, false, s1, s1, b1); err != nil {
		t.Fatal(err)
	}
	if n := count(t, conn, `SELECT COUNT(*) FROM metadata_jobs`); n != 2 {
		t.Fatalf("%d jobs", n)
	}
	// A request upgrades the queued job: refresh beats match, the higher priority wins.
	if _, err := q.Enqueue(ctx, metadata.JobRefresh, metadata.PriorityRequest, false, s1); err != nil {
		t.Fatal(err)
	}
	var kind string
	var prio int
	conn.QueryRow(`SELECT kind, priority FROM metadata_jobs WHERE target_type = 'series'`).Scan(&kind, &prio)
	if kind != "refresh" || prio != metadata.PriorityRequest {
		t.Errorf("kind %s priority %d", kind, prio)
	}
	// And a later background match does not downgrade it.
	q.Enqueue(ctx, metadata.JobMatch, metadata.PriorityStale, false, s1)
	conn.QueryRow(`SELECT kind, priority FROM metadata_jobs WHERE target_type = 'series'`).Scan(&kind, &prio)
	if kind != "refresh" || prio != metadata.PriorityRequest {
		t.Errorf("downgraded to %s/%d", kind, prio)
	}

	// The request goes first.
	j, err := q.Claim(ctx)
	if err != nil || j == nil || j.Target != s1 || j.Kind != metadata.JobRefresh {
		t.Fatalf("claimed %+v, %v", j, err)
	}
	// A running job is not touched by new requests.
	if n, _ := q.Enqueue(ctx, metadata.JobRefresh, metadata.PriorityRequest, true, s1); n != 0 {
		t.Errorf("running job changed (%d)", n)
	}
	j2, _ := q.Claim(ctx)
	if j2 == nil || j2.Target != b1 {
		t.Fatalf("second: %+v", j2)
	}
	if j3, _ := q.Claim(ctx); j3 != nil {
		t.Fatalf("queue should be empty: %+v", j3)
	}
	c, _ := q.Counts(ctx)
	if c.Running != 2 || c.Queued != 0 {
		t.Errorf("counts %+v", c)
	}
	q.Complete(ctx, j)
	q.Complete(ctx, j2)
	if n := count(t, conn, `SELECT COUNT(*) FROM metadata_jobs`); n != 0 {
		t.Errorf("%d jobs left", n)
	}
}

func TestQueueResumeAfterRestart(t *testing.T) {
	conn, _ := openDB(t)
	ctx := t.Context()
	q := metadata.NewQueue(conn)
	q.Enqueue(ctx, metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetSeries, ID: 7})
	if j, _ := q.Claim(ctx); j == nil {
		t.Fatal("no job")
	}
	// The server stops while the job runs; a new Queue on the same database picks it up again.
	q2 := metadata.NewQueue(conn)
	if j, _ := q2.Claim(ctx); j != nil {
		t.Fatal("a running job must not be claimed twice")
	}
	if n, err := q2.ResetRunning(ctx); err != nil || n != 1 {
		t.Fatalf("reset %d %v", n, err)
	}
	j, _ := q2.Claim(ctx)
	if j == nil || j.Target.ID != 7 || j.Attempts != 0 {
		t.Fatalf("resumed job: %+v", j)
	}
}

func TestQueueRetryAndFailure(t *testing.T) {
	conn, _ := openDB(t)
	ctx := t.Context()
	now := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	q := metadata.NewQueue(conn)
	q.Now = func() time.Time { return now }
	q.MaxAttempts = 3
	target := metadata.Target{Type: metadata.TargetSeries, ID: 1}
	q.Enqueue(ctx, metadata.JobMatch, 0, false, target)

	for attempt := 1; attempt <= 2; attempt++ {
		j, _ := q.Claim(ctx)
		if j == nil || j.Attempts != attempt-1 {
			t.Fatalf("attempt %d: %+v", attempt, j)
		}
		if err := q.Fail(ctx, j, errors.New("temporary"), time.Minute, false); err != nil {
			t.Fatal(err)
		}
		// Not due until the delay has passed.
		if j, _ := q.Claim(ctx); j != nil {
			t.Fatalf("claimed before not_before")
		}
		if c, _ := q.Counts(ctx); c.Delayed != 1 {
			t.Errorf("counts %+v", c)
		}
		now = now.Add(time.Minute)
	}
	j, _ := q.Claim(ctx)
	if j == nil || j.Attempts != 2 {
		t.Fatalf("third attempt: %+v", j)
	}
	q.Fail(ctx, j, errors.New("still broken"), time.Minute, false)
	if c, _ := q.Counts(ctx); c.Failed != 1 || c.Queued != 0 {
		t.Fatalf("after max attempts: %+v", c)
	}
	var lastErr string
	conn.QueryRow(`SELECT last_error FROM metadata_jobs`).Scan(&lastErr)
	if lastErr != "still broken" {
		t.Errorf("last_error %q", lastErr)
	}

	// Background enqueues leave failed jobs alone; a request revives them.
	if n, _ := q.Enqueue(ctx, metadata.JobMatch, 0, false, target); n != 0 {
		t.Errorf("background enqueue revived a failed job")
	}
	if n, _ := q.Enqueue(ctx, metadata.JobRefresh, metadata.PriorityRequest, true, target); n != 1 {
		t.Errorf("request did not revive the failed job")
	}
	j, _ = q.Claim(ctx)
	if j == nil || j.Attempts != 0 {
		t.Fatalf("revived: %+v", j)
	}
	// A permanent error parks the job at once.
	q.Fail(ctx, j, errors.New("bad credentials"), time.Minute, true)
	if c, _ := q.Counts(ctx); c.Failed != 1 {
		t.Errorf("permanent failure: %+v", c)
	}
	// Failed jobs are cleaned up after a week.
	exec(t, conn, `UPDATE metadata_jobs SET created_at = datetime('2024-12-01')`)
	if n, _ := q.PruneFailed(ctx, 7*24*time.Hour); n != 1 {
		t.Errorf("pruned %d", n)
	}
}

func TestQueueReleaseDoesNotCountAttempt(t *testing.T) {
	conn, _ := openDB(t)
	ctx := t.Context()
	q := metadata.NewQueue(conn)
	q.Enqueue(ctx, metadata.JobMatch, 0, false, metadata.Target{Type: metadata.TargetBook, ID: 1})
	j, _ := q.Claim(ctx)
	q.Release(ctx, j)
	j, _ = q.Claim(ctx)
	if j == nil || j.Attempts != 0 {
		t.Fatalf("%+v", j)
	}
}

func TestEnqueueLibraryScopes(t *testing.T) {
	conn, _ := openDB(t)
	ctx := t.Context()
	exec(t, conn, `INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'M', '/m', 'manga'), (2, 'Other', '/o', 'manga')`)
	exec(t, conn, `INSERT INTO series (id, library_id, title, metadata_refreshed_at) VALUES
		(1, 1, 'New', NULL), (2, 1, 'Fresh', datetime('now')), (3, 1, 'Stale', datetime('now', '-30 days')), (4, 2, 'Elsewhere', NULL)`)
	exec(t, conn, `INSERT INTO books (id, series_id, library_id, path, format, title, size_bytes) VALUES
		(1, 1, 1, '/m/a', 'cbz', 'in series', 1), (2, NULL, 1, '/m/b', 'cbz', 'standalone', 1)`)
	q := metadata.NewQueue(conn)

	jobs := func(j metadata.LibraryJobs) []string {
		t.Helper()
		exec(t, conn, `DELETE FROM metadata_jobs`)
		if _, err := q.EnqueueLibrary(ctx, 1, j); err != nil {
			t.Fatal(err)
		}
		var out []string
		rows, _ := conn.Query(`SELECT target_type || target_id FROM metadata_jobs ORDER BY 1`)
		defer rows.Close()
		for rows.Next() {
			var s string
			rows.Scan(&s)
			out = append(out, s)
		}
		return out
	}
	eq := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}
	eq(jobs(metadata.LibraryJobs{Kind: metadata.JobMatch, Scope: metadata.ScopeMissing, Series: true, Books: true}), "book2", "series1")
	eq(jobs(metadata.LibraryJobs{Kind: metadata.JobMatch, Scope: metadata.ScopeMissing, Books: true, BooksInSeries: true}), "book1", "book2")
	eq(jobs(metadata.LibraryJobs{Kind: metadata.JobRefresh, Scope: metadata.ScopeStale, Series: true,
		Before: time.Now().Add(-7 * 24 * time.Hour)}), "series3")
	eq(jobs(metadata.LibraryJobs{Kind: metadata.JobRefresh, Scope: metadata.ScopeAll, Series: true}), "series1", "series2", "series3")
	eq(jobs(metadata.LibraryJobs{Kind: metadata.JobRefresh, Scope: metadata.ScopeAll, Series: true, Limit: 2}), "series1", "series2")

	// Deleting a series removes its job and match rows.
	exec(t, conn, `INSERT INTO metadata_matches (target_type, target_id, provider, library_id, status) VALUES ('series', 1, 'p', 1, 'pending')`)
	exec(t, conn, `DELETE FROM series WHERE id = 1`)
	if n := count(t, conn, `SELECT COUNT(*) FROM metadata_matches`) + count(t, conn, `SELECT COUNT(*) FROM metadata_jobs WHERE target_type = 'series' AND target_id = 1`); n != 0 {
		t.Errorf("%d orphan rows", n)
	}
}
