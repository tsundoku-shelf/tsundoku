package metadata

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"time"
)

// TargetType is what a job or a match is about.
type TargetType string

const (
	TargetSeries TargetType = "series"
	TargetBook   TargetType = "book"
)

// Target is a series or a book.
type Target struct {
	Type TargetType
	ID   int64
}

// JobKind tells what a job does.
type JobKind string

const (
	// JobMatch finds a provider entry for providers that have not been asked yet, then applies metadata.
	JobMatch JobKind = "match"
	// JobRefresh additionally searches again where nothing was found or confirmed, and re-reads
	// the matched entries from their providers.
	JobRefresh JobKind = "refresh"
)

// Job priorities. People waiting for a result go first, background refreshes last.
const (
	PriorityRequest = 10
	PriorityNew     = 0
	PriorityStale   = -1
)

// Job is a claimed queue entry.
type Job struct {
	ID       int64
	Kind     JobKind
	Target   Target
	Attempts int
	Priority int
}

// JobCounts is the state of the queue.
type JobCounts struct {
	Queued  int `json:"queued"`  // ready to run
	Delayed int `json:"delayed"` // waiting for a retry
	Running int `json:"running"`
	Failed  int `json:"failed"` // gave up after MaxAttempts; kept for a week
}

// Queue is the persistent job queue in metadata_jobs. There is at most one job per series or book:
// enqueueing a target that is already queued upgrades the job instead of adding another. Jobs
// survive restarts; jobs that were running when the server stopped are queued again by ResetRunning.
type Queue struct {
	DB *sql.DB
	// MaxAttempts is how often a job is tried before it is parked as failed (default 5).
	MaxAttempts int
	Now         func() time.Time

	wake chan struct{}
}

// NewQueue creates a Queue.
func NewQueue(db *sql.DB) *Queue { return &Queue{DB: db, wake: make(chan struct{}, 1)} }

func (q *Queue) now() time.Time {
	if q.Now != nil {
		return q.Now()
	}
	return time.Now()
}

func (q *Queue) maxAttempts() int { return cmpOr(q.MaxAttempts, 5) }

// Wake is signalled when jobs were added, so idle workers do not have to poll.
func (q *Queue) Wake() <-chan struct{} { return q.wake }

func (q *Queue) notify() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

const upsertJob = `
	ON CONFLICT (target_type, target_id) DO UPDATE SET
		kind       = CASE WHEN excluded.kind = 'refresh' THEN 'refresh' ELSE metadata_jobs.kind END,
		priority   = MAX(metadata_jobs.priority, excluded.priority),
		not_before = CASE WHEN excluded.priority > 0 THEN MIN(metadata_jobs.not_before, excluded.not_before)
		                  ELSE metadata_jobs.not_before END,
		state      = 'queued',
		attempts   = CASE WHEN metadata_jobs.state = 'failed' THEN 0 ELSE metadata_jobs.attempts END
	WHERE metadata_jobs.state = 'queued' OR (metadata_jobs.state = 'failed' AND %d)`

func retryFlag(retryFailed bool) int {
	if retryFailed {
		return 1
	}
	return 0
}

