package organise

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

// Naming the files of downloads after their import: the importer names a file from what the request
// knows, the metadata lookup fills in the rest later. Settle renames such files (never converts them)
// until their name has settled. Only files Tsundoku named itself (books.named_path) are ever moved.

const (
	settleEvery  = 30 * time.Second
	settleWindow = 10 * time.Minute // lookups queued late and title localisation still change names
	settleGiveUp = 24 * time.Hour
)

// Kick makes Run do a pass now. It never blocks and is safe on a nil Service.
func (s *Service) Kick() {
	if s == nil {
		return
	}
	select {
	case s.wakeSettle() <- struct{}{}:
	default:
	}
}

func (s *Service) wakeSettle() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kick == nil {
		s.kick = make(chan struct{}, 1)
	}
	return s.kick
}

// Run settles names until ctx is done.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(settleEvery)
	defer t.Stop()
	for ctx.Err() == nil {
		if err := s.Settle(ctx); err != nil && ctx.Err() == nil {
			s.log().Warn("organise: naming imported files failed", "err", err)
		}
		select {
		case <-ctx.Done():
		case <-t.C:
		case <-s.wakeSettle():
		}
	}
}

// Settle makes one pass over all libraries with imported books whose name is not settled yet.
func (s *Service) Settle(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT library_id FROM books WHERE naming_since IS NOT NULL`)
	if err != nil {
		return err
	}
	var libs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		libs = append(libs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var errs []error
	for _, id := range libs {
		if s.Status(id).Running {
			continue // a manual organise is at it
		}
		if err := s.settleLibrary(ctx, id); err != nil {
			errs = append(errs, fmt.Errorf("library %d: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// lookupOf matches the lookup jobs of a book (b) and of its series.
const lookupOf = `SELECT 1 FROM metadata_jobs j WHERE j.kind != 'writeback'
	AND ((j.target_type = 'book' AND j.target_id = b.id) OR (j.target_type = 'series' AND j.target_id = b.series_id))`

// busyBook is true for a book (b) that must not be renamed now.
const busyBook = `(EXISTS (SELECT 1 FROM conversions c WHERE c.book_id = b.id AND c.status IN ('queued', 'running'))
	OR EXISTS (SELECT 1 FROM metadata_jobs w WHERE w.kind = 'writeback' AND w.state = 'running' AND w.target_type = 'book' AND w.target_id = b.id)
	OR EXISTS (` + lookupOf + ` AND (j.state = 'running' OR (j.state = 'queued' AND j.attempts = 0))))`

// namingBook is a book whose name is pending, or a series mate of one.
type namingBook struct {
	id             int64
	series         sql.NullInt64
	folder         string // folder of the series, "" if none
	path           string
	own            bool // Tsundoku gave the file its name and nobody moved it since
	since          sql.NullInt64
	busy, retrying bool
}

func (s *Service) namingBooks(ctx context.Context, libID int64) ([]namingBook, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT b.id, b.series_id, COALESCE(s.folder, ''), b.path, COALESCE(b.named_path = b.path, 0), b.naming_since,
		       `+busyBook+`, EXISTS (`+lookupOf+` AND j.state = 'queued' AND j.attempts > 0)
		FROM books b LEFT JOIN series s ON s.id = b.series_id
		WHERE b.library_id = ?1 AND (b.naming_since IS NOT NULL
		      OR b.series_id IN (SELECT series_id FROM books WHERE library_id = ?1 AND naming_since IS NOT NULL))`, libID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []namingBook
	for rows.Next() {
		var b namingBook
		if err := rows.Scan(&b.id, &b.series, &b.folder, &b.path, &b.own, &b.since, &b.busy, &b.retrying); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// settleFilter limits a plan to the books Settle may move.
type settleFilter struct {
	movable map[int64]bool
	stay    map[int64]bool // movable books that only get a new file name, not another folder
}

// newSettleFilter: movable are the pending books that are ready, and their series mates Tsundoku named.
// A series with other books in its folder is not split: those in that folder stay in it.
func newSettleFilter(books []namingBook) settleFilter {
	f := settleFilter{movable: map[int64]bool{}, stay: map[int64]bool{}}
	ready := map[int64]bool{} // series with a ready book
	for _, b := range books {
		if b.since.Valid && !b.busy && b.series.Valid {
			ready[b.series.Int64] = true
		}
	}
	for _, b := range books {
		if b.own && !b.busy && (b.since.Valid || (b.series.Valid && ready[b.series.Int64])) {
			f.movable[b.id] = true
		}
	}
	inFolder := func(b namingBook) bool { return b.folder != "" && within(b.folder, filepath.Clean(b.path)) }
	shared := map[int64]bool{}
	for _, b := range books {
		if !f.movable[b.id] && b.series.Valid && inFolder(b) {
			shared[b.series.Int64] = true
		}
	}
	for _, b := range books {
		if f.movable[b.id] && b.series.Valid && shared[b.series.Int64] && inFolder(b) {
			f.stay[b.id] = true
		}
	}
	return f
}

func (s *Service) settleLibrary(ctx context.Context, libID int64) error {
	mu := s.gate().For(libID)
	mu.Lock()
	defer mu.Unlock()
	// Read under the lock: the library may have become read-only while waiting for it.
	l, err := s.loadLibrary(ctx, libID)
	if err != nil {
		return err
	}
	now := s.now()
	books, err := s.namingBooks(ctx, libID)
	if err != nil {
		return err
	}
	conflicts := map[int64]Item{}
	if f := newSettleFilter(books); l.Mode == "managed" && len(f.movable) > 0 {
		if err := s.settleMoves(ctx, l, f, conflicts); err != nil {
			return err
		}
	}
	for _, b := range books {
		if !b.since.Valid {
			continue
		}
		age := now.Sub(time.Unix(b.since.Int64, 0))
		if age < settleGiveUp && (b.busy || b.retrying || age < settleWindow) {
			continue
		}
		if it, ok := conflicts[b.id]; ok {
			s.log().Info("organise: imported file keeps its name", "book", b.id, "from", it.From, "to", it.To, "reason", it.ConflictReason)
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE books SET naming_since = NULL WHERE id = ? AND naming_since = ?`, b.id, b.since.Int64); err != nil {
			return err
		}
	}
	return nil
}

// settleMoves renames the movable books. The caller holds the library lock.
func (s *Service) settleMoves(ctx context.Context, l libInfo, f settleFilter, conflicts map[int64]Item) error {
	plan, err := s.compute(ctx, l, &f)
	if err != nil {
		return err
	}
	sources := map[string]bool{}
	for i := range plan.Items {
		it := &plan.Items[i]
		if it.Kind == KindConflict {
			conflicts[it.BookID] = *it
			continue
		}
		if it.renameTo == it.From || ctx.Err() != nil {
			continue
		}
		// A series named like its author is left to Organise and the scan: no series is changed here.
		it.dropSeries, it.auto = false, true
		if err := s.move(ctx, l, it); err != nil {
			s.log().Warn("organise: imported file not renamed", "book", it.BookID, "from", it.From, "err", err)
			continue
		}
		s.log().Info("organise: imported file renamed", "book", it.BookID, "from", it.From, "to", it.renameTo)
		sources[filepath.Dir(filepath.Join(it.root, filepath.FromSlash(it.From)))] = true
	}
	if len(sources) > 0 {
		s.mu.Lock()
		delete(s.plans, l.ID) // the files changed
		s.mu.Unlock()
		s.tidy(ctx, l, plan, sources)
	}
	return ctx.Err()
}
