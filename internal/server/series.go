package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
)

type seriesJSON struct {
	ID               int64   `json:"id"`
	LibraryID        int64   `json:"library_id"`
	Title            string  `json:"title"`
	SortTitle        *string `json:"sort_title"`
	Author           *string `json:"author"`    // as the library writes author names (naming_author)
	AuthorID         *int64  `json:"author_id"` // the author the series is filed under; its name links to the author page
	Year             *int    `json:"year"`
	Publisher        *string `json:"publisher"`
	Status           *string `json:"status"`
	Language         *string `json:"language"`
	ReadingDirection *string `json:"reading_direction"`
	AgeRating        *string `json:"age_rating"`
	TotalVolumes     *int    `json:"total_volumes"`
	Summary          *string `json:"summary,omitempty"`
	BookCount        int     `json:"book_count"`
	LibraryKind      string  `json:"library_kind"` // book, manga or comic
	CoverURL         string  `json:"cover_url"`
	// VolumeCovers are the cover URLs of all volumes by volume number (the colour spines' marks; the hover fan uses
	// the first FAN_MAX); "" where a volume has no cover. Only set in series lists.
	VolumeCovers []string `json:"volume_covers,omitempty"`
	// VolumeColors are the cover colours ("#rrggbb", "" if unknown) of all volumes by volume number (one spine each).
	VolumeColors []string `json:"volume_colors,omitempty"`
	// VolumeTitles are the titles of all volumes ("" where a volume has none),
	// for the colour spines.
	VolumeTitles []string `json:"volume_titles,omitempty"`
	// VolumeProgress is the current user's progress (0..1, 1 when completed) in all volumes, in the order of
	// VolumeCovers; absent when the user has none in the series.
	VolumeProgress []float64 `json:"volume_progress,omitempty"`
	// Banner is the version (Unix time) of the series picture, 0 if the series has none. The picture is
	// GET /series/{id}/banner?v=<banner>.
	Banner int64 `json:"banner"`
	// BannerSource says where the picture comes from: "upload", "file" (picture file in the folder), a provider ID
	// ("anilist", "kitsu"), "generated" (cut from a cover) or "" (none).
	BannerSource string `json:"banner_source"`
	// BannerFocus is where the motif of the picture is, [x, y] as fractions (0..1) of its width and height, and
	// BannerAspect its width / height; both are absent while not worked out. The shelf crops the picture around it.
	BannerFocus  []float64 `json:"banner_focus,omitempty"`
	BannerAspect float64   `json:"banner_aspect,omitempty"`
	Genres       []string  `json:"genres,omitempty"`
	Tags         []string  `json:"tags,omitempty"`
	// OneShot is the only volume of a one-shot (see library.IsOneShot). Only set in shelf lists, where such a series
	// is shown like a standalone volume.
	OneShot *bookJSON `json:"one_shot,omitempty"`
}

const seriesSelect = `
	SELECT s.id, s.library_id, s.title, s.sort_title, a.name, s.year, s.publisher, s.status, s.language,
	       s.reading_direction, s.age_rating, s.total_volumes, s.summary,
	       (SELECT COUNT(*) FROM books b WHERE b.series_id = s.id), s.banner_version, s.banner_source,
	       s.banner_focus_x, s.banner_focus_y, s.banner_aspect,
	       (SELECT sl.kind FROM libraries sl WHERE sl.id = s.library_id), s.author_id,
	       a.sort_name, (SELECT sl.naming_author FROM libraries sl WHERE sl.id = s.library_id)
	FROM series s LEFT JOIN authors a ON a.id = s.author_id`

func scanSeries(row interface{ Scan(...any) error }) (seriesJSON, error) {
	var s seriesJSON
	var fx, fy, fa sql.NullFloat64
	var authorSort, order sql.NullString
	err := row.Scan(&s.ID, &s.LibraryID, &s.Title, &s.SortTitle, &s.Author, &s.Year, &s.Publisher,
		&s.Status, &s.Language, &s.ReadingDirection, &s.AgeRating, &s.TotalVolumes, &s.Summary, &s.BookCount, &s.Banner, &s.BannerSource,
		&fx, &fy, &fa, &s.LibraryKind, &s.AuthorID, &authorSort, &order)
	if s.Author != nil {
		// The author is shown the way the library of the series writes names.
		d := library.AuthorName(*s.Author, authorSort.String, order.String)
		s.Author = &d
	}
	if fx.Valid && fy.Valid && fa.Valid && fa.Float64 > 0 && s.Banner > 0 {
		s.BannerFocus = []float64{math.Round(fx.Float64*1000) / 1000, math.Round(fy.Float64*1000) / 1000}
		s.BannerAspect = math.Round(fa.Float64*1000) / 1000
	}
	s.CoverURL = fmt.Sprintf("/api/v1/series/%d/cover", s.ID)
	return s, err
}