// Enqueue adds jobs and returns how many were added or changed. Targets that already have a queued
// job get it upgraded (refresh beats match, the higher priority wins); targets whose job is running
// are left alone. retryFailed also revives jobs that gave up earlier.
func (q *Queue) Enqueue(ctx context.Context, kind JobKind, priority int, retryFailed bool, targets ...Target) (int, error) {
	n := 0
	for len(targets) > 0 {
		batch := targets[:min(len(targets), 500)]
		targets = targets[len(batch):]
		tx, err := q.DB.BeginTx(ctx, nil)
		if err != nil {
			return n, err
		}
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO metadata_jobs (kind, target_type, target_id, priority, not_before)
			VALUES (?, ?, ?, ?, 0)`+fmt.Sprintf(upsertJob, retryFlag(retryFailed)))
		if err != nil {
			tx.Rollback()
			return n, err
		}
		for _, t := range batch {
			res, err := stmt.ExecContext(ctx, string(kind), string(t.Type), t.ID, priority)
			if err != nil {
				stmt.Close()
				tx.Rollback()
				return n, err
			}
			c, _ := res.RowsAffected()
			n += int(c)
		}
		stmt.Close()
		if err := tx.Commit(); err != nil {
			return n, err
		}
	}
	if n > 0 {
		q.notify()
	}
	return n, nil
}

// Scope selects which entries of a library EnqueueLibrary considers.
type Scope int

const (
	// ScopeMissing: never processed (metadata_refreshed_at IS NULL).
	ScopeMissing Scope = iota
	// ScopeStale: last processed before Before.
	ScopeStale
	// ScopeAll: everything.
	ScopeAll
)

// LibraryJobs describes a bulk enqueue.
type LibraryJobs struct {
	Kind     JobKind
	Priority int
	Scope    Scope
	Before   time.Time // ScopeStale
	Limit    int       // 0 = no limit; applies to series and books separately
	Series   bool
	Books    bool // volumes that are not part of a series
	// BooksInSeries includes the volumes of series too; for libraries where no provider matches series.
	BooksInSeries bool
	RetryFailed   bool
}

// EnqueueLibrary adds jobs for the series and standalone books of a library in one statement per
// kind, so even a library with tens of thousands of entries is a matter of milliseconds. The
// conditions use idx_series_metadata_refresh and idx_books_metadata_refresh.
func (q *Queue) EnqueueLibrary(ctx context.Context, libID int64, j LibraryJobs) (int, error) {
	total := 0
	standalone := " AND s.series_id IS NULL"
	if j.BooksInSeries {
		standalone = ""
	}
	for _, t := range []struct {
		on    bool
		typ   TargetType
		table string
		alias string
		extra string
	}{
		{j.Series, TargetSeries, "series", "s", ""},
		{j.Books, TargetBook, "books", "s", standalone},
	} {
		if !t.on {
			continue
		}
		cond, args := "", []any{string(j.Kind), string(t.typ), j.Priority, libID}
		switch j.Scope {
		case ScopeMissing:
			cond = " AND s.metadata_refreshed_at IS NULL"
		case ScopeStale:
			cond = " AND s.metadata_refreshed_at < ?"
			args = append(args, j.Before.UTC().Format("2006-01-02 15:04:05"))
		}
		order := ""
		if j.Scope == ScopeStale {
			order = " ORDER BY s.metadata_refreshed_at"
		}
		limit := ""
		if j.Limit > 0 {
			limit = fmt.Sprintf(" LIMIT %d", j.Limit)
		}
		res, err := q.DB.ExecContext(ctx, `
			INSERT INTO metadata_jobs (kind, target_type, target_id, priority, not_before)
			SELECT ?, ?, s.id, ?, 0 FROM `+t.table+` s WHERE s.library_id = ?`+cond+t.extra+order+limit+
			fmt.Sprintf(upsertJob, retryFlag(j.RetryFailed)), args...)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += int(n)
	}
	if total > 0 {
		q.notify()
	}
	return total, nil
}

// Claim takes the next job that is due, or returns nil if there is none.
func (q *Queue) Claim(ctx context.Context) (*Job, error) {
	var j Job
	var kind, typ string
	err := q.DB.QueryRowContext(ctx, `
		UPDATE metadata_jobs SET state = 'running' WHERE id = (
			SELECT id FROM metadata_jobs WHERE state = 'queued' AND not_before <= ?
			ORDER BY priority DESC, not_before, id LIMIT 1)
		RETURNING id, kind, target_type, target_id, attempts, priority`, q.now().Unix()).
		Scan(&j.ID, &kind, &typ, &j.Target.ID, &j.Attempts, &j.Priority)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	j.Kind, j.Target.Type = JobKind(kind), TargetType(typ)
	return &j, nil
}

// Complete removes a finished job.
func (q *Queue) Complete(ctx context.Context, j *Job) error {
	_, err := q.DB.ExecContext(ctx, `DELETE FROM metadata_jobs WHERE id = ?`, j.ID)
	return err
}

// Fail records an unsuccessful attempt. Unless permanent, the job is retried after delay; after
// MaxAttempts attempts (or when permanent) it is parked as failed.
func (q *Queue) Fail(ctx context.Context, j *Job, cause error, delay time.Duration, permanent bool) error {
	attempts := j.Attempts + 1
	state := "queued"
	if permanent || attempts >= q.maxAttempts() {
		state = "failed"
	}
	msg := cause.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	_, err := q.DB.ExecContext(ctx, `
		UPDATE metadata_jobs SET state = ?, attempts = ?, not_before = ?, last_error = ? WHERE id = ?`,
		state, attempts, q.now().Add(delay).Unix(), msg, j.ID)
	if err == nil && state == "queued" {
		q.notify()
	}
	return err
}

// Release puts a claimed job back without counting an attempt (the server is shutting down).
func (q *Queue) Release(ctx context.Context, j *Job) error {
	_, err := q.DB.ExecContext(ctx, `UPDATE metadata_jobs SET state = 'queued' WHERE id = ? AND state = 'running'`, j.ID)
	return err
}

// ResetRunning queues jobs again that were running when the server stopped.
func (q *Queue) ResetRunning(ctx context.Context) (int64, error) {
	res, err := q.DB.ExecContext(ctx, `UPDATE metadata_jobs SET state = 'queued' WHERE state = 'running'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Counts returns the number of jobs per state.
func (q *Queue) Counts(ctx context.Context) (JobCounts, error) {
	var c JobCounts
	err := q.DB.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(state = 'queued' AND not_before <= ?), 0),
		       COALESCE(SUM(state = 'queued' AND not_before > ?), 0),
		       COALESCE(SUM(state = 'running'), 0),
		       COALESCE(SUM(state = 'failed'), 0)
		FROM metadata_jobs`, q.now().Unix(), q.now().Unix()).Scan(&c.Queued, &c.Delayed, &c.Running, &c.Failed)
	return c, err
}

// PruneFailed deletes parked jobs older than maxAge.
func (q *Queue) PruneFailed(ctx context.Context, maxAge time.Duration) (int64, error) {
	res, err := q.DB.ExecContext(ctx, `
		DELETE FROM metadata_jobs WHERE state = 'failed' AND created_at < ?`,
		q.now().Add(-maxAge).UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RetryDelay is how long to wait after the nth failed attempt (1-based): 30 s, 1 min, 2 min ...
// up to one hour, with jitter.
func RetryDelay(attempts int) time.Duration {
	d := 30 * time.Second << max(attempts-1, 0)
	if d <= 0 || d > time.Hour {
		d = time.Hour
	}
	return d/2 + time.Duration(rand.Int64N(int64(d/2)+1))
}
