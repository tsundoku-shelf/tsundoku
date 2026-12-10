package requests

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

const timeFmt = "2006-01-02 15:04:05"

func fmtTime(t time.Time) string { return t.UTC().Format(timeFmt) }

// Retry times of a search that found nothing: every 6 hours at first, then doubling up to a day.
const (
	RetryBase = 6 * time.Hour
	RetryMax  = 24 * time.Hour
	// RetryService is the wait after a failure that is not about the request: Prowlarr or the client
	// cannot be reached, nothing is set up.
	RetryService = 15 * time.Minute
)

// RetryDelay is the wait before the search after attempts searches that found nothing (1 or more).
func RetryDelay(attempts int) time.Duration {
	d := RetryBase
	for i := 1; i < attempts && d < RetryMax; i++ {
		d *= 2
	}
	return min(d, RetryMax)
}

// Details the worker writes; the web UI shows translations for them.
const (
	DetailNoRelease      = "no suitable release"
	DetailNoProwlarr     = "Prowlarr is not configured"
	DetailProwlarrDown   = "Prowlarr is not reachable"
	DetailNoClient       = "no download client set up for"
	DetailClientDown     = "download client is not reachable"
	DetailClientRemoved  = "the download client was removed"
	DetailItemGone       = "the download is gone from the client"
	DetailClientError    = "the download client reports an error"
	DetailNotListed      = "the download client does not list the download"
	DetailGrabFailed     = "the download client did not accept the release"
	DetailDownloadFailed = "download failed"
)

// Due returns the requests the worker should search for: approved ones, and those searching whose
// next try has come.
func (s *Store) Due(ctx context.Context, now time.Time, limit int) ([]*Request, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+requestCols+requestFrom+`
		WHERE r.status = 'approved' OR (r.status = 'searching' AND (r.next_search_at IS NULL OR r.next_search_at <= ?))
		ORDER BY r.id LIMIT ?`, fmtTime(now), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Request
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Downloading returns the requests whose download the poller follows.
func (s *Store) Downloading(ctx context.Context) ([]*Request, error) {
	return s.query(ctx, `r.status = 'downloading'`)
}

// SearchDone records a search without a grab: the request waits in "searching" with the reason and,
// unless next is zero, the time of the next try. A search that found nothing counts as an attempt;
// one that could not run (service) does not.
func (s *Store) SearchDone(ctx context.Context, id int64, detail string, now, next time.Time, countAttempt bool) error {
	attempts := ""
	if countAttempt {
		attempts = ", search_attempts = search_attempts + 1"
	}
	var nx any
	if !next.IsZero() {
		nx = fmtTime(next)
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE requests SET status = 'searching', status_detail = ?, last_search_at = ?,
		next_search_at = ?, updated_at = datetime('now')`+attempts+` WHERE id = ? AND status IN ('approved', 'searching')`,
		clip(detail), fmtTime(now), nx, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrConflict
	}
	return nil
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 500 {
		return string(r[:500])
	}
	return s
}

// Grabbed is what is stored when a release has been handed to a client.
type Grabbed struct {
	ReleaseTitle string
	Indexer      string
	Protocol     string
	Size         int64
	ClientID     int64
	ClientItemID string // "" if the client did not tell; the poller finds the download by its name
	At           time.Time
	GUID         string // the indexer's ID of the release
	Addr         string // the address handed to the client; only its hash is stored
}

// addrHash is what is stored of a download address: it can carry an API key.
func addrHash(addr string) string {
	if addr == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(addr))
	return hex.EncodeToString(sum[:])
}

// ReleaseTaken tells whether another request than id has grabbed the release and still has it (it is
// downloading, importing or available): same indexer GUID, same download address, or, when neither is
// known, the same release name.
func (s *Store) ReleaseTaken(ctx context.Context, id int64, rel Release) (bool, error) {
	hash := addrHash(downloadAddress(rel))
	rows, err := s.DB.QueryContext(ctx, `SELECT release_title, release_guid, release_addr FROM requests
		WHERE id <> ? AND release_title <> '' AND status IN ('downloading', 'importing', 'available')`, id)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	name := strings.Join(fold(trimExt(rel.Title)), " ")
	for rows.Next() {
		var title, guid, addr string
		if err := rows.Scan(&title, &guid, &addr); err != nil {
			return false, err
		}
		switch {
		case guid != "" && rel.GUID != "" && guid == rel.GUID:
			return true, nil
		case addr != "" && hash != "" && addr == hash:
			return true, nil
		case (guid == "" || rel.GUID == "") && (addr == "" || hash == "") && name != "" && name == strings.Join(fold(trimExt(title)), " "):
			return true, nil
		}
	}
	return false, rows.Err()
}

// MarkGrabbed moves a request from one of the states in from to "downloading". ErrConflict if it
// is in another state.
func (s *Store) MarkGrabbed(ctx context.Context, id int64, from []Status, g Grabbed) (*Request, error) {
	args := []any{g.ReleaseTitle, g.Indexer, g.Protocol, g.Size, g.ClientID, g.ClientItemID, fmtTime(g.At), g.GUID, addrHash(g.Addr), id}
	args = append(args, statusArgs(from)...)
	res, err := s.DB.ExecContext(ctx, `UPDATE requests SET status = 'downloading', status_detail = '', next_search_at = NULL,
		release_title = ?, release_indexer = ?, release_protocol = ?, release_size = ?, client_id = ?, client_item_id = ?,
		grabbed_at = ?, release_guid = ?, release_addr = ?, download_state = 'queued', download_progress = 0, download_speed = 0, download_eta = -1,
		download_path = '', updated_at = datetime('now') WHERE id = ? AND status IN `+placeholders(len(from)), args...)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.Request(ctx, id); err != nil {
			return nil, err
		}
		return nil, ErrConflict
	}
	return s.Request(ctx, id)
}

// SetItemID stores the ID a client gave the download, once the poller has found it.
func (s *Store) SetItemID(ctx context.Context, id int64, itemID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE requests SET client_item_id = ? WHERE id = ? AND status = 'downloading'`, itemID, id)
	return err
}

// Progress is what the poller saw.
type Progress struct {
	State    State
	Fraction float64
	Speed    int64
	ETA      int64
	Detail   string // status detail; "" clears it
}

// SetProgress stores the progress of a request that is downloading.
func (s *Store) SetProgress(ctx context.Context, id int64, p Progress) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE requests SET download_state = ?, download_progress = ?, download_speed = ?,
		download_eta = ?, status_detail = ?, updated_at = datetime('now') WHERE id = ? AND status = 'downloading'`,
		string(p.State), min(max(p.Fraction, 0), 1), max(p.Speed, 0), p.ETA, clip(p.Detail), id)
	return err
}

// SetDetail changes the status detail of a request that is downloading, if it changed.
func (s *Store) SetDetail(ctx context.Context, id int64, detail string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE requests SET status_detail = ?, download_speed = 0, download_eta = -1
		WHERE id = ? AND status = 'downloading' AND status_detail <> ?`, clip(detail), id, clip(detail))
	return err
}

