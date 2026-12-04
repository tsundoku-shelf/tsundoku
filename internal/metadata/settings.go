package metadata

import (
	"context"
	"database/sql"
	"errors"
)

// Settings are the instance-wide options of the metadata service (table metadata_settings).
type Settings struct {
	// PreferPlotSummaries lets a plot summary (Wikipedia) win over the blurbs of providers with a higher
	// priority. Default true.
	PreferPlotSummaries bool `json:"prefer_plot_summaries"`
}

const settingPreferPlot = "prefer_plot_summaries"

// Settings reads the options; options never stored have their default.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	st := Settings{PreferPlotSummaries: true}
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM metadata_settings WHERE key = ?`, settingPreferPlot).Scan(&v)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return st, err
	default:
		st.PreferPlotSummaries = v != "false"
	}
	return st, nil
}

// SetSettings stores the options.
func (s *Service) SetSettings(ctx context.Context, st Settings) error {
	v := "false"
	if st.PreferPlotSummaries {
		v = "true"
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO metadata_settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, settingPreferPlot, v)
	return err
}
