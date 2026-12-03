package metadata

import "context"

// providerVolumes is the volume list one provider delivered for a series.
type providerVolumes struct {
	provider string
	list     []VolumeMetadata
}

// saveKnownVolumes replaces the volumes providers know of for a series (table series_known_volumes)
// and notes the time. The lists are in provider priority order: the first provider that knows a number
// wins, but a later one may add the release date the first did not have. Numbers of zero or below are
// not volumes. Providers that list no volumes (AniList, MangaUpdates) only set series.total_volumes.
func saveKnownVolumes(ctx context.Context, tx queryer, seriesID int64, lists []providerVolumes) error {
	type known struct{ date, provider string }
	seen := map[float64]known{}
	var order []float64
	for _, l := range lists {
		for _, v := range l.list {
			if v.Number <= 0 {
				continue
			}
			cur, ok := seen[v.Number]
			switch {
			case !ok:
				seen[v.Number] = known{v.ReleaseDate, l.provider}
				order = append(order, v.Number)
			case cur.date == "" && v.ReleaseDate != "":
				cur.date = v.ReleaseDate
				seen[v.Number] = cur
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM series_known_volumes WHERE series_id = ?`, seriesID); err != nil {
		return err
	}
	for _, n := range order {
		k := seen[n]
		if _, err := tx.ExecContext(ctx, `INSERT INTO series_known_volumes (series_id, number, release_date, provider) VALUES (?, ?, ?, ?)`,
			seriesID, n, k.date, k.provider); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE series SET volumes_checked_at = datetime('now') WHERE id = ?`, seriesID)
	return err
}