// Complete moves a finished download to "importing" with the path of its files on this machine.
func (s *Store) Complete(ctx context.Context, id int64, path string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE requests SET status = 'importing', status_detail = '', download_state = 'completed',
		download_progress = 1, download_speed = 0, download_eta = 0, download_path = ?, updated_at = datetime('now')
		WHERE id = ? AND status = 'downloading'`, path, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrConflict
	}
	return nil
}

// Fail marks a download as failed.
func (s *Store) Fail(ctx context.Context, id int64, detail string) error {
	_, err := s.Transition(ctx, id, []Status{StatusDownloading, StatusImporting}, StatusFailed, nil, detail)
	if err == ErrConflict {
		return nil
	}
	return err
}

// ReleaseGrab forgets the release and the client item of a request and moves it to the state to
// ("approved": search again; "cancelled"). It works from downloading and importing.
func (s *Store) ReleaseGrab(ctx context.Context, id int64, to Status) (*Request, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE requests SET status = ?, status_detail = '', search_attempts = 0, next_search_at = NULL,
		release_title = '', release_indexer = '', release_protocol = '', release_size = 0, release_guid = '', release_addr = '', client_id = NULL, client_item_id = '',
		grabbed_at = NULL, download_state = '', download_progress = 0, download_speed = 0, download_eta = -1, download_path = '',
		updated_at = datetime('now') WHERE id = ? AND status IN ('downloading', 'importing')`, string(to), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.Request(ctx, id); err != nil {
			return nil, err
		}
		return nil, ErrConflict
	}
	return s.Request(ctx, id)
}

// SetPaused records that the user paused or resumed a download.
func (s *Store) SetPaused(ctx context.Context, id int64, paused bool) error {
	st := StateDownloading
	if paused {
		st = StatePaused
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE requests SET download_state = ?, download_speed = 0, download_eta = -1
		WHERE id = ? AND status = 'downloading'`, string(st), id)
	return err
}

// SearchAgain puts a request that is searching, approved or failed back to "approved" so the worker
// searches now.
func (s *Store) SearchAgain(ctx context.Context, id int64) (*Request, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE requests SET status = 'approved', status_detail = '', search_attempts = 0, next_search_at = NULL,
		updated_at = datetime('now') WHERE id = ? AND status IN ('approved', 'searching', 'failed')`, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.Request(ctx, id); err != nil {
			return nil, err
		}
		return nil, ErrConflict
	}
	return s.Request(ctx, id)
}
