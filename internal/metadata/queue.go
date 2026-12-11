package metadata

import (
	"context"
	"database/sql"
	"errors"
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
	// JobWriteback writes the metadata of a book into its file, or of a series into its series.nfo
	// (and author.nfo). Only libraries in mode "managed" ever get one; see internal/writeback.
	JobWriteback JobKind = "writeback"
)

// Job priorities. People waiting for a result go first, background refreshes last.
const (
	PriorityRequest = 10
	PriorityNew     = 0
	PriorityStale   = -1
	// PriorityWriteback is for jobs that write files. They run on their own workers.
	PriorityWriteback = -2
)

// Job is a claimed queue entry.
type Job struct {
	ID       int64
	Kind     JobKind
	Target   Target
	Attempts int
	Priority int
	// Changed is set by a lookup that changed the entry; the service then queues a write-back.
	Changed bool
	// Renumbered lists the books of a series whose volume number the lookup corrected by title.
	Renumbered []Renumbering
}

// JobCounts is the state of the queue.
type JobCounts struct {
	Queued  int `json:"queued"`  // ready to run
	Delayed int `json:"delayed"` // waiting for a retry
	Running int `json:"running"`
	Failed  int `json:"failed"` // gave up after MaxAttempts; kept for a week
	// Writeback is how many of the queued, delayed and running jobs write metadata into files.
	Writeback int `json:"writeback"`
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
		kind       = CASE WHEN metadata_jobs.state = 'running' THEN metadata_jobs.kind
		                  WHEN metadata_jobs.kind = 'writeback' THEN excluded.kind
		                  WHEN excluded.kind = 'refresh' THEN 'refresh' ELSE metadata_jobs.kind END,
		priority   = MAX(metadata_jobs.priority, excluded.priority),
		not_before = CASE WHEN metadata_jobs.state = 'running' THEN metadata_jobs.not_before
		                  WHEN metadata_jobs.kind = 'writeback' THEN excluded.not_before
		                  WHEN excluded.priority > 0 THEN MIN(metadata_jobs.not_before, excluded.not_before)
		                  ELSE metadata_jobs.not_before END,
		state      = CASE WHEN metadata_jobs.state = 'running' THEN 'running' ELSE 'queued' END,
		-- a lookup requested while a write-back runs follows it (2 match, 3 refresh)
		dirty      = CASE WHEN metadata_jobs.state = 'running'
		                  THEN MAX(metadata_jobs.dirty, CASE excluded.kind WHEN 'refresh' THEN 3 ELSE 2 END)
		                  ELSE 0 END,
		attempts   = CASE WHEN metadata_jobs.state = 'failed' THEN 0 ELSE metadata_jobs.attempts END
	WHERE metadata_jobs.state = 'queued' OR (metadata_jobs.state = 'failed' AND %d)
	   OR (metadata_jobs.state = 'running' AND metadata_jobs.kind = 'writeback')`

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

// Claim takes the next lookup job (match or refresh) that is due, or returns nil if there is none.
func (q *Queue) Claim(ctx context.Context) (*Job, error) { return q.claim(ctx, false) }

// ClaimWriteback takes the next write-back job that is due, or returns nil.
func (q *Queue) ClaimWriteback(ctx context.Context) (*Job, error) { return q.claim(ctx, true) }

func (q *Queue) claim(ctx context.Context, writeback bool) (*Job, error) {
	var j Job
	var kind, typ string
	err := q.DB.QueryRowContext(ctx, `
		UPDATE metadata_jobs SET state = 'running' WHERE id = (
			SELECT id FROM metadata_jobs WHERE state = 'queued' AND not_before <= ? AND (kind = 'writeback') = ?
			ORDER BY priority DESC, not_before, id LIMIT 1)
		RETURNING id, kind, target_type, target_id, attempts, priority`, q.now().Unix(), writeback).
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

// Complete removes a finished job. A job that was asked for again while it ran (a write-back
// that changed again, a lookup requested during a write-back) goes back into the queue instead.
func (q *Queue) Complete(ctx context.Context, j *Job) error {
	res, err := q.DB.ExecContext(ctx, `
		UPDATE metadata_jobs SET state = 'queued', attempts = 0,
		       kind = CASE dirty WHEN 3 THEN 'refresh' WHEN 2 THEN 'match' ELSE kind END,
		       not_before = CASE WHEN dirty = 1 THEN not_before ELSE 0 END, dirty = 0
		WHERE id = ? AND dirty > 0`, j.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		q.notify()
		return nil
	}
	_, err = q.DB.ExecContext(ctx, `DELETE FROM metadata_jobs WHERE id = ?`, j.ID)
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
		       COALESCE(SUM(state = 'failed'), 0),
		       COALESCE(SUM(kind = 'writeback' AND state != 'failed'), 0)
		FROM metadata_jobs`, q.now().Unix(), q.now().Unix()).Scan(&c.Queued, &c.Delayed, &c.Running, &c.Failed, &c.Writeback)
	return c, err
}

