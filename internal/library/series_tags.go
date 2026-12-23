package library

import (
	"context"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

// SeriesTags returns the genres and tags of a series, each in the order they were stored.
func SeriesTags(ctx context.Context, q db.Queryer, seriesID int64) (genres, tags []string, err error) {
	rows, err := q.QueryContext(ctx, `SELECT kind, value FROM series_tags WHERE series_id = ? ORDER BY rowid`, seriesID)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var kind, v string
		if err := rows.Scan(&kind, &v); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if kind == "genre" {
			genres = append(genres, v)
		} else {
			tags = append(tags, v)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return genres, tags, nil
}
