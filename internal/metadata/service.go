package metadata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Jeansy91/tsundoku/internal/secrets"
)

// Service runs the metadata jobs in the background and offers what the HTTP API needs. Everything
// that talks to providers happens in the workers; API calls only change the database or enqueue jobs.
type Service struct {
	DB       *sql.DB
	DataDir  string // covers go to DataDir/covers, like the scanner's
	Registry *Registry
	Queue    *Queue

	// Workers is the number of jobs processed in parallel (default 4). Providers are rate limited
	// individually, so more workers than providers can use mostly wait.
	Workers int
	// RefreshInterval is how old a series or book gets before it is refreshed; 0 disables the
	// periodic refresh.
	RefreshInterval time.Duration
	// MaintenanceInterval is how often stale entries are enqueued and expired cache rows are
	// deleted (default 1 h).
	MaintenanceInterval time.Duration
	// PollInterval is how often idle workers look for jobs whose retry time has come (default 5 s).
	PollInterval time.Duration
	// Thresholds for matching; the zero value means DefaultThresholds.
	Thresholds Thresholds
	// AllowPrivateHosts lets a cover be fetched from loopback and private addresses; only tests need it.
	AllowPrivateHosts bool
	Log               *slog.Logger
	Now               func() time.Time

	wg sync.WaitGroup
}

// NewService creates a Service with an empty provider registry.
func NewService(db *sql.DB, dataDir string, box *secrets.Box) *Service {
	return &Service{DB: db, DataDir: dataDir, Registry: NewRegistry(db, box), Queue: NewQueue(db)}
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Start launches the workers and the maintenance loop. They stop when ctx ends; Wait blocks until
// they have. Jobs that were running when the server last stopped are queued again first.
func (s *Service) Start(ctx context.Context) {
	if n, err := s.Queue.ResetRunning(ctx); err != nil {
		s.log().Error("metadata: resume jobs", "err", err)
	} else if n > 0 {
		s.log().Info("metadata: resuming interrupted jobs", "jobs", n)
	}
	for range cmpOr(s.Workers, 4) {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.worker(ctx)
		}()
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.maintain(ctx)
	}()
}

// Wait blocks until the workers have stopped.
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) worker(ctx context.Context) {
	poll := cmpOr(s.PollInterval, 5*time.Second)
	for ctx.Err() == nil {
		job, err := s.Queue.Claim(ctx)
		if err != nil && ctx.Err() == nil {
			s.log().Error("metadata: claim job", "err", err)
		}
		if job == nil {
			t := time.NewTimer(poll)
			select {
			case <-ctx.Done():
			case <-s.Queue.Wake():
			case <-t.C:
			}
			t.Stop()
			continue
		}
		s.Queue.notify() // there may be more work for the other workers
		s.run(ctx, job)
	}
}

// run processes a job and records the outcome.
func (s *Service) run(ctx context.Context, job *Job) {
	err := s.safeProcess(ctx, job)
	// Bookkeeping must work while shutting down.
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var qerr error
	switch {
	case err == nil, errors.Is(err, ErrTargetGone):
		qerr = s.Queue.Complete(bg, job)
	case ctx.Err() != nil:
		qerr = s.Queue.Release(bg, job)
	default:
		delay := RetryDelay(job.Attempts + 1)
		var rl *RateLimitedError
		if errors.As(err, &rl) {
			delay = max(delay, rl.RetryAfter)
		}
		temporary := IsTemporary(err)
		s.log().Warn("metadata: job failed", "kind", job.Kind, "target", job.Target, "attempt", job.Attempts+1,
			"temporary", temporary, "err", err)
		qerr = s.Queue.Fail(bg, job, err, delay, !temporary)
	}
	if qerr != nil {
		s.log().Error("metadata: update job", "job", job.ID, "err", qerr)
	}
}

func (s *Service) safeProcess(ctx context.Context, job *Job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			s.log().Error("metadata: job panicked", "job", job.ID, "panic", r, "stack", string(debug.Stack()))
			err = &permanentError{fmt.Errorf("panic: %v", r)}
		}
	}()
	return s.process(ctx, job)
}

// permanentError marks failures that retrying cannot fix.
type permanentError struct{ error }