// volumeCover is the cover URL, colour, title and the current user's progress of one volume of a series.
type volumeCover struct {
	url, color, title string
	percent           float64
}

// volumeCovers returns cover, colour, title and progress of every volume of the given series, in volume order, in one query (the
// cost follows the page size, not the library size).
func (a *libraryAPI) volumeCovers(r *http.Request, ids []int64) (map[int64][]volumeCover, error) {
	if len(ids) == 0 {
		return map[int64][]volumeCover{}, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return a.volumeCoversWhere(r, `b.series_id IN (`+marks+`)`, args)
}

// libraryVolumeCovers is volumeCovers for every series of a library in one query (the no-limit list), which stays
// below SQLite's variable limit however many series there are. It runs on idx_books_library.
func (a *libraryAPI) libraryVolumeCovers(r *http.Request, libraryID int64) (map[int64][]volumeCover, error) {
	return a.volumeCoversWhere(r, `b.library_id = ? AND b.series_id IS NOT NULL`, []any{libraryID})
}

func (a *libraryAPI) volumeCoversWhere(r *http.Request, cond string, condArgs []any) (map[int64][]volumeCover, error) {
	out := map[int64][]volumeCover{}
	bv, bargs := bookVisible(currentUser(r))
	// The user of the join comes first: it stands before the WHERE clause.
	args := append(append([]any{currentUser(r).ID}, condArgs...), bargs...)
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT b.series_id, b.id, b.has_cover, COALESCE(b.cover_color, ''), b.title, `+unixUpdated+`,
		       CASE WHEN rp.completed = 1 THEN 1 ELSE COALESCE(rp.percent, 0) END
		FROM books b LEFT JOIN read_progress rp ON rp.book_id = b.id AND rp.user_id = ?
		WHERE `+cond+` AND `+bv+`
		ORDER BY b.series_id, b.number IS NULL, b.number, b.title COLLATE NOCASE, b.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sid, bid, version int64
		var has bool
		var color, title string
		var percent float64
		if err := rows.Scan(&sid, &bid, &has, &color, &title, &version, &percent); err != nil {
			return nil, err
		}
		u := ""
		if has {
			u = bookCoverURL(bid, version)
		}
		out[sid] = append(out[sid], volumeCover{u, color, title, percent})
	}
	return out, rows.Err()
}

func (s *seriesJSON) setVolumeCovers(list []volumeCover) {
	for _, c := range list {
		s.VolumeCovers = append(s.VolumeCovers, c.url)
		s.VolumeColors = append(s.VolumeColors, c.color)
		// The volume's own title, also where it equals the series title (the first book of many book series).
		s.VolumeTitles = append(s.VolumeTitles, strings.TrimSpace(c.title))
	}
	if slices.ContainsFunc(list, func(c volumeCover) bool { return c.percent > 0 }) {
		for _, c := range list {
			s.VolumeProgress = append(s.VolumeProgress, c.percent)
		}
	}
}

