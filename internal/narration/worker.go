package narration

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/speech"
)

const (
	idlePoll   = 30 * time.Second
	maxRefused = 3  // tries of a sentence the service refuses
	maxSkipped = 20 // skipped sentences in a row before the narration fails
)

func or(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// sleep waits for d; false if ctx ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Start cleans up after the last run, queues what it left running and starts the worker and the sweep.
// They stop when ctx ends.
func (s *Service) Start(ctx context.Context) error {
	s.init()
	if err := s.recover(ctx); err != nil {
		return err
	}
	s.Sweep(ctx)
	s.wg.Go(func() {
		for sleep(ctx, or(s.SweepEvery, time.Hour)) {
			s.Sweep(ctx)
		}
	})
	if s.Speech != nil {
		s.wg.Go(func() { s.work(ctx) })
	}
	return nil
}

// Wait blocks until the worker has stopped.
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) work(ctx context.Context) {
	for ctx.Err() == nil {
		id, jobCtx, cancel, err := s.claim(ctx)
		if err != nil && ctx.Err() == nil {
			s.log().Error("narration: taking a job failed", "err", err)
		}
		if err != nil || id == 0 {
			select {
			case <-ctx.Done():
			case <-s.wake:
			case <-time.After(idlePoll):
			}
			continue
		}
		s.process(ctx, jobCtx, id)
		cancel()
		s.state.Lock()
		s.current, s.cancel, s.serviceWaiting = 0, nil, false
		s.state.Unlock()
	}
}

// claim takes the queued narration that waits longest and marks it running; 0 if there is none.
func (s *Service) claim(ctx context.Context) (int64, context.Context, context.CancelFunc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var id int64
	err := s.DB.QueryRowContext(ctx, `UPDATE narrations SET status = 'running', updated_at = datetime('now')
		WHERE id = (SELECT id FROM narrations WHERE status = 'queued' ORDER BY queued LIMIT 1) RETURNING id`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, nil, nil
	}
	if err != nil {
		return 0, nil, nil, err
	}
	jobCtx, cancel := context.WithCancel(ctx)
	s.state.Lock()
	s.current, s.cancel = id, cancel
	s.state.Unlock()
	return id, jobCtx, cancel, nil
}

func (s *Service) setServiceWaiting(v bool) {
	s.state.Lock()
	s.serviceWaiting = v
	s.state.Unlock()
}

type next struct {
	pos, chars                                int
	lang, voice, text, engine, model, errCode string
}

// process makes the sentences of a narration until it is done, fails, or ctx ends (stopped, deleted,
// shutting down).
func (s *Service) process(serverCtx, ctx context.Context, id int64) {
	log := s.log().With("narration", id)
	s.mu.Lock()
	lost, err := s.reconcile(ctx, id)
	s.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	if lost || err != nil {
		log.Warn("narration: audio is missing or cannot be used", "err", err)
		s.fail(serverCtx, id, failureCode(err))
		return
	}
	log.Info("narration started")

	backoff := or(s.RetryMin, 5*time.Second)
	refused, skipped := 0, 0
	// wait for a service that does not answer or is busy, longer every time.
	wait := func(atLeast time.Duration) bool {
		s.setServiceWaiting(true)
		d := max(backoff, atLeast)
		backoff = min(2*backoff, or(s.RetryMax, 5*time.Minute))
		return sleep(ctx, min(d, or(s.RetryMax, 5*time.Minute)))
	}
	for {
		if s.Speech.WaitQuiet(ctx) != nil {
			return
		}
		var n next
		err := s.DB.QueryRowContext(ctx, `SELECT t.pos, t.chars, t.lang, t.voice, t.text, n.engine, n.model
			FROM narration_sentences t JOIN narrations n ON n.id = t.narration_id
			WHERE t.narration_id = ? AND t.state = 'pending' AND n.status = 'running' ORDER BY t.pos LIMIT 1`, id).Scan(
			&n.pos, &n.chars, &n.lang, &n.voice, &n.text, &n.engine, &n.model)
		if errors.Is(err, sql.ErrNoRows) {
			// All made, or the narration is gone with its book.
			if err := db.Exec(ctx, s.DB, `UPDATE narrations SET status = 'done', revision = revision + 1,
				updated_at = datetime('now') WHERE id = ? AND status = 'running'`, id); err != nil {
				log.Error("narration: finishing failed", "err", err)
				return
			}
			s.Sweep(ctx)
			log.Info("narration ended")
			return
		}
		if err != nil {
			if ctx.Err() == nil {
				log.Error("narration: reading the next sentence failed", "err", err)
				s.fail(serverCtx, id, failureCode(err))
			}
			return
		}

		info, err := s.Speech.Voices(ctx, "")
		if err != nil {
			if !wait(0) {
				return
			}
			continue
		}
		if info.Engine != n.engine || info.Model != n.model || !info.Has(n.voice) {
			log.Warn("narration: the voice, engine or model is gone")
			s.fail(ctx, id, errVoice)
			return
		}

		s.setServiceWaiting(false)
		start := time.Now()
		audio, cached, err := s.Speech.SpeakBackground(ctx, info, n.voice, n.lang, n.text)
		elapsed := time.Since(start)
		var busy *speech.BusyError
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, speech.ErrPreempted):
			continue
		case errors.As(err, &busy):
			if !wait(time.Duration(busy.RetryAfter) * time.Second) {
				return
			}
			continue
		case errors.Is(err, speech.ErrUnknownVoice):
			s.fail(ctx, id, errVoice)
			return
		case errors.Is(err, speech.ErrRefused):
			log.Warn("narration: a sentence was refused", "sentence", n.pos, "err", err)
			if refused++; refused < maxRefused {
				if !sleep(ctx, or(s.RefusedDelay, 2*time.Second)) {
					return
				}
				continue
			}
			refused = 0
			if err := s.skip(ctx, id, n); err != nil {
				s.fail(ctx, id, failureCode(err))
				return
			}
			if skipped++; skipped >= maxSkipped {
				s.fail(ctx, id, errService)
				return
			}
			continue
		case err != nil:
			log.Warn("narration: the voice service does not answer", "err", err)
			if !wait(0) {
				return
			}
			continue
		}

		if err := s.record(ctx, id, n, audio); err != nil {
			if ctx.Err() == nil {
				log.Error("narration: keeping audio failed", "err", err)
				s.fail(ctx, id, failureCode(err))
			}
			return
		}
		backoff, refused, skipped = or(s.RetryMin, 5*time.Second), 0, 0
		if cached {
			continue
		}
		// Be gentle on the machine.
		rest := min(elapsed/4, or(s.RestMax, 5*time.Second))
		s.state.Lock()
		s.samples, s.sampleTime, s.sampleChars = s.samples+1, s.sampleTime+elapsed+rest, s.sampleChars+n.chars
		s.state.Unlock()
		if !sleep(ctx, rest) {
			return
		}
	}
}