// TargetJob is the state of the lookup job of one series or book, for the progress display.
type TargetJob struct {
	// State is "none" (no lookup job: nothing waits, or it finished), "queued", "running", "retrying"
	// (an attempt failed, the next one waits) or "failed" (gave up).
	State    string `json:"state"`
	Kind     string `json:"kind,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
	Error    string `json:"error,omitempty"`
	// RetryIn is the wait until the next attempt in seconds.
	RetryIn int `json:"retry_in,omitempty"`
}

// TargetJob returns the match or refresh job of the target. Write-back jobs do not count.
func (q *Queue) TargetJob(ctx context.Context, t Target) (TargetJob, error) {
	var j TargetJob
	var errText sql.NullString
	var notBefore int64
	err := q.DB.QueryRowContext(ctx, `
		SELECT kind, state, attempts, last_error, not_before FROM metadata_jobs
		WHERE target_type = ? AND target_id = ? AND kind != 'writeback'`, string(t.Type), t.ID).
		Scan(&j.Kind, &j.State, &j.Attempts, &errText, &notBefore)
	if errors.Is(err, sql.ErrNoRows) {
		return TargetJob{State: "none"}, nil
	}
	if err != nil {
		return j, err
	}
	j.Error = errText.String
	if j.State == "queued" && j.Attempts > 0 {
		j.State = "retrying"
		j.RetryIn = max(0, int(notBefore-q.now().Unix()))
	}
	return j, nil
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

// writebackUpsert queues a write-back, or moves the time of the one that is queued: every change
// pushes it back, so a burst of edits is written once, after the last of them. A job that is running
// is marked to run again. Lookup jobs of the same target are left alone; they queue a write-back of
// their own when they are done.
const writebackUpsert = `
	ON CONFLICT (target_type, target_id) DO UPDATE SET
		not_before = excluded.not_before,
		state      = CASE WHEN metadata_jobs.state = 'running' THEN 'running' ELSE 'queued' END,
		dirty      = CASE WHEN metadata_jobs.state = 'running' THEN 1 ELSE 0 END,
		attempts   = CASE WHEN metadata_jobs.state = 'failed' THEN 0 ELSE metadata_jobs.attempts END
	WHERE metadata_jobs.kind = 'writeback'`

const (
	eligibleBooks = `FROM books s JOIN libraries l ON l.id = s.library_id
		WHERE l.mode = 'managed' AND l.writeback = 1 AND s.format IN ('epub', 'cbz') AND s.scan_error IS NULL`
	eligibleSeries = `FROM series s JOIN libraries l ON l.id = s.library_id
		WHERE l.mode = 'managed' AND l.writeback = 1 AND s.folder IS NOT NULL`
)

// notBefore is the time (unix seconds) a job delayed by d may run: never earlier than d from now.
func (q *Queue) notBefore(d time.Duration) int64 {
	now := q.now()
	if d <= 0 {
		return now.Unix()
	}
	t := now.Add(d)
	if t.Nanosecond() > 0 {
		return t.Unix() + 1
	}
	return t.Unix()
}

// EnqueueWriteback queues write-back jobs for series and books to run after delay, if they are in a
// library that is managed and has write-back switched on. It returns how many jobs were added or
// moved.
func (q *Queue) EnqueueWriteback(ctx context.Context, delay time.Duration, targets ...Target) (int, error) {
	notBefore := q.notBefore(delay)
	n := 0
	for _, t := range targets {
		eligible := eligibleBooks
		if t.Type == TargetSeries {
			eligible = eligibleSeries
		}
		res, err := q.DB.ExecContext(ctx, `
			INSERT INTO metadata_jobs (kind, target_type, target_id, priority, not_before)
			SELECT 'writeback', ?, s.id, ?, ? `+eligible+` AND s.id = ?`+writebackUpsert,
			string(t.Type), PriorityWriteback, notBefore, t.ID)
		if err != nil {
			return n, err
		}
		c, _ := res.RowsAffected()
		n += int(c)
	}
	if n > 0 {
		q.notify()
	}
	return n, nil
}

// EnqueueSeriesBooks queues write-back jobs for the books of a series (their embedded series name,
// genres and covers follow the series).
func (q *Queue) EnqueueSeriesBooks(ctx context.Context, seriesID int64, delay time.Duration) (int, error) {
	res, err := q.DB.ExecContext(ctx, `
		INSERT INTO metadata_jobs (kind, target_type, target_id, priority, not_before)
		SELECT 'writeback', 'book', s.id, ?, ? `+eligibleBooks+` AND s.series_id = ?`+writebackUpsert,
		PriorityWriteback, q.notBefore(delay), seriesID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		q.notify()
	}
	return int(n), nil
}

// EnqueueLibraryWriteback queues write-back jobs for every series folder and every EPUB and CBZ of a
// library, to run at once. Files that already say what they should are not touched by the jobs.
func (q *Queue) EnqueueLibraryWriteback(ctx context.Context, libID int64) (int, error) {
	total := 0
	for _, t := range []struct {
		typ      TargetType
		eligible string
	}{{TargetSeries, eligibleSeries}, {TargetBook, eligibleBooks}} {
		res, err := q.DB.ExecContext(ctx, `
			INSERT INTO metadata_jobs (kind, target_type, target_id, priority, not_before)
			SELECT 'writeback', ?, s.id, 0, 0 `+t.eligible+` AND s.library_id = ?`+writebackUpsert,
			string(t.typ), libID)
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