func (e *permanentError) Unwrap() error { return e.error }

// maintain periodically enqueues stale entries and cleans up.
func (s *Service) maintain(ctx context.Context) {
	iv := cmpOr(s.MaintenanceInterval, time.Hour)
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		s.maintainOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// staleBatch limits how many stale entries are enqueued per library and pass, so a refresh interval
// that elapses for a whole big library is spread over several passes.
const staleBatch = 2000

func (s *Service) maintainOnce(ctx context.Context) {
	if n, err := s.Registry.Cache().Prune(ctx); err != nil && ctx.Err() == nil {
		s.log().Warn("metadata: prune cache", "err", err)
	} else if n > 0 {
		s.log().Debug("metadata: pruned cache", "rows", n)
	}
	if _, err := s.Queue.PruneFailed(ctx, 7*24*time.Hour); err != nil && ctx.Err() == nil {
		s.log().Warn("metadata: prune failed jobs", "err", err)
	}
	if s.RefreshInterval <= 0 {
		return
	}
	libs, err := s.libraries(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log().Error("metadata: list libraries", "err", err)
		}
		return
	}
	for _, l := range libs {
		jobs, ok, err := s.libraryJobs(ctx, l.kind)
		if err != nil || !ok {
			continue
		}
		jobs.Kind, jobs.Priority = JobRefresh, PriorityStale
		jobs.Scope, jobs.Before, jobs.Limit = ScopeStale, s.now().Add(-s.RefreshInterval), staleBatch
		if n, err := s.Queue.EnqueueLibrary(ctx, l.id, jobs); err != nil {
			if ctx.Err() == nil {
				s.log().Error("metadata: enqueue stale entries", "library", l.id, "err", err)
			}
		} else if n > 0 {
			s.log().Info("metadata: refreshing stale entries", "library", l.id, "jobs", n)
		}
	}
}

type libRow struct {
	id   int64
	kind MediaType
}

func (s *Service) libraries(ctx context.Context) ([]libRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, kind FROM libraries ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []libRow
	for rows.Next() {
		var l libRow
		var k string
		if err := rows.Scan(&l.id, &k); err != nil {
			return nil, err
		}
		l.kind = MediaType(k)
		out = append(out, l)
	}
	return out, rows.Err()
}

// libraryJobs says which kinds of targets of a library can be matched with the active providers.
// ok is false if no provider is active for the library's media type.
func (s *Service) libraryJobs(ctx context.Context, kind MediaType) (LibraryJobs, bool, error) {
	active, err := s.Registry.Active(ctx, kind)
	if err != nil {
		return LibraryJobs{}, false, err
	}
	var j LibraryJobs
	for _, a := range active {
		j.Series = j.Series || a.Info.Capabilities.SeriesSearch
		j.Books = j.Books || a.Info.Capabilities.BookSearch
	}
	// Without a provider for series, the volumes of series are matched one by one.
	j.BooksInSeries = j.Books && !j.Series
	return j, j.Series || j.Books, nil
}

// AfterScan enqueues match jobs for the series and volumes of a library that were never looked at.
// The scanner calls it when a scan has finished (library.Manager.AfterScan).
func (s *Service) AfterScan(ctx context.Context, libID int64) {
	var kind string
	if err := s.DB.QueryRowContext(ctx, `SELECT kind FROM libraries WHERE id = ?`, libID).Scan(&kind); err != nil {
		return
	}
	jobs, ok, err := s.libraryJobs(ctx, MediaType(kind))
	if err != nil || !ok {
		if err != nil && ctx.Err() == nil {
			s.log().Error("metadata: providers", "err", err)
		}
		return
	}
	jobs.Kind, jobs.Priority, jobs.Scope = JobMatch, PriorityNew, ScopeMissing
	n, err := s.Queue.EnqueueLibrary(ctx, libID, jobs)
	switch {
	case err != nil && ctx.Err() == nil:
		s.log().Error("metadata: enqueue new entries", "library", libID, "err", err)
	case n > 0:
		s.log().Info("metadata: new entries queued for matching", "library", libID, "jobs", n)
	}
}

// ErrNoProviders means no enabled provider could serve a request.
var ErrNoProviders = errors.New("no metadata provider is enabled for this kind of library")