func failureCode(err error) string {
	if err != nil && (errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) ||
		strings.Contains(err.Error(), "database or disk is full")) {
		return errDisk
	}
	return errFailed
}

func (s *Service) fail(ctx context.Context, id int64, code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	if err := db.Exec(ctx, s.DB, `UPDATE narrations SET status = 'failed', error = ?, updated_at = datetime('now')
		WHERE id = ? AND status = 'running'`, code, id); err != nil {
		s.log().Error("narration: recording a failure failed", "narration", id, "err", err)
		return
	}
	if err := s.forgetText(ctx, id); err != nil {
		s.log().Warn("narration: removing the text failed", "narration", id, "err", err)
	}
}

// record appends the audio of a sentence to the file and then notes where it is. Nothing is kept if the
// narration was stopped or removed meanwhile.
func (s *Service) record(ctx context.Context, id int64, n next, audio []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var end int64
	err := s.DB.QueryRowContext(ctx, `SELECT bytes FROM narrations WHERE id = ? AND status = 'running'`, id).Scan(&end)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.write(id, end, audio); err != nil {
		return err
	}
	err = db.InTx(ctx, s.DB, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE narration_sentences SET state = 'done', text = '', audio_offset = ?, audio_length = ?
			WHERE narration_id = ? AND pos = ? AND state = 'pending'`, end, len(audio), id, n.pos)
		if err != nil {
			return err
		}
		if c, err := res.RowsAffected(); err != nil || c == 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE narrations SET done = done + 1, done_chars = done_chars + ?, bytes = bytes + ?,
			revision = revision + 1, updated_at = datetime('now') WHERE id = ?`, n.chars, len(audio), id)
		return err
	})
	if err != nil {
		_ = os.Truncate(s.path(id), end)
	}
	return err
}

// write puts data at offset end, which becomes the end of the file.
func (s *Service) write(id, end int64, data []byte) error {
	if err := os.MkdirAll(s.dir(), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(s.path(id), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if err = f.Truncate(end); err == nil {
		_, err = f.WriteAt(data, end)
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		_ = f.Truncate(end)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// skip gives up a sentence the service will not speak.
func (s *Service) skip(ctx context.Context, id int64, n next) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return db.InTx(ctx, s.DB, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE narration_sentences SET state = 'skipped', text = ''
			WHERE narration_id = ? AND pos = ? AND state = 'pending'`, id, n.pos)
		if err != nil {
			return err
		}
		if c, err := res.RowsAffected(); err != nil || c == 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE narrations SET done = done + 1, total_chars = total_chars - ?,
			revision = revision + 1, updated_at = datetime('now') WHERE id = ?`, n.chars, id)
		return err
	})
}
