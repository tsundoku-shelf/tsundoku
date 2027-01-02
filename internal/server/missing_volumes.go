package server

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
)

// The missing volumes of all series a librarian or admin may see. See docs/requests.md.

type missingSeriesJSON struct {
	SeriesID  int64                 `json:"series_id"`
	LibraryID int64                 `json:"library_id"`
	Title     string                `json:"title"`
	Author    string                `json:"author"`
	AuthorID  *int64                `json:"author_id"`
	MediaType string                `json:"media_type"`
	CoverURL  string                `json:"cover_url"`
	Total     *int                  `json:"total"`
	Have      int                   `json:"have"` // len(shelf); if unknown all owned numbers
	Unknown   bool                  `json:"unknown"`
	Shelf     []float64             `json:"shelf"`    // owned whole volumes of the series proper, ascending
	Expected  *int                  `json:"expected"` // volumes on the shelf, missing, requested or announced
	Finished  bool                  `json:"finished"`
	Missing   []float64             `json:"missing"`
	Titles    map[string]string     `json:"titles"` // of the missing and requested volumes
	Requested []requestedVolumeJSON `json:"requested"`
	Next      *announcedJSON        `json:"next"` // the first announced volume, if any
}

// missingVolumes lists the series with gaps, requested volumes or an unknown number of volumes, in the order of
// the library shelves. Per series it answers like volumesStatus, without extras; series marked as complete are
// left out, and so are one-shots of unknown length that have nothing requested.
func (a *requestsAPI) missingVolumes(w http.ResponseWriter, r *http.Request) {
	items, ok := a.missingSeries(w, r)
	if !ok {
		return
	}
	missingTotal, unknown := 0, 0
	for _, s := range items {
		missingTotal += len(s.Missing)
		if s.Unknown {
			unknown++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "missing_total": missingTotal, "unknown": unknown})
}

