package server

import (
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
)

// The missing volumes of all series a user may see. See docs/requests.md.

type missingSeriesJSON struct {
	SeriesID  int64                 `json:"series_id"`
	LibraryID int64                 `json:"library_id"`
	Title     string                `json:"title"`
	Author    string                `json:"author"`
	AuthorID  *int64                `json:"author_id"`
	MediaType string                `json:"media_type"`
	CoverURL  string                `json:"cover_url"`
	Total     *int                  `json:"total"`
	Have      int                   `json:"have"` // owned volumes of 1..total; without a total all owned numbers
	Finished  bool                  `json:"finished"`
	Missing   []float64             `json:"missing"`
	Titles    map[string]string     `json:"titles"` // of the missing and requested volumes
	Requested []requestedVolumeJSON `json:"requested"`
	Next      *announcedJSON        `json:"next"` // the first announced volume, if any
}

// missingVolumes lists the series with gaps or requested volumes, in the order of the library shelves. Per
// series it answers like volumesStatus, without extras; series marked as complete are left out.
func (a *requestsAPI) missingVolumes(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	cond, args := seriesVisible(u)
	q := r.URL.Query()
	if q.Has("library") {
		id, err := strconv.ParseInt(q.Get("library"), 10, 64)
		if err != nil || id <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "library must be a positive number", "field": "library"})
			return
		}
		cond, args = cond+` AND s.library_id = ?`, append(args, id)
	}
	if q.Has("kind") {
		kind := q.Get("kind")
		if kind != "book" && kind != "manga" && kind != "comic" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "kind must be book, manga or comic", "field": "kind"})
			return
		}
		cond, args = cond+` AND l.kind = ?`, append(args, kind)
	}
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT s.id, s.library_id, s.title, a.name, a.sort_name, s.author_id, l.kind, l.naming_author
		FROM series s JOIN libraries l ON l.id = s.library_id LEFT JOIN authors a ON a.id = s.author_id
		WHERE `+cond+` ORDER BY COALESCE(s.sort_title, s.title) COLLATE NOCASE, s.id`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	var series []missingSeriesJSON
	var ids []int64
	for rows.Next() {
		var s missingSeriesJSON
		var author, authorSort, order sql.NullString
		if err := rows.Scan(&s.SeriesID, &s.LibraryID, &s.Title, &author, &authorSort, &s.AuthorID, &s.MediaType, &order); err != nil {
			serverError(w, err)
			return
		}
		if author.Valid {
			s.Author = library.AuthorName(author.String, authorSort.String, order.String)
		}
		series = append(series, s)
		ids = append(ids, s.SeriesID)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	rows.Close()
	volumes, err := a.store.SeriesVolumesBulk(r.Context(), ids)
	if err != nil {
		serverError(w, err)
		return
	}
	items := []missingSeriesJSON{}
	missingTotal, unknown := 0, 0
	now := time.Now().UTC()
	for _, s := range series {
		v := volumes[s.SeriesID]
		if v == nil || v.MarkedComplete { // nil: deleted meanwhile
			continue
		}
		if !v.Info.HasInfo() {
			unknown++
		}
		plan := v.Plan(now)
		s.Requested = openRequests(v, u)
		if len(plan.Missing) == 0 && len(s.Requested) == 0 {
			continue
		}
		missingTotal += len(plan.Missing)
		s.CoverURL = fmt.Sprintf("/api/v1/series/%d/cover", s.SeriesID)
		s.Finished, s.Missing, s.Have = v.Finished(), nonNilF(plan.Missing), len(v.Owned)
		if total := v.Info.Total; total > 0 {
			s.Total, s.Have = &total, 0
			for _, n := range v.Owned {
				if n == math.Trunc(n) && n >= 1 && n <= float64(total) {
					s.Have++
				}
			}
		}
		s.Titles = map[string]string{}
		addTitle := func(n float64) {
			if t := v.Info.Titles[n]; t != "" {
				s.Titles[strconv.FormatFloat(n, 'f', -1, 64)] = t
			}
		}
		for _, n := range s.Missing {
			addTitle(n)
		}
		for _, q := range s.Requested {
			addTitle(q.Number)
		}
		if len(plan.Announced) > 0 {
			k := plan.Announced[0]
			s.Next = &announcedJSON{Number: k.Number, Date: k.Date, Title: v.Info.Titles[k.Number]}
		}
		items = append(items, s)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "missing_total": missingTotal, "unknown": unknown, "request_status": startStatus(u)})
}

// openRequests are the requested volumes of the series proper that are not in the library, ascending.
func openRequests(v *requests.SeriesVolumes, u *auth.User) []requestedVolumeJSON {
	out := []requestedVolumeJSON{}
	for _, q := range v.Requested {
		if !slices.Contains(v.Owned, *q.Volume) && !v.Info.IsExtra(*q.Volume) {
			out = append(out, requestedVolume(q, u))
		}
	}
	slices.SortFunc(out, func(x, y requestedVolumeJSON) int { return cmpFloat(x.Number, y.Number) })
	return out
}
