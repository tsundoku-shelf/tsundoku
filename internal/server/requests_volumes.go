package server

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
)

// Stage 5: the missing volumes of a series and watched series. See docs/requests.md.

func (a *requestsAPI) volumeRoutes(r chi.Router) {
	r.Get("/series/{id}/volumes-status", a.volumesStatus)
	r.Get("/home/volumes", a.homeVolumes)
	r.Post("/series/{id}/request-missing", a.requestMissing)
	staff := r.With(requireRole(auth.RoleLibrarian))
	staff.Get("/missing-volumes", a.missingVolumes)
	staff.Put("/series/{id}/watch", a.watch)
	staff.Put("/series/{id}/complete", a.markComplete)
	staff.Get("/requests/watched", a.watchedList)
	staff.Get("/series/{id}/volumes-edit", a.volumesEdit)
	staff.Put("/series/{id}/volumes", a.putVolumes)
}

// maxMissingPerCall bounds how many requests one call creates.
const maxMissingPerCall = 200

// visibleSeries loads the series of the path if the user may see it (libraries and age limit), else answers 404.
func (a *requestsAPI) visibleSeries(w http.ResponseWriter, r *http.Request) (*requests.SeriesRef, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return nil, false
	}
	ref, ok := a.seriesRef(w, r, id)
	return ref, ok
}

func (a *requestsAPI) seriesRef(w http.ResponseWriter, r *http.Request, id int64) (*requests.SeriesRef, bool) {
	cond, args := seriesVisible(currentUser(r))
	var one int
	err := a.db.QueryRowContext(r.Context(), `SELECT 1 FROM series s WHERE s.id = ? AND (`+cond+`)`, append([]any{id}, args...)...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "series not found")
		return nil, false
	}
	if err != nil {
		serverError(w, err)
		return nil, false
	}
	ref, err := a.store.Series(r.Context(), id)
	if err != nil {
		requestsError(w, err)
		return nil, false
	}
	return ref, true
}

type announcedJSON struct {
	Number float64 `json:"number"`
	Date   string  `json:"date"`            // YYYY-MM-DD, YYYY-MM or YYYY; empty if unknown
	Title  string  `json:"title,omitempty"` // cleaned title of the volume, where a provider gives one
}

type requestedVolumeJSON struct {
	Number    float64         `json:"number"`
	RequestID int64           `json:"request_id"`
	Status    requests.Status `json:"status"`
	Progress  *float64        `json:"progress"` // 0 to 1 while downloading
	Mine      bool            `json:"mine"`
}

type volumesStatusJSON struct {
	SeriesID       int64                 `json:"series_id"`
	Total          *int                  `json:"total"`
	CheckedAt      *string               `json:"checked_at"` // when the providers were last read
	Owned          []float64             `json:"owned"`
	Missing        []float64             `json:"missing"`
	Titles         map[string]string     `json:"titles"`                  // volume number ("3", "10.5") to its title, where known
	Authors        map[string]string     `json:"authors,omitempty"`       // volume number to its authors, where known (may differ from the series author)
	TitleSources   map[string]string     `json:"title_sources,omitempty"` // volume number to the provider that gave its title and date in the language of the series
	Requested      []requestedVolumeJSON `json:"requested"`
	Announced      []announcedJSON       `json:"announced"`
	Extras         []announcedJSON       `json:"extras"`          // fractions and numbers beyond the total: not gaps, requested one by one
	MarkedComplete bool                  `json:"marked_complete"` // staff marked the series as complete
	Watched        bool                  `json:"watched"`
	WatchedBy      string                `json:"watched_by,omitempty"` // librarians and admins
	CanWatch       bool                  `json:"can_watch"`
	Finished       bool                  `json:"finished"`       // the metadata says the series is over
	Complete       bool                  `json:"complete"`       // nothing missing, nothing announced (needs volume information)
	AutoStatus     requests.Status       `json:"request_status"` // the state a request of this user starts in
}

