package requests

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Watched series: new volumes are requested by the system once they are released. See docs/requests.md.

// Watch is one watched series.
type Watch struct {
	SeriesID      int64
	UserID        *int64
	UserName      string
	Baseline      *float64
	LastRefreshAt *time.Time
	CreatedAt     time.Time
}

// WatchedSeries is a watched series for the list on the Requests page.
type WatchedSeries struct {
	Watch
	LibraryID int64
	Title     string
	Author    string
	Media     metadata.MediaType
}

// Watched reports whether the series is watched.
func (s *Store) Watched(ctx context.Context, seriesID int64) (*Watch, error) {
	w, err := scanWatch(s.DB.QueryRowContext(ctx, `SELECT w.series_id, w.user_id, COALESCE(NULLIF(u.display_name, ''), u.username, ''), w.baseline,
		w.last_refresh_at, w.created_at FROM series_watch w LEFT JOIN users u ON u.id = w.user_id WHERE w.series_id = ?`, seriesID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return w, err
}

func scanWatch(row scanner) (*Watch, error) {
	var w Watch
	var user sql.NullInt64
	var baseline sql.NullFloat64
	var refreshed sql.NullString
	var created string
	if err := row.Scan(&w.SeriesID, &user, &w.UserName, &baseline, &refreshed, &created); err != nil {
		return nil, err
	}
	if user.Valid {
		w.UserID = &user.Int64
	}
	if baseline.Valid {
		w.Baseline = &baseline.Float64
	}
	if refreshed.Valid {
		t := parseTime(refreshed.String)
		w.LastRefreshAt = &t
	}
	w.CreatedAt = parseTime(created)
	return &w, nil
}

// SetWatch switches watching on or off. Switching on keeps an existing watch (and its baseline) as it is.
// The baseline is the highest volume that exists now, so older gaps stay a manual request; it stays empty
// while nothing is known about the volumes, and the first check sets it.
func (s *Store) SetWatch(ctx context.Context, seriesID, userID int64, on bool, today time.Time) error {
	if !on {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM series_watch WHERE series_id = ?`, seriesID)
		return err
	}
	v, err := s.SeriesVolumes(ctx, seriesID)
	if err != nil {
		return err
	}
	var baseline any
	if v.Info.HasInfo() {
		baseline = v.Plan(today).Baseline(v.Owned)
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO series_watch (series_id, user_id, baseline) VALUES (?, ?, ?)
		ON CONFLICT (series_id) DO NOTHING`, seriesID, userID, baseline)
	return err
}

// WatchedList returns every watched series, oldest watch first.
func (s *Store) WatchedList(ctx context.Context) ([]WatchedSeries, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT w.series_id, w.user_id, COALESCE(NULLIF(u.display_name, ''), u.username, ''), w.baseline,
		w.last_refresh_at, w.created_at, s.library_id, s.title, COALESCE(a.name, ''), l.kind
		FROM series_watch w JOIN series s ON s.id = w.series_id JOIN libraries l ON l.id = s.library_id
		LEFT JOIN authors a ON a.id = s.author_id LEFT JOIN users u ON u.id = w.user_id ORDER BY w.created_at, w.series_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WatchedSeries
	for rows.Next() {
		var ws WatchedSeries
		var user sql.NullInt64
		var baseline sql.NullFloat64
		var refreshed sql.NullString
		var created, kind string
		if err := rows.Scan(&ws.SeriesID, &user, &ws.UserName, &baseline, &refreshed, &created, &ws.LibraryID, &ws.Title, &ws.Author, &kind); err != nil {
			return nil, err
		}
		if user.Valid {
			ws.UserID = &user.Int64
		}
		if baseline.Valid {
			ws.Baseline = &baseline.Float64
		}
		if refreshed.Valid {
			t := parseTime(refreshed.String)
			ws.LastRefreshAt = &t
		}
		ws.CreatedAt, ws.Media = parseTime(created), metadata.MediaType(kind)
		out = append(out, ws)
	}
	return out, rows.Err()
}

// WatcherUser is the user in whose name the requests of a watch are filed: who switched it on, or, if
// that account is gone, the first active admin. 0 if there is none.
func (s *Store) watcherUser(ctx context.Context, w *Watch) (int64, error) {
	if w.UserID != nil {
		return *w.UserID, nil
	}
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM users WHERE role = 'admin' AND disabled = 0 ORDER BY id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// WatchCheckEvery is how often the watcher looks at the watched series (default 1 h). Refreshing the metadata
// happens at most once a day per series, see WatchRefreshEvery.
const (
	defaultWatchEvery   = time.Hour
	defaultWatchRefresh = 24 * time.Hour
)

// CheckWatched is one pass of the watcher: series that were not refreshed for a day get a metadata
// refresh queued, and every watched series is looked at for volumes that came out.
func (s *Service) CheckWatched(ctx context.Context) {
	list, err := s.Store.WatchedList(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("requests: listing watched series failed", "err", err)
		}
		return
	}
	every := orDefault(s.WatchRefresh, defaultWatchRefresh)
	for _, w := range list {
		if ctx.Err() != nil {
			return
		}
		if s.Meta != nil && (w.LastRefreshAt == nil || s.now().Sub(*w.LastRefreshAt) >= every) {
			err := s.Meta.Refresh(ctx, metadata.Target{Type: metadata.TargetSeries, ID: w.SeriesID})
			if err != nil && !errors.Is(err, metadata.ErrNoProviders) && !errors.Is(err, metadata.ErrTargetGone) {
				slog.Warn("requests: queueing the refresh of a watched series failed", "series", w.SeriesID, "err", err)
			}
			if _, err := s.Store.DB.ExecContext(ctx, `UPDATE series_watch SET last_refresh_at = ? WHERE series_id = ?`,
				s.now().Format("2006-01-02 15:04:05"), w.SeriesID); err != nil {
				slog.Warn("requests: noting the refresh failed", "series", w.SeriesID, "err", err)
			}
		}
		if _, err := s.CheckSeries(ctx, w.SeriesID); err != nil && ctx.Err() == nil {
			slog.Warn("requests: checking a watched series failed", "series", w.SeriesID, "err", err)
		}
	}
}

// CheckSeries looks for volumes of a watched series that were released since watching began (numbers
// above the baseline), are not in the library and were never requested, and requests them approved in the
// name of whoever watches. It returns the requests it created. Not watched: nothing happens. Safe to call
// at any time and as often as wanted: a volume is requested once.
func (s *Service) CheckSeries(ctx context.Context, seriesID int64) ([]*Request, error) {
	w, err := s.Store.Watched(ctx, seriesID)
	if err != nil || w == nil {
		return nil, err
	}
	v, err := s.Store.SeriesVolumes(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	if !v.Info.HasInfo() {
		return nil, nil
	}
	if v.MarkedComplete {
		slog.Info("requests: watch of a series marked as complete switched off", "series", seriesID)
		return nil, s.Store.SetWatch(ctx, seriesID, 0, false, s.now())
	}
	plan := v.Plan(s.now())
	if v.Finished() && plan.Complete(v.Info) {
		// A finished series with nothing missing or announced has nothing left to wait for.
		slog.Info("requests: watch of a finished, complete series switched off", "series", seriesID)
		return nil, s.Store.SetWatch(ctx, seriesID, 0, false, s.now())
	}
	if w.Baseline == nil {
		// Watching began before anything was known: what exists now is the starting point.
		_, err := s.Store.DB.ExecContext(ctx, `UPDATE series_watch SET baseline = ? WHERE series_id = ? AND baseline IS NULL`,
			plan.Baseline(v.Owned), seriesID)
		return nil, err
	}
	ever, err := s.Store.EverRequested(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	var fresh []float64
	for _, n := range plan.Missing {
		if n > *w.Baseline && !ever[n] {
			fresh = append(fresh, n)
		}
	}
	if len(fresh) == 0 {
		return nil, nil
	}
	user, err := s.Store.watcherUser(ctx, w)
	if err != nil || user == 0 {
		return nil, err
	}
	ref, err := s.Store.Series(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	slices.Sort(fresh)
	created, _, err := s.Store.RequestVolumes(ctx, ref, fresh, user, StatusApproved, &user)
	if len(created) > 0 {
		slog.Info("requests: new volumes of a watched series requested", "series", seriesID, "title", ref.Title, "volumes", len(created))
		s.Kick()
	}
	return created, err
}

// watchLoop runs CheckWatched once an hour.
func (s *Service) watchLoop(ctx context.Context) {
	for ctx.Err() == nil {
		s.CheckWatched(ctx)
		sleep(ctx, orDefault(s.WatchEvery, defaultWatchEvery), nil)
	}
}

// SeriesRefreshed is the hook of the metadata service: volume information of the series may have
// changed, so a watched series is checked right away.
func (s *Service) SeriesRefreshed(ctx context.Context, seriesID int64) {
	if _, err := s.CheckSeries(ctx, seriesID); err != nil && ctx.Err() == nil {
		slog.Warn("requests: checking a watched series failed", "series", seriesID, "err", err)
	}
}