func (a *libraryAPI) listSeries(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.canSeeLibrary(w, r, id) {
		return
	}
	limit, offset := paging(r)
	sv, sargs := seriesVisible(currentUser(r))
	rows, err := a.db.QueryContext(r.Context(), seriesSelect+`
		WHERE s.library_id = ? AND `+sv+`
		ORDER BY COALESCE(s.sort_title, s.title) COLLATE NOCASE, s.id
		LIMIT ? OFFSET ?`, append(append([]any{id}, sargs...), limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []seriesJSON{}
	for rows.Next() {
		s, err := scanSeries(rows)
		if err != nil {
			serverError(w, err)
			return
		}
		s.Summary = nil // keep list responses small
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	rows.Close()
	var covers map[int64][]volumeCover
	if wantsAll(r) {
		covers, err = a.libraryVolumeCovers(r, id)
	} else {
		ids := make([]int64, len(out))
		for i, s := range out {
			ids[i] = s.ID
		}
		covers, err = a.volumeCovers(r, ids)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	for i := range out {
		out[i].setVolumeCovers(covers[out[i].ID])
	}
	var total int
	_ = a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM series s WHERE s.library_id = ? AND `+sv,
		append([]any{id}, sargs...)...).Scan(&total)
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": out})
}

func (a *libraryAPI) getSeries(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	s, err := scanSeries(a.db.QueryRowContext(r.Context(), seriesSelect+` WHERE s.id = ? AND `+sv,
		append([]any{id}, sargs...)...))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "series not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	tags, err := a.db.QueryContext(r.Context(), `SELECT kind, value FROM series_tags WHERE series_id = ? ORDER BY value`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	for tags.Next() {
		var kind, v string
		if err := tags.Scan(&kind, &v); err != nil {
			tags.Close()
			serverError(w, err)
			return
		}
		if kind == "genre" {
			s.Genres = append(s.Genres, v)
		} else {
			s.Tags = append(s.Tags, v)
		}
	}
	tags.Close()
	if err := tags.Err(); err != nil {
		serverError(w, err)
		return
	}

	bv, bargs := bookVisible(u)
	rows, err := a.db.QueryContext(r.Context(), bookSelect+`
		WHERE b.series_id = ? AND `+bv+` ORDER BY b.number IS NULL, b.number, b.title COLLATE NOCASE`,
		append([]any{id}, bargs...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	books := []bookJSON{}
	for rows.Next() {
		b, err := scanBook(u, rows)
		if err != nil {
			rows.Close()
			serverError(w, err)
			return
		}
		b.Summary = nil
		books = append(books, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	if err := a.authorsOf(r, books); err != nil {
		serverError(w, err)
		return
	}
	if err := a.attachProgress(r, u.ID, books); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"series": s, "books": books})
}

// putSeriesRead marks every visible book of a series as read or unread for the current user in one
// transaction and answers {"changed": n}. Unread keeps zeroed rows (see readerAPI.putRead).
func (a *libraryAPI) putSeriesRead(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Read *bool `json:"read"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Read == nil {
		writeError(w, http.StatusBadRequest, "read must be true or false")
		return
	}
	u := currentUser(r)
	found, err := canSeeSeries(r.Context(), a.db, u, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "series not found")
		return
	}
	bv, bargs := bookVisible(u)
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	// What the write below is about to change, for the client's undo (PUT /progress/restore).
	previous, err := seriesStates(r.Context(), tx, u, id, *in.Read)
	if err != nil {
		serverError(w, err)
		return
	}
	var res sql.Result
	if *in.Read {
		res, err = tx.ExecContext(r.Context(), `INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at)
			SELECT ?, b.id, '', 1, 1, datetime('now') FROM books b WHERE b.series_id = ? AND `+bv+`
			ON CONFLICT (user_id, book_id) DO UPDATE SET percent = 1, completed = 1, updated_at = excluded.updated_at
			WHERE read_progress.completed = 0 OR read_progress.percent < 1`, append([]any{u.ID, id}, bargs...)...)
	} else {
		res, err = tx.ExecContext(r.Context(), `UPDATE read_progress SET locator = '', percent = 0, completed = 0,
			updated_at = datetime('now') WHERE user_id = ? AND (percent <> 0 OR completed <> 0)
			AND book_id IN (SELECT b.id FROM books b WHERE b.series_id = ? AND `+bv+`)`,
			append([]any{u.ID, id}, bargs...)...)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changed": n, "previous": previous})
}

// seriesStates returns the state of the volumes of a series that marking it read (or unread) will change. The
// conditions mirror the writes of putSeriesRead; a volume without a row has locator "" and percent 0.
func seriesStates(ctx context.Context, tx *sql.Tx, u *auth.User, seriesID int64, read bool) ([]progressState, error) {
	bv, bargs := bookVisible(u)
	cond := `(rp.percent <> 0 OR rp.completed <> 0)`
	if read {
		cond = `(COALESCE(rp.completed, 0) = 0 OR rp.percent < 1)`
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT b.id, COALESCE(rp.locator, ''), COALESCE(rp.percent, 0), COALESCE(rp.completed, 0)
		FROM books b LEFT JOIN read_progress rp ON rp.book_id = b.id AND rp.user_id = ?
		WHERE b.series_id = ? AND `+bv+` AND `+cond+` ORDER BY b.id`, append([]any{u.ID, seriesID}, bargs...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []progressState{}
	for rows.Next() {
		var p progressState
		if err := rows.Scan(&p.BookID, &p.Locator, &p.Percent, &p.Completed); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
