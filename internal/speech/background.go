package speech

import (
	"context"
	"errors"
	"time"
)

// Live reading has priority over generating in the background (package narration): a live request that
// is not answered from the cache cancels what is being generated in the background, and nothing new is
// started until no live request has been running or arriving for Quiet.

const defaultQuiet = 45 * time.Second

// ErrPreempted: a live request came first; try again after WaitQuiet.
var ErrPreempted = errors.New("speech: live reading has priority")

func (s *Service) quiet() time.Duration {
	if s.Quiet > 0 {
		return s.Quiet
	}
	return defaultQuiet
}

// startLive counts a live request and cancels the background ones; call the result when it is answered.
func (s *Service) startLive() (done func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.live == 0 {
		s.liveOver = make(chan struct{})
	}
	s.live++
	s.lastLive = s.now()
	for _, cancel := range s.background {
		cancel(ErrPreempted)
	}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.lastLive = s.now()
		if s.live--; s.live == 0 {
			close(s.liveOver)
		}
	}
}

// quietIn says how long background work still has to wait. While live requests run, over is closed when
// the last of them is answered. s.mu is held.
func (s *Service) quietIn() (wait time.Duration, over chan struct{}) {
	if s.live > 0 {
		return s.quiet(), s.liveOver
	}
	if s.lastLive.IsZero() {
		return 0, nil
	}
	return max(s.quiet()-s.now().Sub(s.lastLive), 0), nil
}

// Resume ends the wait after the last live request: somebody who tried a voice and then starts a job is
// done listening. Real listeners ask again within seconds and have priority as before.
func (s *Service) Resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastLive = time.Time{}
}

// Listening reports whether background work has to wait for live reading.
func (s *Service) Listening() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	wait, _ := s.quietIn()
	return wait > 0
}

// WaitQuiet waits until background work may run.
func (s *Service) WaitQuiet(ctx context.Context) error {
	for {
		s.mu.Lock()
		wait, over := s.quietIn()
		s.mu.Unlock()
		if wait == 0 {
			return ctx.Err()
		}
		var timer <-chan time.Time
		if over == nil {
			timer = time.After(wait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-over:
		case <-timer:
		}
	}
}

// SpeakBackground is Speak for work nobody waits for. It is refused or cancelled with ErrPreempted while
// live reading is going on. It reads the cache but does not add to it, so that a whole book does not push
// out the live audio. cached reports that nothing had to be generated.
func (s *Service) SpeakBackground(ctx context.Context, info Info, voice, lang, text string) (audio []byte, cached bool, err error) {
	if audio := s.cache.get(cacheKey(info, voice, lang, text)); audio != nil {
		return audio, true, nil
	}
	run, preempt := context.WithCancelCause(ctx)
	defer preempt(nil)
	s.mu.Lock()
	if wait, _ := s.quietIn(); wait > 0 {
		s.mu.Unlock()
		return nil, false, ErrPreempted
	}
	s.nextBackground++
	id := s.nextBackground
	s.background[id] = preempt
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.background, id)
		s.mu.Unlock()
	}()

	timed, cancel := context.WithTimeout(run, speakTimeout)
	defer cancel()
	audio, err = s.generate(timed, voice, lang, text)
	switch {
	case err == nil:
		return audio, false, nil
	case ctx.Err() != nil:
		return nil, false, ctx.Err()
	case context.Cause(run) == ErrPreempted:
		return nil, false, ErrPreempted
	}
	return nil, false, err
}
