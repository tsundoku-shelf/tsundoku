package library

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

// Wanted series are created from the request search and have no books yet (series.wanted). Everything
// that removes empty series keeps them for as long as this says.

// Values of series.wanted.
const (
	// WantedByStaff: kept without books until removed by hand.
	WantedByStaff = 1
	// WantedByReader: kept without books only while a request of the series is active or failed.
	WantedByReader = 2
)

// keptWanted is the condition, on the table "series", for a series that stays although it has no books.
const keptWanted = `(series.wanted = 1 OR (series.wanted = 2 AND EXISTS (SELECT 1 FROM requests rq WHERE rq.series_id = series.id
	AND rq.status IN ('pending', 'approved', 'searching', 'downloading', 'importing', 'failed'))))`

// WantedSeries describes a series to create without books.
type WantedSeries struct {
	LibraryID int64
	Title     string
	Author    string
	Year      int
	Status    string
	Total     int
	Language  string
	Wanted    int // WantedByStaff or WantedByReader
	// ProviderIDs maps a provider to the ID of the series there.
	ProviderIDs map[string]string
}

// CreateWantedSeries creates a series without books, unless the library has it already: by a provider ID,
// else by name with no other author. An existing series keeps its data and only gets the provider IDs it
// lacks. The caller stores the provider IDs of a new one. tx should have written something already.
func CreateWantedSeries(ctx context.Context, tx *sql.Tx, in WantedSeries) (id int64, created bool, err error) {
	id, err = existingSeries(ctx, tx, in)
	if err != nil {
		return 0, false, err
	}
	if id != 0 {
		for provider, value := range in.ProviderIDs {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO series_provider_ids (series_id, provider, value) VALUES (?, ?, ?)`,
				id, strings.ToLower(provider), value); err != nil {
				return 0, false, err
			}
		}
		return id, false, nil
	}

	title := strings.TrimSpace(in.Title)
	var authorID any
	author := strings.TrimSpace(in.Author)
	if author != "" {
		aid, err := FindOrCreateAuthor(ctx, tx, author)
		if err != nil {
			return 0, false, err
		}
		authorID = aid
	}
	// A series of the same name by someone else may hold the plain key.
	base := "manual:" + strings.ToLower(title)
	key := base
	for n := 1; ; n++ {
		var taken bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM series WHERE library_id = ? AND scan_key = ?)`,
			in.LibraryID, key).Scan(&taken); err != nil {
			return 0, false, err
		}
		if !taken {
			break
		}
		key = base + "#" + strings.ToLower(author)
		if n > 1 || author == "" {
			key += "#" + strconv.Itoa(n)
		}
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO series (id, library_id, scan_key, title, sort_title, author_id, year, status, total_volumes, language, wanted)
		VALUES (`+db.NextSeriesID+`, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`,
		in.LibraryID, key, title, sortTitle(title), authorID, nullInt(in.Year), nullStr(in.Status), nullInt(in.Total),
		nullStr(in.Language), in.Wanted).Scan(&id)
	return id, err == nil, err
}

// existingSeries is the series of the library that in describes, 0 if there is none.
func existingSeries(ctx context.Context, tx *sql.Tx, in WantedSeries) (int64, error) {
	providers := make([]string, 0, len(in.ProviderIDs))
	for p := range in.ProviderIDs {
		providers = append(providers, p)
	}
	slices.Sort(providers)
	for _, p := range providers {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT s.id FROM series_provider_ids i JOIN series s ON s.id = i.series_id
			WHERE s.library_id = ? AND i.provider = ? AND i.value = ? ORDER BY s.id LIMIT 1`,
			in.LibraryID, strings.ToLower(p), in.ProviderIDs[p]).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}

	rows, err := tx.QueryContext(ctx, `SELECT s.id, s.title, COALESCE(s.author_id, 0), COALESCE(a.name, '')
		FROM series s LEFT JOIN authors a ON a.id = s.author_id WHERE s.library_id = ? ORDER BY s.id`, in.LibraryID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var named []seriesRef
	for rows.Next() {
		var r seriesRef
		if err := rows.Scan(&r.id, &r.title, &r.authorID, &r.author); err != nil {
			return 0, err
		}
		if SameName(r.title, in.Title) {
			named = append(named, r)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	rows.Close()
	author := strings.TrimSpace(in.Author)
	var aid int64
	if author != "" && len(named) > 0 {
		id, ok, err := ResolveAuthor(ctx, tx, author)
		if err != nil {
			return 0, err
		}
		if ok {
			aid = id
		}
	}
	var unknown int64 // the first one where either side names no author
	for _, r := range named {
		switch {
		case author != "" && r.author != "" && (r.authorID == aid || IsAuthorName(r.author, author)):
			return r.id, nil
		case (author == "" || r.author == "") && unknown == 0:
			unknown = r.id
		}
	}
	return unknown, nil
}