// RefreshLibrary queues a refresh of everything in a library, ahead of background work.
func (s *Service) RefreshLibrary(ctx context.Context, libID int64) (int, error) {
	var kind string
	if err := s.DB.QueryRowContext(ctx, `SELECT kind FROM libraries WHERE id = ?`, libID).Scan(&kind); err != nil {
		return 0, err
	}
	jobs, ok, err := s.libraryJobs(ctx, MediaType(kind))
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrNoProviders
	}
	jobs.Kind, jobs.Priority, jobs.Scope, jobs.RetryFailed = JobRefresh, PriorityRequest, ScopeAll, true
	return s.Queue.EnqueueLibrary(ctx, libID, jobs)
}

// Refresh queues a refresh of one series or book.
func (s *Service) Refresh(ctx context.Context, t Target) error {
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return err
	}
	active, err := s.Registry.Active(ctx, info.Media)
	if err != nil {
		return err
	}
	if len(active) == 0 {
		return ErrNoProviders
	}
	_, err = s.Queue.Enqueue(ctx, JobRefresh, PriorityRequest, true, t)
	return err
}

// Resolve actions.
const (
	ActionConfirm = "confirm" // accept one of the stored candidates
	ActionSet     = "set"     // accept an external ID entered by hand
	ActionReject  = "reject"  // none of the candidates is right
)

// Resolve records a person's decision about the match of an entry with a provider, and queues a
// refresh that fetches the metadata. Confirm needs externalID to be one of the stored candidates.
func (s *Service) Resolve(ctx context.Context, t Target, provider, action, externalID string) (MatchState, error) {
	externalID = strings.TrimSpace(externalID)
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return MatchState{}, err
	}
	pi, ok := s.Registry.Info(provider)
	switch {
	case !ok:
		return MatchState{}, &InvalidError{Msg: "unknown provider"}
	case !pi.Supports(info.Media):
		return MatchState{}, &InvalidError{Msg: pi.Name + " does not support " + string(info.Media) + " libraries"}
	}
	matches, err := loadMatches(ctx, s.DB, t)
	if err != nil {
		return MatchState{}, err
	}
	cur := matches[provider]
	m := MatchState{Provider: provider}
	switch action {
	case ActionConfirm, ActionSet:
		if externalID == "" || len(externalID) > 200 {
			return m, &InvalidError{Msg: "external_id is required"}
		}
		m.ExternalID, m.Status, m.Score = externalID, MatchConfirmed, 1
		if action == ActionConfirm {
			i := slices.IndexFunc(cur.Candidates, func(c Candidate) bool { return c.ExternalID == externalID })
			if i < 0 {
				return m, &InvalidError{Msg: "external_id is not one of the candidates; use action \"set\" to enter an ID by hand"}
			}
			m.Score = cur.Candidates[i].Score
		}
	case ActionReject:
		m.Status = MatchRejected
	default:
		return m, &InvalidError{Msg: `action must be "confirm", "set" or "reject"`}
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return m, err
	}
	defer tx.Rollback()
	if err := saveMatch(ctx, tx, t, info.LibraryID, m); err != nil {
		return m, err
	}
	table, col := providerIDTable(t.Type)
	if action == ActionReject {
		// Forget the ID this match came from, unless it is pinned by something else than the match.
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+col+` = ? AND provider = ? AND value = ?`,
			t.ID, provider, cur.ExternalID); err != nil {
			return m, err
		}
	} else if err := setProviderID(ctx, tx, t, provider, externalID, false); err != nil {
		return m, err
	}
	if err := tx.Commit(); err != nil {
		return m, err
	}
	if action != ActionReject {
		if _, err := s.Queue.Enqueue(ctx, JobRefresh, PriorityRequest, true, t); err != nil {
			return m, err
		}
	}
	return m, nil
}

// Matches returns the stored matches of an entry, sorted by provider.
func (s *Service) Matches(ctx context.Context, t Target) ([]MatchState, error) {
	m, err := loadMatches(ctx, s.DB, t)
	if err != nil {
		return nil, err
	}
	out := make([]MatchState, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b MatchState) int { return strings.Compare(a.Provider, b.Provider) })
	return out, nil
}
