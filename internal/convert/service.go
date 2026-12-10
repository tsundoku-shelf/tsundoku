package convert

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// Errors of the service; the HTTP layer maps them to status codes.
var (
	ErrNotFound    = errors.New("book or conversion not found")
	ErrReadOnly    = errors.New("the library is read-only; its files are never converted")
	ErrNotNeeded   = errors.New("this file does not need conversion")
	ErrActive      = errors.New("this book is already queued for conversion")
	ErrNotRetry    = errors.New("only failed conversions can be retried")
	ErrNoBackup    = errors.New("the original is no longer kept, so it cannot be restored")
	ErrNotRestored = errors.New("only finished conversions can be restored")
	ErrConflict    = errors.New("the file cannot be put back because something else is in the way")
	// Duplicate covers (dupcover.go).
	ErrNoDuplicate  = errors.New("no duplicate cover is flagged for this book")
	ErrNotRewritten = errors.New("this file cannot be rewritten")
	ErrDupChanged   = errors.New("the file changed since it was checked; check it again")
	ErrBadKeep      = errors.New("no such cover to keep")
	ErrDupRunning   = errors.New("a check or cleanup of this library is already running")
)

const (
	defaultTimeout = 10 * time.Minute
	pollEvery      = 30 * time.Second
	stampLayout    = "2006-01-02 15:04:05"
	tmpDirName     = ".tsundoku-tmp" // inside every library folder; the scanner ignores dot folders
)

// Service converts files. Create it as a struct literal, call Start once, and Wait after cancelling
// the context. Everything except DB may be left zero.
type Service struct {
	DB      *sql.DB
	DataDir string // originals are kept in DataDir/originals
	// Runner runs Calibre and MuPDF; the default runs the installed tools.
	Runner Runner
	// Gate must be the one the library.Scanner uses, so that a file is never swapped under a running scan.
	Gate *library.Gate
	// Writeback writes the metadata of a book into its (new) file, if the library allows it. It may be
	// nil. A "skipped" outcome is not an error.
	Writeback func(ctx context.Context, bookID int64) error
	// Workers is the number of conversions that run at the same time (default 1).
	Workers int
	// Timeout bounds each external tool run (default 10 minutes).
	Timeout time.Duration
	// CleanupEvery is how often expired originals are removed (default 1 hour).
	CleanupEvery time.Duration
	Log          *slog.Logger
	// Now replaces the clock in tests.
	Now func() time.Time

	initOnce sync.Once
	wake     chan struct{}
	gate     *library.Gate
	wg       sync.WaitGroup

	jpegOnce sync.Once
	jpeg     bool

	// Background work on duplicate covers (dupcover.go).
	runCtx context.Context
	dupMu  sync.Mutex
	dups   map[int64]*dupRun
}

func (s *Service) init() {
	s.initOnce.Do(func() {
		s.wake = make(chan struct{}, 1)
		s.gate = s.Gate
		if s.gate == nil {
			s.gate = &library.Gate{}
		}
	})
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

func (s *Service) stamp() string { return s.now().UTC().Format(stampLayout) }

func (s *Service) timeout() time.Duration {
	if s.Timeout > 0 {
		return s.Timeout
	}
	return defaultTimeout
}

func (s *Service) runner() Runner {
	if s.Runner != nil {
		return s.Runner
	}
	return ExecRunner{}
}

// kick wakes a worker.
func (s *Service) kick() {
	s.init()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Start requeues what a stop or crash left running, removes stale temporary files and starts the
// workers and the cleanup of expired originals. They stop when ctx ends.
func (s *Service) Start(ctx context.Context) error {
	s.init()
	s.runCtx = ctx
	// A cover cleanup that was running when the process stopped never finished: its file is untouched
	// or complete, and it is not a conversion to queue again.
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM conversions WHERE status = 'running' AND kind = 'cover'`); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE conversions SET status = 'queued', started_at = NULL WHERE status = 'running'`); err != nil {
		return err
	}
	s.sweepTemp(ctx)
	n := max(s.Workers, 1)
	for range n {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.work(ctx)
		}()
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.cleanupLoop(ctx)
	}()
	s.kick()
	return nil
}

// Wait blocks until the workers have stopped.
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) work(ctx context.Context) {
	for ctx.Err() == nil {
		j, err := s.claim(ctx)
		if err != nil {
			if ctx.Err() == nil {
				s.log().Error("convert: taking a job failed", "err", err)
			}
			s.sleep(ctx, pollEvery)
			continue
		}
		if j == nil {
			s.sleep(ctx, pollEvery)
			continue
		}
		s.process(ctx, j)
	}
}

func (s *Service) sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-s.wake:
	case <-t.C:
	}
}

// claim takes the oldest queued job and marks it running; nil if there is none.
func (s *Service) claim(ctx context.Context) (*Job, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `
		UPDATE conversions SET status = 'running', started_at = ?, finished_at = NULL, error = ''
		WHERE id = (SELECT id FROM conversions WHERE status = 'queued' AND kind = 'convert' ORDER BY id LIMIT 1)
		RETURNING id`, s.stamp()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// RunPending runs queued jobs one after the other on the calling goroutine until none is left. It is
// what the workers do, without the waiting; tests use it.
func (s *Service) RunPending(ctx context.Context) error {
	s.init()
	for {
		j, err := s.claim(ctx)
		if err != nil || j == nil {
			return err
		}
		s.process(ctx, j)
	}
}

func (s *Service) process(ctx context.Context, j *Job) {
	log := s.log().With("conversion", j.ID, "book", j.BookID)
	log.Info("conversion started", "from", j.SourceFormat, "to", j.TargetFormat)
	err := func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("internal error: %v", r)
			}
		}()
		return s.run(ctx, j)
	}()
	// A job interrupted by shutdown is not a failure: it goes back in the queue.
	bg := context.WithoutCancel(ctx)
	if err != nil && ctx.Err() != nil {
		_ = s.exec(bg, `UPDATE conversions SET status = 'queued', started_at = NULL WHERE id = ? AND status = 'running'`, j.ID)
		return
	}
	if err != nil {
		log.Warn("conversion failed", "err", err)
		msg := err.Error()
		if len(msg) > 4000 {
			msg = msg[:4000]
		}
		if e := s.exec(bg, `UPDATE conversions SET status = 'failed', error = ?, finished_at = ? WHERE id = ?`, msg, s.stamp(), j.ID); e != nil {
			log.Error("recording a failed conversion failed", "err", e)
		}
		return
	}
	log.Info("conversion finished")
}

// exec runs a write, trying again when the database is busy.
func (s *Service) exec(ctx context.Context, q string, args ...any) error {
	for attempt := 0; ; attempt++ {
		_, err := s.DB.ExecContext(ctx, q, args...)
		if err == nil || attempt >= 6 || !strings.Contains(err.Error(), "SQLITE_BUSY") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 40 * time.Millisecond):
		}
	}
}