// refreshUnknownVolumes queues a metadata refresh for every series missingVolumes reports as unknown for the same
// parameters. Series whose kind has no provider are skipped; if that leaves nothing queued, it answers like a
// single refresh does.
func (a *requestsAPI) refreshUnknownVolumes(w http.ResponseWriter, r *http.Request) {
	items, ok := a.missingSeries(w, r)
	if !ok {
		return
	}
	queued := 0
	var noProviders error
	for _, s := range items {
		if !s.Unknown {
			continue
		}
		err := a.meta.Refresh(r.Context(), metadata.Target{Type: metadata.TargetSeries, ID: s.SeriesID})
		switch {
		case err == nil:
			queued++
		case errors.Is(err, metadata.ErrNoProviders):
			noProviders = err
		case errors.Is(err, metadata.ErrTargetGone): // deleted meanwhile
		default:
			metadataError(w, err)
			return
		}
	}
	if queued == 0 && noProviders != nil {
		metadataError(w, noProviders)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": queued})
}

// missingSeries reads the library and kind parameters and builds the list of missingVolumes from what the user may
// see. It answers the request itself and returns false on errors.
func (a *requestsAPI) missingSeries(w http.ResponseWriter, r *http.Request) ([]missingSeriesJSON, bool) {
	u := currentUser(r)
	cond, args := seriesVisible(u)
	q := r.URL.Query()
	if q.Has("library") {
		id, err := strconv.ParseInt(q.Get("library"), 10, 64)
		if err != nil || id <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "library must be a positive number", "field": "library"})
			return nil, false
		}
		cond, args = cond+` AND s.library_id = ?`, append(args, id)
	}
	if q.Has("kind") {
		kind := q.Get("kind")
		if kind != "book" && kind != "manga" && kind != "comic" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "kind must be book, manga or comic", "field": "kind"})
			return nil, false
		}
		cond, args = cond+` AND l.kind = ?`, append(args, kind)
	}
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT s.id, s.library_id, s.title, a.name, a.sort_name, s.author_id, l.kind, l.naming_author
		FROM series s JOIN libraries l ON l.id = s.library_id LEFT JOIN authors a ON a.id = s.author_id
		WHERE `+cond+` ORDER BY COALESCE(s.sort_title, s.title) COLLATE NOCASE, s.id`, args...)
	if err != nil {
		serverError(w, err)
		return nil, false
	}
	defer rows.Close()
	var series []missingSeriesJSON
	var ids []int64
	for rows.Next() {
		var s missingSeriesJSON
		var author, authorSort, order sql.NullString
		if err := rows.Scan(&s.SeriesID, &s.LibraryID, &s.Title, &author, &authorSort, &s.AuthorID, &s.MediaType, &order); err != nil {
			serverError(w, err)
			return nil, false
		}
		if author.Valid {
			s.Author = library.AuthorName(author.String, authorSort.String, order.String)
		}
		series = append(series, s)
		ids = append(ids, s.SeriesID)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return nil, false
	}
	rows.Close()
	volumes, err := a.store.SeriesVolumesBulk(r.Context(), ids)
	if err != nil {
		serverError(w, err)
		return nil, false
	}
	items := []missingSeriesJSON{}
	single := map[int64]string{} // series of unknown length with nothing requested: possible one-shots, with status
	now := time.Now().UTC()
	for _, s := range series {
		v := volumes[s.SeriesID]
		if v == nil || v.MarkedComplete { // nil: deleted meanwhile
			continue
		}
		plan := v.Plan(now)
		s.Requested = openRequests(v, u)
		s.Unknown = v.Info.Total <= 0 && len(v.Info.Known) == 0
		if !s.Unknown && len(plan.Missing) == 0 && len(s.Requested) == 0 {
			continue
		}
		if s.Unknown && len(s.Requested) == 0 {
			single[s.SeriesID] = v.Status
		}
		s.CoverURL = fmt.Sprintf("/api/v1/series/%d/cover", s.SeriesID)
		s.Finished, s.Missing, s.Shelf = v.Finished(), nonNilF(plan.Missing), shelfVolumes(v)
		s.Have = len(s.Shelf)
		if s.Unknown {
			s.Have = len(v.Owned)
		} else {
			n := expectedVolumes(v.Info.Total, s.Shelf, plan, s.Requested)
			s.Expected = &n
		}
		if total := v.Info.Total; total > 0 {
			s.Total = &total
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
	oneShots, err := a.oneShotSeries(r.Context(), items, single)
	if err != nil {
		serverError(w, err)
		return nil, false
	}
	return slices.DeleteFunc(items, func(s missingSeriesJSON) bool { return oneShots[s.SeriesID] }), true
}

// oneShotSeries tells which of the candidates (series id to series status, all without a total) are one-shots by
// the rule of the shelf (see library.IsOneShot). One query for all of them.
func (a *requestsAPI) oneShotSeries(ctx context.Context, items []missingSeriesJSON, candidates map[int64]string) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(candidates) == 0 {
		return out, nil
	}
	titles := map[int64]string{}
	var ids []int64
	for _, s := range items {
		if _, ok := candidates[s.SeriesID]; ok {
			titles[s.SeriesID] = s.Title
			ids = append(ids, s.SeriesID)
		}
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := a.db.QueryContext(ctx, `SELECT series_id, MIN(path) FROM books
		WHERE series_id IN (SELECT value FROM json_each(?)) GROUP BY series_id HAVING COUNT(*) = 1`, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var path string
		if err := rows.Scan(&id, &path); err != nil {
			return nil, err
		}
		if isOneShotFile(1, candidates[id], 0, path, titles[id]) {
			out[id] = true
		}
	}
	return out, rows.Err()
}

// shelfVolumes are the owned whole volume numbers of the series proper (no extras, nothing hidden), ascending.
func shelfVolumes(v *requests.SeriesVolumes) []float64 {
	out := []float64{}
	for _, n := range v.Owned {
		if n == math.Trunc(n) && n > 0 && !v.Info.IsExtra(n) && !v.Info.Hidden[n] {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// expectedVolumes counts the distinct whole volumes that are on the shelf, missing, requested or announced within
// 1..total. Unlike the total it does not fall short when the provider's total lags behind its volume list.
func expectedVolumes(total int, shelf []float64, plan requests.VolumePlan, requested []requestedVolumeJSON) int {
	seen := map[float64]bool{}
	add := func(n float64) {
		if n == math.Trunc(n) && n > 0 {
			seen[n] = true
		}
	}
	for _, n := range shelf {
		add(n)
	}
	for _, n := range plan.Missing {
		add(n)
	}
	for _, q := range requested {
		add(q.Number)
	}
	for _, k := range plan.Announced {
		if k.Number <= float64(total) {
			add(k.Number)
		}
	}
	return len(seen)
}

// haveVolumes counts the owned volumes of 1..total; without a total all owned numbers.
func haveVolumes(v *requests.SeriesVolumes) int {
	total := v.Info.Total
	if total <= 0 {
		return len(v.Owned)
	}
	have := 0
	for _, n := range v.Owned {
		if n == math.Trunc(n) && n >= 1 && n <= float64(total) {
			have++
		}
	}
	return have
}

type upcomingVolumeJSON struct {
	SeriesID    int64   `json:"series_id"`
	Title       string  `json:"title"`
	CoverURL    string  `json:"cover_url"`
	Number      float64 `json:"number"`
	Date        string  `json:"date"`
	VolumeTitle string  `json:"volume_title"`
}

type almostSeriesJSON struct {
	SeriesID int64     `json:"series_id"`
	Title    string    `json:"title"`
	CoverURL string    `json:"cover_url"`
	Have     int       `json:"have"`
	Total    int       `json:"total"`
	Missing  []float64 `json:"missing"`
}

// maxHomeVolumes bounds each list of homeVolumes.
const maxHomeVolumes = 6

// homeVolumes is what the home page says about volumes: the next announced ones, and series that are
// only a few volumes short of complete. The latter are only for librarians and admins.
func (a *requestsAPI) homeVolumes(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	cond, args := seriesVisible(u)
	rows, err := a.db.QueryContext(r.Context(), `SELECT s.id, s.title FROM series s
		WHERE `+cond+` ORDER BY COALESCE(s.sort_title, s.title) COLLATE NOCASE, s.id`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	type series struct {
		id    int64
		title string
	}
	var list []series
	var ids []int64
	for rows.Next() {
		var s series
		if err := rows.Scan(&s.id, &s.title); err != nil {
			serverError(w, err)
			return
		}
		list, ids = append(list, s), append(ids, s.id)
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
	upcoming, almost := []upcomingVolumeJSON{}, []almostSeriesJSON{}
	now := time.Now().UTC()
	for _, s := range list { // in shelf order, which the stable sorts below keep for equal titles
		v := volumes[s.id]
		if v == nil || v.MarkedComplete {
			continue
		}
		plan := v.Plan(now)
		cover := fmt.Sprintf("/api/v1/series/%d/cover", s.id)
		for _, k := range plan.Announced {
			if k.Date != "" {
				upcoming = append(upcoming, upcomingVolumeJSON{s.id, s.title, cover, k.Number, k.Date, v.Info.Titles[k.Number]})
				break
			}
		}
		total, have, gaps := v.Info.Total, haveVolumes(v), len(plan.Missing)
		if isStaff(u) && total > 0 && gaps >= 1 && gaps <= 3 && have >= 1 && have*5 >= total*3 { // at least 60 %
			almost = append(almost, almostSeriesJSON{s.id, s.title, cover, have, total, plan.Missing})
		}
	}
	// By the end of the period a date names, so a bare year comes after the months of that year.
	slices.SortStableFunc(upcoming, func(x, y upcomingVolumeJSON) int {
		xe, _ := requests.PeriodEnd(x.Date)
		ye, _ := requests.PeriodEnd(y.Date)
		return cmp.Or(xe.Compare(ye), strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title)))
	})
	slices.SortStableFunc(almost, func(x, y almostSeriesJSON) int {
		return cmp.Or(cmp.Compare(len(x.Missing), len(y.Missing)),
			cmp.Compare(y.Have*x.Total, x.Have*y.Total), // the higher share first
			strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title)))
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"upcoming": upcoming[:min(len(upcoming), maxHomeVolumes)], "almost": almost[:min(len(almost), maxHomeVolumes)],
	})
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
