package organise

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsundoku-shelf/tsundoku/internal/convert"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// Status is the state of the last apply of a library.
type Status struct {
	Running bool `json:"running"`
	// Total is the number of steps: one per file to move and one per conversion to queue. Done counts them.
	Total int `json:"total"`
	Done  int `json:"done"`
	// Renamed files were moved; Queued conversions were put in the queue; Converted of them are finished
	// (Failed ones failed). Skipped books were left alone: conflicts, or files that changed meanwhile.
	Renamed   int `json:"renamed"`
	Converted int `json:"converted"`
	Queued    int `json:"queued"`
	Failed    int `json:"failed"`
	Skipped   int `json:"skipped"`
	// Current is the file being worked on, relative to the library folder.
	Current   string `json:"current"`
	Error     string `json:"error"`
	Cancelled bool   `json:"cancelled"`
	// Phase is "planning", "renaming", "queueing" or "done" ("" if nothing ran yet).
	Phase      string    `json:"phase"`
	StartedAt  time.Time `json:"started_at,omitzero"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
}

type run struct {
	mu        sync.Mutex
	st        Status
	cancel    context.CancelFunc
	cancelled bool
	jobsAfter int64 // conversion jobs with a higher id were queued by this apply
}

func (r *run) update(f func(*Status)) {
	r.mu.Lock()
	f(&r.st)
	r.mu.Unlock()
}

// Status returns the state of the last apply of a library, without asking the conversion queue.
func (s *Service) Status(libID int64) Status {
	s.mu.Lock()
	r := s.runs[libID]
	s.mu.Unlock()
	if r == nil {
		return Status{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st
}

// Progress is Status with the outcome of the queued conversions filled in.
func (s *Service) Progress(ctx context.Context, libID int64) (Status, error) {
	st := s.Status(libID)
	s.mu.Lock()
	r := s.runs[libID]
	s.mu.Unlock()
	if r == nil || st.Queued == 0 {
		return st, nil
	}
	r.mu.Lock()
	after := r.jobsAfter
	r.mu.Unlock()
	rows, err := s.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM conversions WHERE library_id = ? AND id > ? GROUP BY status`, libID, after)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return st, err
		}
		switch status {
		case "done", "restored":
			st.Converted += n
		case "failed":
			st.Failed += n
		}
	}
	return st, rows.Err()
}

// Cancel stops a running apply after the file it is working on. It returns false if none runs.
func (s *Service) Cancel(libID int64) bool {
	s.mu.Lock()
	r := s.runs[libID]
	s.mu.Unlock()
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.st.Running {
		return false
	}
	r.cancelled = true
	r.st.Cancelled = true
	r.cancel()
	return true
}

// Start applies the plan of a library in the background: files are moved to their new names first,
// then the conversions are queued. It fails with ErrReadOnly for a library that is not managed and
// ErrRunning if an apply of the library is running.
func (s *Service) Start(ctx context.Context, libID int64) (Status, error) {
	l, err := s.loadLibrary(ctx, libID)
	if err != nil {
		return Status{}, err
	}
	if l.Mode != "managed" {
		return Status{}, ErrReadOnly
	}
	base := s.Context
	if base == nil {
		base = context.Background()
	}
	rctx, cancel := context.WithCancel(base)
	r := &run{cancel: cancel, st: Status{Running: true, Phase: "planning", StartedAt: s.now()}}
	s.mu.Lock()
	if old := s.runs[libID]; old != nil {
		old.mu.Lock()
		running := old.st.Running
		old.mu.Unlock()
		if running {
			s.mu.Unlock()
			cancel()
			return Status{}, ErrRunning
		}
	}
	if s.runs == nil {
		s.runs = map[int64]*run{}
	}
	s.runs[libID] = r
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		defer func() {
			if rec := recover(); rec != nil {
				r.update(func(st *Status) { st.Error = fmt.Sprint("internal error: ", rec) })
			}
			r.update(func(st *Status) {
				st.Running, st.Current, st.Phase, st.FinishedAt = false, "", "done", s.now()
			})
		}()
		if err := s.apply(rctx, r, l); err != nil && !errors.Is(err, context.Canceled) {
			s.log().Error("organise failed", "library", l.ID, "err", err)
			r.update(func(st *Status) { st.Error = err.Error() })
		}
	}()
	return s.Status(libID), nil
}

const batchSize = 50

