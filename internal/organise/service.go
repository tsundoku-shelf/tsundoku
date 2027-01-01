// Package organise brings the files of a managed library in line with its naming template and target
// format: it plans what would change, and on request moves the files and queues their conversions.
// Files of downloads are also renamed by themselves once their metadata is known (Settle).
// See docs/conversion.md.
package organise

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

// Service plans and applies the organisation of libraries. Create it as a struct literal; only DB is
// required.
type Service struct {
	DB *sql.DB
	// DataDir is where series covers live; it lets the apply remove those of series it removes. May be empty.
	DataDir string
	// Gate must be the one the library.Scanner and the conversion service use: files are moved while
	// holding it, so a scan never sees a file half way.
	Gate *library.Gate
	// Convert queues the conversions of an apply. May be nil: nothing is converted then.
	Convert *convert.Service
	// Context ends running applies (they stop after the current file). Default: never.
	Context context.Context
	Log     *slog.Logger
	Now     func() time.Time

	mu    sync.Mutex
	plans map[int64]*Plan
	runs  map[int64]*run
	wg    sync.WaitGroup
	kick  chan struct{} // wakes Run
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func (s *Service) gate() *library.Gate {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Gate == nil {
		s.Gate = &library.Gate{}
	}
	return s.Gate
}

// Wait blocks until running applies have stopped (after Context was cancelled).
func (s *Service) Wait() { s.wg.Wait() }