func (a *requestsAPI) volumesStatus(w http.ResponseWriter, r *http.Request) {
	ref, ok := a.visibleSeries(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	v, err := a.store.SeriesVolumes(r.Context(), ref.ID)
	if err != nil {
		requestsError(w, err)
		return
	}
	watch, err := a.store.Watched(r.Context(), ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	plan := v.Plan(time.Now().UTC())
	out := volumesStatusJSON{SeriesID: ref.ID, Owned: nonNilF(v.Owned), Missing: nonNilF(plan.Missing), Titles: map[string]string{}, Requested: []requestedVolumeJSON{},
		Announced: []announcedJSON{}, Extras: []announcedJSON{}, MarkedComplete: v.MarkedComplete, Watched: watch != nil, CanWatch: isStaff(u), AutoStatus: startStatus(u)}
	out.Finished, out.Complete = v.Finished(), plan.Complete(v.Info)
	if v.MarkedComplete {
		out.Complete = true
	}
	if v.MarkedComplete || (out.Finished && out.Complete) {
		out.CanWatch = false // nothing left to fetch
	}
	if v.Info.Total > 0 {
		out.Total = &v.Info.Total
	}
	if v.CheckedAt != "" {
		out.CheckedAt = &v.CheckedAt
	}
	if watch != nil && isStaff(u) {
		out.WatchedBy = watch.UserName
	}
	for n, title := range v.Info.Titles {
		out.Titles[strconv.FormatFloat(n, 'f', -1, 64)] = title
	}
	for n, a := range v.Info.Authors {
		if out.Authors == nil {
			out.Authors = map[string]string{}
		}
		out.Authors[strconv.FormatFloat(n, 'f', -1, 64)] = a
	}
	for n, src := range v.Info.Sources {
		if out.TitleSources == nil {
			out.TitleSources = map[string]string{}
		}
		out.TitleSources[strconv.FormatFloat(n, 'f', -1, 64)] = src
	}
	for _, k := range plan.Announced {
		out.Announced = append(out.Announced, announcedJSON{Number: k.Number, Date: k.Date, Title: v.Info.Titles[k.Number]})
	}
	for _, k := range plan.Extras {
		out.Extras = append(out.Extras, announcedJSON{Number: k.Number, Date: k.Date, Title: v.Info.Titles[k.Number]})
	}
	for _, q := range v.Requested {
		out.Requested = append(out.Requested, requestedVolume(q, u))
	}
	slices.SortFunc(out.Requested, func(x, y requestedVolumeJSON) int { return cmpFloat(x.Number, y.Number) })
	writeJSON(w, http.StatusOK, out)
}

// requestedVolume is how an active request for a volume is shown to u.
func requestedVolume(q *requests.Request, u *auth.User) requestedVolumeJSON {
	item := requestedVolumeJSON{Number: *q.Volume, RequestID: q.ID, Status: q.Status, Mine: q.UserID == u.ID}
	if q.Status == requests.StatusDownloading || q.Status == requests.StatusImporting {
		p := q.DownloadProgress
		if q.Status == requests.StatusImporting {
			p = 1
		}
		item.Progress = &p
	}
	return item
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func nonNilF(s []float64) []float64 {
	if s == nil {
		return []float64{}
	}
	return s
}

// startStatus is the state a request of the user starts in: approved for librarians, admins and users with auto approval.
func startStatus(u *auth.User) requests.Status {
	if isStaff(u) || u.AutoApprove {
		return requests.StatusApproved
	}
	return requests.StatusPending
}

func (a *requestsAPI) requestMissing(w http.ResponseWriter, r *http.Request) {
	ref, ok := a.visibleSeries(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	var in struct {
		Numbers *[]float64 `json:"numbers"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	v, err := a.store.SeriesVolumes(r.Context(), ref.ID)
	if err != nil {
		requestsError(w, err)
		return
	}
	plan := v.Plan(time.Now().UTC())
	missing := plan.Missing
	// Without numbers, all gaps are requested, never the extras. A number named explicitly may be an extra.
	allowed := slices.Clone(missing)
	for _, k := range plan.Extras {
		allowed = append(allowed, k.Number)
	}
	want := missing
	skipped := []float64{}
	if in.Numbers != nil {
		want = nil
		for _, n := range *in.Numbers {
			if slices.Contains(allowed, n) && !slices.Contains(want, n) {
				want = append(want, n)
			} else if !slices.Contains(skipped, n) {
				skipped = append(skipped, n)
			}
		}
		slices.Sort(want)
	}
	if len(want) > maxMissingPerCall {
		skipped = append(skipped, want[maxMissingPerCall:]...)
		want = want[:maxMissingPerCall]
	}
	status := startStatus(u)
	var by *int64
	if status == requests.StatusApproved {
		by = &u.ID
	}
	created, existing, err := a.store.RequestVolumes(r.Context(), ref, want, u.ID, status, by)
	if err != nil {
		requestsError(w, err)
		return
	}
	if len(created) > 0 && status == requests.StatusApproved {
		a.dl.Kick()
	}
	views := make([]requestJSON, 0, len(created))
	for _, c := range created {
		views = append(views, a.requestView(u, c))
	}
	code := http.StatusOK
	if len(created) > 0 {
		code = http.StatusCreated
	}
	writeJSON(w, code, map[string]any{"created": views, "existing": len(existing), "skipped": skipped})
}

func (a *requestsAPI) watch(w http.ResponseWriter, r *http.Request) {
	ref, ok := a.visibleSeries(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	var in struct {
		On *bool `json:"on"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.On == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "on is required", "field": "on"})
		return
	}
	if *in.On {
		v, err := a.store.SeriesVolumes(r.Context(), ref.ID)
		if err != nil {
			requestsError(w, err)
			return
		}
		if v.MarkedComplete {
			writeError(w, http.StatusConflict, "series is marked as complete")
			return
		}
	}
	if err := a.store.SetWatch(r.Context(), ref.ID, u.ID, *in.On, time.Now().UTC()); err != nil {
		requestsError(w, err)
		return
	}
	// A volume that is already out is requested without waiting for the next pass.
	if *in.On {
		if _, err := a.dl.CheckSeries(r.Context(), ref.ID); err != nil {
			serverError(w, err)
			return
		}
	}
	watch, err := a.store.Watched(r.Context(), ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"watched": watch != nil})
}

// markComplete marks the series as complete (or takes the mark away). Marked series are not watched.
func (a *requestsAPI) markComplete(w http.ResponseWriter, r *http.Request) {
	ref, ok := a.visibleSeries(w, r)
	if !ok {
		return
	}
	var in struct {
		On *bool `json:"on"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.On == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "on is required", "field": "on"})
		return
	}
	if err := a.store.SetMarkedComplete(r.Context(), ref.ID, *in.On); err != nil {
		requestsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"marked_complete": *in.On})
}

type watchedJSON struct {
	SeriesID  int64          `json:"series_id"`
	LibraryID int64          `json:"library_id"`
	Title     string         `json:"title"`
	Author    string         `json:"author"`
	MediaType string         `json:"media_type"`
	CoverURL  string         `json:"cover_url"`
	WatchedBy string         `json:"watched_by"`
	Next      *announcedJSON `json:"next"`       // the next announced volume, if any
	Missing   int            `json:"missing"`    // released volumes that are not in the library
	CheckedAt *string        `json:"checked_at"` // when the providers were last read
}

func (a *requestsAPI) watchedList(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.WatchedList(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	out := []watchedJSON{}
	now := time.Now().UTC()
	for _, ws := range list {
		cond, args := seriesVisible(currentUser(r))
		var one int
		err := a.db.QueryRowContext(r.Context(), `SELECT 1 FROM series s WHERE s.id = ? AND (`+cond+`)`, append([]any{ws.SeriesID}, args...)...).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			serverError(w, err)
			return
		}
		v, err := a.store.SeriesVolumes(r.Context(), ws.SeriesID)
		if err != nil {
			serverError(w, err)
			return
		}
		plan := v.Plan(now)
		item := watchedJSON{SeriesID: ws.SeriesID, LibraryID: ws.LibraryID, Title: ws.Title, Author: ws.Author, MediaType: string(ws.Media),
			CoverURL: fmt.Sprintf("/api/v1/series/%d/cover", ws.SeriesID), WatchedBy: ws.UserName, Missing: len(plan.Missing)}
		if len(plan.Announced) > 0 {
			item.Next = &announcedJSON{Number: plan.Announced[0].Number, Date: plan.Announced[0].Date}
		}
		if v.CheckedAt != "" {
			item.CheckedAt = &v.CheckedAt
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}
