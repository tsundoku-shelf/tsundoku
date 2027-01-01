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

	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
	"github.com/tsundoku-shelf/tsundoku/internal/writeback"
)

// Service runs the metadata jobs in the background and offers what the HTTP API needs. Everything
// that talks to providers happens in the workers; API calls only change the database or enqueue jobs.
type Service struct {
	// idWritten holds targets whose provider ID was set by a confirmed match and still has to be
	// written into the files (Target -> true).
	idWritten sync.Map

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
	// Writeback writes metadata into files of managed libraries (jobs of kind "writeback"). Without
	// it no such jobs are queued.
	Writeback *writeback.Writer
	// WritebackDelay is how long a change waits before its files are written; every further change
	// of the same entry starts the wait again (default 30 s).
	WritebackDelay time.Duration
	// WritebackWorkers is the number of files written in parallel (default 2).
	WritebackWorkers int
	// Thresholds for matching; the zero value means DefaultThresholds.
	Thresholds Thresholds
	// AllowPrivateHosts lets a cover be fetched from loopback and private addresses; only tests need it.
	AllowPrivateHosts bool
	// AfterSeriesRefresh is called after a lookup of a series ran without error (volume information
	// may have changed). It runs in the worker, so it must be quick; the watcher of requests uses it.
	AfterSeriesRefresh func(ctx context.Context, seriesID int64)
	// AfterLookup is called after a lookup of a series or book ran without error. It runs in the
	// worker, so it must be quick.
	AfterLookup func(ctx context.Context, t Target)
	Log         *slog.Logger
	Now         func() time.Time

	images    imageFetcher
	banners   bannerOffers
	portraits portraitQueue
	localize  localizer
	wg        sync.WaitGroup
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
			s.worker(ctx, false)
		}()
	}
	if s.Writeback != nil {
		for range cmpOr(s.WritebackWorkers, 2) {
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				s.worker(ctx, true)
			}()
		}
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.maintain(ctx)
	}()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.portraitWorker(ctx)
	}()
}