func (s *Service) apply(ctx context.Context, r *run, l libInfo) error {
	log := s.log().With("library", l.ID)
	plan, err := s.compute(ctx, l, nil)
	if err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.plans, l.ID) // the files are about to change
	s.mu.Unlock()

	var work []*Item
	steps := 0
	for i := range plan.Items {
		it := &plan.Items[i]
		if it.Kind == KindConflict {
			continue
		}
		work = append(work, it)
		if it.renameTo != it.From {
			steps++
		}
		if it.Kind == KindConvert {
			steps++
		}
	}
	r.update(func(st *Status) { st.Total, st.Skipped, st.Phase = steps, plan.Counts.Conflict, "renaming" })
	log.Info("organise started", "rename", plan.Counts.Rename, "convert", plan.Counts.Convert, "conflict", plan.Counts.Conflict)

	// 1. Moves, in batches under the library lock.
	failed := map[int64]bool{}
	sources := map[string]bool{} // folders files were moved out of
	mu := s.gate().For(l.ID)
	for i := 0; i < len(work) && ctx.Err() == nil; i += batchSize {
		func() {
			mu.Lock()
			defer mu.Unlock()
			for _, it := range work[i:min(i+batchSize, len(work))] {
				if ctx.Err() != nil {
					return
				}
				if it.renameTo == it.From {
					continue
				}
				r.update(func(st *Status) { st.Current = it.From })
				if err := s.move(ctx, l, it); err != nil {
					log.Warn("organise: not moved", "book", it.BookID, "from", it.From, "err", err)
					failed[it.BookID] = true
					r.update(func(st *Status) { st.Skipped++; st.Done++; st.Error = err.Error() })
					continue
				}
				sources[filepath.Dir(filepath.Join(it.root, filepath.FromSlash(it.From)))] = true
				r.update(func(st *Status) { st.Renamed++; st.Done++ })
			}
		}()
	}
	// Whatever was moved is moved: folders keep their sidecar files, empty ones go.
	if len(sources) > 0 {
		mu.Lock()
		s.tidy(ctx, l, plan, sources)
		mu.Unlock()
	}
	// Series that lost their books to the move, and author-named ones whose books did not need to move.
	if l.Kind == library.KindBook {
		if _, _, err := library.RepairAuthorSeries(ctx, s.DB, s.DataDir, l.ID); err != nil {
			log.Warn("organise: author series not cleaned up", "err", err)
		}
		if _, err := library.RemoveEmptySeries(ctx, s.DB, s.DataDir, l.ID); err != nil {
			log.Warn("organise: empty series not removed", "err", err)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	// 2. Conversions, through the queue of stage 1. They run in the background after this returns.
	r.update(func(st *Status) { st.Phase = "queueing" })
	if s.Convert != nil {
		var after int64
		_ = s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM conversions`).Scan(&after)
		r.mu.Lock()
		r.jobsAfter = after
		r.mu.Unlock()
	}
	for _, it := range work {
		if it.Kind != KindConvert {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.update(func(st *Status) { st.Current = it.renameTo })
		if failed[it.BookID] || s.Convert == nil {
			r.update(func(st *Status) { st.Skipped++; st.Done++ })
			continue
		}
		_, err := s.Convert.EnqueueBook(ctx, it.BookID)
		switch {
		case err == nil, errors.Is(err, convert.ErrActive):
			r.update(func(st *Status) { st.Queued++; st.Done++ })
		case errors.Is(err, convert.ErrNotNeeded), errors.Is(err, convert.ErrNotFound):
			r.update(func(st *Status) { st.Skipped++; st.Done++ })
		default:
			return err
		}
	}
	log.Info("organise finished")
	return nil
}

// move renames one book's file and updates its row. The row is updated first inside a transaction
// that is committed only when the rename worked: a crash in between leaves the database as it was and
// the file under its new name, which the next scan recognises by its hash as a moved book.
func (s *Service) move(ctx context.Context, l libInfo, it *Item) error {
	src := filepath.Join(it.root, filepath.FromSlash(it.From))
	dst := filepath.Join(it.root, filepath.FromSlash(it.renameTo))
	if !within(it.root, src) || !within(it.root, dst) {
		return errors.New("path outside the library")
	}
	st, err := os.Lstat(src)
	if err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("source is gone: %v", err)
	}
	if dt, err := os.Lstat(dst); err == nil && !os.SameFile(st, dt) {
		return errors.New("target exists")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if it.auto { // inside the transaction, so no conversion can be queued in between
		var busy bool
		if err := tx.QueryRowContext(ctx, `SELECT `+busyBook+` FROM books b WHERE b.id = ?`, it.BookID).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return errors.New("the book is busy")
		}
	}
	// named_path follows a file Tsundoku named (the right-hand side sees the old path).
	res, err := tx.ExecContext(ctx, `UPDATE books SET path = ?1, named_path = CASE WHEN named_path = path THEN ?1 ELSE named_path END
		WHERE id = ?2 AND path = ?3 AND library_id = ?4`, dst, it.BookID, src, l.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("the book changed meanwhile")
	}
	if it.auto { // the original of a converted file can still be put back, now next to its new name
		if _, err := tx.ExecContext(ctx, `UPDATE conversions SET output_path = ?1,
			source_path = CASE WHEN source_path = output_path THEN ?1 ELSE ?2 || substr(source_path, ?3) END
			WHERE book_id = ?4 AND status = 'done' AND output_path = ?5`,
			dst, strings.TrimSuffix(dst, fileExt(dst)), utf8.RuneCountInString(strings.TrimSuffix(src, fileExt(src)))+1, it.BookID, src); err != nil {
			return err
		}
	}
	if it.dropSeries {
		// The series was only the author's folder: the book is a standalone one.
		if _, err := tx.ExecContext(ctx, `UPDATE books SET series_id = NULL, number = NULL WHERE id = ?`, it.BookID); err != nil {
			return err
		}
	}
	if err := os.Rename(src, dst); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		_ = os.Rename(dst, src)
		return err
	}
	return nil
}

// within reports whether p is strictly inside root.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// junk are files that make a folder look non-empty without being of any use.
var junk = map[string]bool{".DS_Store": true, "Thumbs.db": true, "desktop.ini": true}

func isJunk(name string) bool { return junk[name] || strings.HasPrefix(name, "._") }

// tidy moves the sidecar files of folders whose books all moved along, updates the series folders in
// the database and removes folders that became empty. Nothing outside the library folders is touched.
func (s *Service) tidy(ctx context.Context, l libInfo, plan *Plan, sources map[string]bool) {
	log := s.log().With("library", l.ID)
	// Deepest folders first: a series folder before its author folder.
	moves := append([]dirMove(nil), plan.dirMoves...)
	sort.Slice(moves, func(i, j int) bool {
		return strings.Count(moves[i].From, "/") > strings.Count(moves[j].From, "/")
	})
	for _, m := range moves {
		if ctx.Err() != nil {
			return
		}
		from := filepath.Join(m.Root, filepath.FromSlash(m.From))
		to := filepath.Join(m.Root, filepath.FromSlash(m.To))
		if !within(m.Root, from) || !within(m.Root, to) {
			continue
		}
		if st, err := os.Stat(to); err != nil || !st.IsDir() || hasMedia(from) {
			continue // nothing arrived there, or books are still in the old folder
		}
		entries, _ := os.ReadDir(from)
		for _, e := range entries {
			if !e.Type().IsRegular() || isJunk(e.Name()) || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			dst := filepath.Join(to, e.Name())
			if _, err := os.Lstat(dst); err == nil {
				continue
			}
			if err := os.Rename(filepath.Join(from, e.Name()), dst); err != nil {
				log.Warn("organise: sidecar not moved", "file", e.Name(), "err", err)
				continue
			}
		}
		// The series that lived in the old folder lives in the new one.
		if _, err := s.DB.ExecContext(ctx, `
			UPDATE OR IGNORE series SET scan_key = ?, folder = ?
			WHERE library_id = ? AND scan_key = ? AND folder = ?`,
			m.To, to, l.ID, m.From, from); err != nil {
			log.Warn("organise: series folder not updated", "from", m.From, "err", err)
		}
	}

	// Empty folders, deepest first, each library folder as the limit.
	var dirs []string
	for d := range sources {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	seen := map[string]bool{}
	for _, d := range dirs {
		for _, root := range l.Roots {
			for cur := d; within(root, cur) && !seen[cur]; cur = filepath.Dir(cur) {
				seen[cur] = true
				if !removeIfEmpty(cur) {
					break
				}
			}
		}
	}
}

// hasMedia reports whether a folder, or one below it, holds a book file.
func hasMedia(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipDir
		}
		if !d.IsDir() && media.DetectFormat(d.Name()) != "" {
			found = true
		}
		return nil
	})
	return found
}

// removeIfEmpty removes a folder that holds nothing or only junk and reports whether it is gone.
func removeIfEmpty(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() || !isJunk(e.Name()) {
			return false
		}
	}
	for _, e := range entries {
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
	return os.Remove(dir) == nil
}
