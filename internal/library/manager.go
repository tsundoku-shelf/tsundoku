package library

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// ErrScanRunning is returned when a scan of the same library is already in progress.
var ErrScanRunning = errors.New("a scan of this library is already running")

// Status is the scan state of one library, as shown in the UI.
type Status struct {
	Running    bool      `json:"running"`
	Progress   Progress  `json:"progress"`
	StartedAt  time.Time `json:"started_at,omitzero"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
	Result     *Result   `json:"result,omitempty"`
	Error      string    `json:"error,omitempty"`
}

// SeriesStatus is the state of the scan of one series.
type SeriesStatus struct {
	Status
	// NewVolumes is the number of books in the series after the scan that were not in it when it was asked for.
	NewVolumes int `json:"new_volumes"`
}

// Manager runs scans in the background: on request, at startup and periodically.
// Scans of one library, of the whole library or of one of its series, never overlap; scans of different
// libraries run in parallel.
type Manager struct {
	Scanner  *Scanner
	Interval time.Duration // periodic rescan of all libraries; 0 disables it
	// AfterScan, if set, is called after every successful scan, e.g. to queue metadata lookups for
	// what the scan added. It runs in the scan's goroutine; Wait waits for it.
	AfterScan func(ctx context.Context, libID int64)
	// OnAdded, if set, is called after a successful scan with the IDs of the books it added, e.g. to queue
	// format conversions. It is not called for the first scan of a library (its existing collection is
	// not "new") nor when nothing was added. It runs in the scan's goroutine, before AfterScan.
	OnAdded func(ctx context.Context, libID int64, bookIDs []int64)

	// RetryDelay is the wait before a failed scan is tried again (multiplied by the attempt); default 5 s.
	RetryDelay time.Duration

	mu     sync.Mutex
	status map[int64]*Status
	series map[int64]*SeriesStatus
	locks  map[int64]chan struct{} // per library, held during a scan
	wg     sync.WaitGroup
	ctx    context.Context
}

// scanAttempts is how often a failed scan is run before it is given up (and reported as failed).
const scanAttempts = 4

func (m *Manager) retryDelay() time.Duration {
	if m.RetryDelay > 0 {
		return m.RetryDelay
	}
	return 5 * time.Second
}

// NewManager creates a Manager. Scans started through it are cancelled when ctx ends.
func NewManager(ctx context.Context, s *Scanner, interval time.Duration) *Manager {
	return &Manager{Scanner: s, Interval: interval, status: map[int64]*Status{},
		series: map[int64]*SeriesStatus{}, locks: map[int64]chan struct{}{}, ctx: ctx}
}

// Start begins a scan of the library in the background.
func (m *Manager) Start(libID int64, force bool) error {
	lib, err := m.loadLibrary(libID)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if st := m.status[libID]; st != nil && st.Running {
		m.mu.Unlock()
		return ErrScanRunning
	}
	st := &Status{Running: true, StartedAt: time.Now(), Progress: Progress{Phase: "walking"}}
	m.status[libID] = st
	m.mu.Unlock()

	lock, locked := m.tryLock(libID)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		log := m.Scanner.log().With("library", libID)
		var res Result
		err := m.waitLock(lock, locked) // a series scan may be running
		if err == nil {
			log.Info("scan started", "roots", lib.Roots, "force", force)
			res, err = m.scanWithRetries(log, lib, Options{
				Force: force,
				Progress: func(p Progress) {
					m.mu.Lock()
					st.Progress = p
					m.mu.Unlock()
				},
			})
			<-lock
		}
		m.mu.Lock()
		st.finish(res, err)
		m.mu.Unlock()
		m.afterScan(log, libID, res, err)
	}()
	return nil
}

// StartSeries begins a scan of the folders of one series in the background (see Options.SeriesID). While
// another scan of the library runs it waits for it. ErrScanRunning means this series is being scanned already.
func (m *Manager) StartSeries(libID, seriesID int64) error {
	lib, err := m.loadLibrary(libID)
	if err != nil {
		return err
	}
	var found int
	if err := m.Scanner.DB.QueryRowContext(m.ctx, `SELECT COUNT(*) FROM series WHERE id = ? AND library_id = ?`,
		seriesID, libID).Scan(&found); err != nil {
		return err
	}
	if found == 0 {
		return ErrSeriesNotFound
	}
	before, err := m.seriesBooks(seriesID)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if st := m.series[seriesID]; st != nil && st.Running {
		m.mu.Unlock()
		return ErrScanRunning
	}
	lock, locked := m.lockOf(libID), false
	select {
	case lock <- struct{}{}:
		locked = true
	default:
	}
	st := &SeriesStatus{Status: Status{Running: true, StartedAt: time.Now(), Progress: Progress{Phase: "walking"}}}
	if !locked {
		st.Progress.Phase = "waiting"
	}
	m.series[seriesID] = st
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		log := m.Scanner.log().With("library", libID, "series", seriesID)
		progress := func(p Progress) {
			m.mu.Lock()
			st.Progress = p
			m.mu.Unlock()
		}
		var res Result
		added := 0
		err := m.waitLock(lock, locked)
		if err == nil {
			progress(Progress{Phase: "walking"})
			log.Info("series scan started")
			res, err = m.scanWithRetries(log, lib, Options{SeriesID: seriesID, Progress: progress})
			after, aerr := m.seriesBooks(seriesID)
			<-lock
			for id := range after {
				if !before[id] {
					added++
				}
			}
			if err == nil {
				err = aerr
			}
		}
		m.mu.Lock()
		st.NewVolumes = added
		st.finish(res, err)
		m.mu.Unlock()
		m.afterScan(log, libID, res, err)
	}()
	return nil
}

// SeriesStatus returns a copy of the scan state of a series; the zero value if it was never scanned.
func (m *Manager) SeriesStatus(seriesID int64) SeriesStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.series[seriesID]; st != nil {
		return *st
	}
	return SeriesStatus{}
}

func (m *Manager) seriesBooks(seriesID int64) (map[int64]bool, error) {
	rows, err := m.Scanner.DB.QueryContext(m.ctx, `SELECT id FROM books WHERE series_id = ?`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// lockOf returns the scan lock of a library; m.mu must be held.
func (m *Manager) lockOf(libID int64) chan struct{} {
	l := m.locks[libID]
	if l == nil {
		l = make(chan struct{}, 1)
		m.locks[libID] = l
	}
	return l
}

// tryLock takes the scan lock of a library if it is free.
func (m *Manager) tryLock(libID int64) (chan struct{}, bool) {
	m.mu.Lock()
	lock := m.lockOf(libID)
	m.mu.Unlock()
	select {
	case lock <- struct{}{}:
		return lock, true
	default:
		return lock, false
	}
}

// waitLock takes the scan lock, unless the caller holds it already. It gives up when the manager is shut down.
func (m *Manager) waitLock(lock chan struct{}, locked bool) error {
	if locked {
		return nil
	}
	select {
	case lock <- struct{}{}:
		return nil
	case <-m.ctx.Done():
		return m.ctx.Err()
	}
}

// scanWithRetries runs a scan and tries it again when it fails half-done.
func (m *Manager) scanWithRetries(log *slog.Logger, lib Library, opt Options) (Result, error) {
	var carried []int64 // books added by attempts that failed later on; their batches are committed
	for attempt := 1; ; attempt++ {
		res, err := m.Scanner.Scan(m.ctx, lib, opt)
		if err == nil {
			res.AddedIDs = append(carried, res.AddedIDs...)
			res.Added += len(carried)
			return res, nil
		}
		carried = append(carried, res.AddedIDs...)
		// A scan that ends half-done is not left that way: try again (the scan is incremental, what
		// was written stays). Not for a missing folder or a shutdown, which a retry does not fix.
		if attempt >= scanAttempts || m.ctx.Err() != nil || errors.Is(err, ErrLibraryUnavailable) || errors.Is(err, ErrSeriesNotFound) {
			return res, err
		}
		delay := m.retryDelay() * time.Duration(attempt)
		log.Warn("scan failed, trying again", "err", err, "attempt", attempt, "in", delay)
		select {
		case <-m.ctx.Done():
		case <-time.After(delay):
		}
		opt.Progress(Progress{Phase: "walking"})
	}
}

// finish records the end of a scan.
func (st *Status) finish(res Result, err error) {
	st.Running = false
	st.FinishedAt = time.Now()
	if err != nil {
		st.Error = err.Error()
	} else {
		st.Result = &res
	}
}

// afterScan logs the outcome of a scan and, if it succeeded, does the work that follows one.
func (m *Manager) afterScan(log *slog.Logger, libID int64, res Result, err error) {
	if err != nil {
		log.Error("scan failed", "err", err)
		return
	}
	log.Info("scan finished", "added", res.Added, "updated", res.Updated, "moved", res.Moved,
		"removed", res.Removed, "unchanged", res.Unchanged, "failed", res.Failed, "unreadable", res.Unreadable, "took", res.Duration)
	// Authors the scan created in another word order than an existing one are merged (cheap if there are none).
	if n, err := UnifyAuthorOrder(m.ctx, m.Scanner.DB, m.Scanner.DataDir); err != nil && m.ctx.Err() == nil {
		log.Warn("unifying author names failed", "err", err)
	} else if n > 0 {
		log.Info("authors unified", "merged", n)
	}
	if m.OnAdded != nil && !res.Initial && len(res.AddedIDs) > 0 {
		m.OnAdded(m.ctx, libID, res.AddedIDs)
	}
	if m.AfterScan != nil {
		m.AfterScan(m.ctx, libID)
	}
}

// ScanNow scans a library and returns when the scan, and what AfterScan queued, is done. A scan that
// is already running is waited for first (it may have walked the folder before the new file arrived),
// then a new one is started. The scan is incremental, so this costs little on a library that has not
// changed.
func (m *Manager) ScanNow(ctx context.Context, libID int64) error {
	for {
		err := m.Start(libID, false)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrScanRunning) {
			return err
		}
		if err := m.sleep(ctx); err != nil {
			return err
		}
	}
	for {
		st := m.Status(libID)
		if !st.Running {
			if st.Error != "" {
				return errors.New(st.Error)
			}
			return nil
		}
		if err := m.sleep(ctx); err != nil {
			return err
		}
	}
}

func (m *Manager) sleep(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-m.ctx.Done():
		return m.ctx.Err()
	case <-time.After(40 * time.Millisecond):
		return nil
	}
}

// Status returns a copy of the scan state of a library.
func (m *Manager) Status(libID int64) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.status[libID]; st != nil {
		c := *st
		return c
	}
	return Status{}
}

// Wait blocks until all running scans have finished.
func (m *Manager) Wait() { m.wg.Wait() }

// Run scans all libraries once and then every Interval until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	m.scanAll()
	if m.Interval <= 0 {
		return
	}
	t := time.NewTicker(m.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.scanAll()
		}
	}
}

func (m *Manager) scanAll() {
	rows, err := m.Scanner.DB.QueryContext(m.ctx, `SELECT id FROM libraries ORDER BY id`)
	if err != nil {
		m.Scanner.log().Error("list libraries", "err", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			m.Scanner.log().Error("list libraries", "err", err)
			continue
		}
		ids = append(ids, id)
	}
	rows.Close()
	// Scans do not depend on each other, so those listed before an error still start.
	if err := rows.Err(); err != nil {
		m.Scanner.log().Error("list libraries", "err", err)
	}
	for _, id := range ids {
		if err := m.Start(id, false); err != nil && !errors.Is(err, ErrScanRunning) {
			m.Scanner.log().Error("start scan", "library", id, "err", err)
		}
	}
}

func (m *Manager) loadLibrary(id int64) (Library, error) {
	lib := Library{ID: id}
	var kind string
	err := m.Scanner.DB.QueryRowContext(m.ctx, `SELECT root_path, kind FROM libraries WHERE id = ?`, id).
		Scan(&lib.Root, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return lib, ErrLibraryNotFound
	}
	if err != nil {
		return lib, err
	}
	lib.Kind = Kind(kind)
	lib.Roots, err = Roots(m.ctx, m.Scanner.DB, id)
	return lib, err
}

// ErrLibraryNotFound is returned for unknown library IDs.
var ErrLibraryNotFound = errors.New("library not found")