// Wait blocks until the workers have stopped.
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) worker(ctx context.Context, writeback bool) {
	poll := cmpOr(s.PollInterval, 5*time.Second)
	for ctx.Err() == nil {
		claim := s.Queue.Claim
		if writeback {
			claim = s.Queue.ClaimWriteback
		}
		job, err := claim(ctx)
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
	case err == nil, errors.Is(err, ErrTargetGone), errors.Is(err, writeback.ErrGone):
		qerr = s.Queue.Complete(bg, job)
		if qerr == nil && err == nil && s.AfterSeriesRefresh != nil && job.Kind != JobWriteback && job.Target.Type == TargetSeries {
			s.AfterSeriesRefresh(bg, job.Target.ID)
		}
		if qerr == nil && err == nil && s.AfterLookup != nil && job.Kind != JobWriteback {
			s.AfterLookup(bg, job.Target)
		}
		if qerr == nil && err == nil && job.Kind != JobWriteback && job.Target.Type == TargetSeries {
			s.goLocalize(ctx, job.Target.ID) // extra lookup per volume, in the background
		}
		if qerr == nil && err == nil && job.Changed && job.Kind != JobWriteback {
			// Complete first: the job's row would otherwise swallow the write-back of the same target.
			if werr := s.QueueWriteback(bg, job.Target); werr != nil {
				s.log().Warn("metadata: queue write-back", "target", job.Target, "err", werr)
			}
		}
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
	if job.Kind == JobWriteback {
		return s.processWriteback(ctx, job)
	}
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
	native := false
	for _, a := range active {
		c := a.Info.Capabilities
		j.Series = j.Series || c.SeriesSearch
		native = native || (c.SeriesSearch && !c.SeriesViaBooks)
		j.Books = j.Books || c.BookSearch
	}
	// Without a provider with real series search, the volumes of series are matched one by one too.
	j.BooksInSeries = j.Books && !native
	return j, j.Series || j.Books, nil
}

// AfterScan enqueues match jobs for the series and volumes of a library that were never looked at.
// The scanner calls it when a scan has finished (library.Manager.AfterScan).
func (s *Service) AfterScan(ctx context.Context, libID int64) {
	var kind string
	if err := s.DB.QueryRowContext(ctx, `SELECT kind FROM libraries WHERE id = ?`, libID).Scan(&kind); err != nil {
		return
	}
	if _, err := s.QueueLibraryPortraits(ctx, libID, false); err != nil && ctx.Err() == nil {
		s.log().Error("metadata: queue author portraits", "library", libID, "err", err)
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
	// Author portraits are part of a refresh (looked up in the background, by the portrait worker).
	if _, err := s.QueueLibraryPortraits(ctx, libID, true); err != nil {
		s.log().Error("metadata: queue author portraits", "library", libID, "err", err)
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
// A reject with an empty provider declines the pending suggestions of all providers of the entry.
func (s *Service) Resolve(ctx context.Context, t Target, provider, action, externalID string) (MatchState, error) {
	externalID = strings.TrimSpace(externalID)
	info, err := loadInfo(ctx, s.DB, t)
	if err != nil {
		return MatchState{}, err
	}
	if provider == "" {
		// Only a rejection may address the entry as a whole.
		if action != ActionReject {
			return MatchState{}, &InvalidError{Msg: "provider is required"}
		}
		return s.rejectPending(ctx, t, info.LibraryID)
	}
	pi, ok := s.Registry.Info(provider)
	oldPins, _ := loadProviderIDs(ctx, s.DB, t)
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

	// The candidates stay with the decision: they are what the person chose from or turned down.
	m.Candidates = cur.Candidates
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return m, err
	}
	defer tx.Rollback()
	if err := saveMatch(ctx, tx, t, info.LibraryID, m); err != nil {
		return m, err
	}
	if action == ActionSet || action == ActionConfirm {
		// A match chosen by hand (identify dialog) or confirmed from the review queue settles the entry:
		// pending suggestions of other providers would keep it in the review queue, so they count as declined.
		if _, err := tx.ExecContext(ctx, `
			UPDATE metadata_matches SET status = ?, candidates = NULL, external_id = NULL, updated_at = datetime('now')
			WHERE target_type = ? AND target_id = ? AND provider <> ? AND status = ?`,
			MatchRejected, string(t.Type), t.ID, provider, MatchPending); err != nil {
			return m, err
		}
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
		if oldPins[strings.ToLower(provider)] != externalID {
			// The ID is stored already, so the refresh would find nothing new to write when every
			// field is set; it still has to reach the files (series.nfo, ComicInfo).
			s.idWritten.Store(t, true)
		}
		if _, err := s.Queue.Enqueue(ctx, JobRefresh, PriorityRequest, true, t); err != nil {
			return m, err
		}
	}
	return m, nil
}

// rejectPending declines the pending suggestions of every provider of an entry in one transaction,
// like a reject per provider would. It returns the state of the last provider rejected (sorted by
// provider), or the zero state when nothing was pending.
func (s *Service) rejectPending(ctx context.Context, t Target, libID int64) (MatchState, error) {
	matches, err := loadMatches(ctx, s.DB, t)
	if err != nil {
		return MatchState{}, err
	}
	var pending []MatchState
	for _, cur := range matches {
		if cur.Status == MatchPending {
			pending = append(pending, cur)
		}
	}
	slices.SortFunc(pending, func(a, b MatchState) int { return strings.Compare(a.Provider, b.Provider) })
	var last MatchState
	if len(pending) == 0 {
		return last, nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return last, err
	}
	defer tx.Rollback()
	table, col := providerIDTable(t.Type)
	for _, cur := range pending {
		m := MatchState{Provider: cur.Provider, Status: MatchRejected, Candidates: cur.Candidates}
		if err := saveMatch(ctx, tx, t, libID, m); err != nil {
			return last, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+col+` = ? AND provider = ? AND value = ?`,
			t.ID, cur.Provider, cur.ExternalID); err != nil {
			return last, err
		}
		last = m
	}
	return last, tx.Commit()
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

// writebackDelay is how long changes wait before they are written into files.
func (s *Service) writebackDelay() time.Duration {
	if s.WritebackDelay > 0 {
		return s.WritebackDelay
	}
	return 30 * time.Second
}

// QueueWriteback schedules writing the metadata of a series or book into its files, after the
// debounce delay. It does nothing for libraries that are read-only or have write-back switched off,
// and for files of other formats than EPUB and CBZ. A series also queues its volumes, whose embedded
// series name, genres and covers come from it.
func (s *Service) QueueWriteback(ctx context.Context, t Target) error {
	if s.Writeback == nil {
		return nil
	}
	if _, err := s.Queue.EnqueueWriteback(ctx, s.writebackDelay(), t); err != nil {
		return err
	}
	if t.Type == TargetSeries {
		_, err := s.Queue.EnqueueSeriesBooks(ctx, t.ID, s.writebackDelay())
		return err
	}
	return nil
}

// Errors of WriteLibrary.
var (
	ErrLibraryReadOnly = errors.New("the library is read-only; files are only written in managed libraries")
	ErrWritebackOff    = errors.New("writing metadata to files is switched off for this library")
)

// WriteLibrary queues writing the metadata of the whole library into its files, to start at once.
// Files that already carry the metadata are not touched.
func (s *Service) WriteLibrary(ctx context.Context, libID int64) (int, error) {
	var mode string
	var on bool
	if err := s.DB.QueryRowContext(ctx, `SELECT mode, writeback FROM libraries WHERE id = ?`, libID).Scan(&mode, &on); err != nil {
		return 0, err
	}
	switch {
	case mode != "managed":
		return 0, ErrLibraryReadOnly
	case !on:
		return 0, ErrWritebackOff
	case s.Writeback == nil:
		return 0, errors.New("writing metadata to files is not available")
	}
	return s.Queue.EnqueueLibraryWriteback(ctx, libID)
}

// processWriteback writes one series or book. Skipped files (DRM, read-only library, formats that
// cannot be rewritten) are not errors.
func (s *Service) processWriteback(ctx context.Context, job *Job) error {
	if s.Writeback == nil {
		return nil
	}
	var err error
	if job.Target.Type == TargetSeries {
		_, err = s.Writeback.WriteSeries(ctx, job.Target.ID)
	} else {
		_, err = s.Writeback.WriteBook(ctx, job.Target.ID)
	}
	if writeback.IsSkipped(err) {
		s.log().Info("writeback: skipped", "target", job.Target, "why", err)
		return nil
	}
	return err
}
