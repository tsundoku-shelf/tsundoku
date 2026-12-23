package requests

import "context"

// ActiveOfSeries returns the active requests of a series, with and without a volume.
func (s *Store) ActiveOfSeries(ctx context.Context, seriesID int64) ([]*Request, error) {
	return s.query(ctx, `r.series_id = ? AND r.status IN `+placeholders(len(Active)), append([]any{seriesID}, statusArgs(Active)...)...)
}
