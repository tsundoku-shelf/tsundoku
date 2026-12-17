package library

import (
	"context"
	"database/sql"
	"errors"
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

// Manager runs scans in the background: on request, at startup and periodically.
// At most one scan per library runs at a time; scans of different libraries run in parallel.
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
	return &Manager{Scanner: s, Interval: interval, status: map[int64]*Status{}, ctx: ctx}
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

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		log := m.Scanner.log().With("library", libID)
		log.Info("scan started", "roots", lib.Roots, "force", force)
		var res Result
		var err error
		var carried []int64 // books added by attempts that failed later on; their batches are committed
		for attempt := 1; ; attempt++ {
			res, err = m.Scanner.Scan(m.ctx, lib, Options{
				Force: force,
				Progress: func(p Progress) {
					m.mu.Lock()
					st.Progress = p
					m.mu.Unlock()
				},
			})
			if err == nil {
				res.AddedIDs = append(carried, res.AddedIDs...)
				res.Added += len(carried)
				break
			}
			carried = append(carried, res.AddedIDs...)
			// A scan that ends half-done is not left that way: try again (the scan is incremental, what
			// was written stays). Not for a missing folder or a shutdown, which a retry does not fix.
			if attempt >= scanAttempts || m.ctx.Err() != nil || errors.Is(err, ErrLibraryUnavailable) {
				break
			}
			delay := m.retryDelay() * time.Duration(attempt)
			log.Warn("scan failed, trying again", "err", err, "attempt", attempt, "in", delay)
			select {
			case <-m.ctx.Done():
			case <-time.After(delay):
			}
			m.mu.Lock()
			st.Progress = Progress{Phase: "walking"}
			m.mu.Unlock()
		}
		m.mu.Lock()
		st.Running = false
		st.FinishedAt = time.Now()
		if err != nil {
			st.Error = err.Error()
		} else {
			st.Result = &res
		}
		m.mu.Unlock()
		if err != nil {
			log.Error("scan failed", "err", err)
		} else {
			log.Info("scan finished", "added", res.Added, "updated", res.Updated, "moved", res.Moved,
				"removed", res.Removed, "unchanged", res.Unchanged, "failed", res.Failed, "took", res.Duration)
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
	}()
	return nil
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
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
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
	rows, err := m.Scanner.DB.QueryContext(m.ctx,
		`SELECT path FROM library_paths WHERE library_id = ? ORDER BY position, id`, id)
	if err != nil {
		return lib, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return lib, err
		}
		lib.Roots = append(lib.Roots, p)
	}
	return lib, rows.Err()
}

// ErrLibraryNotFound is returned for unknown library IDs.
var ErrLibraryNotFound = errors.New("library not found")
