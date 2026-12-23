package server

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
)

// Creating a series from the request search: preview, create and request its volumes, and removing a
// series that never got a book. See docs/requests.md.

func (a *requestsAPI) seriesRoutes(r chi.Router) {
	r.Get("/requests/series", a.previewSeries)
	r.Post("/requests/series", a.createSeries)
	r.With(requireRole(auth.RoleLibrarian)).Delete("/series/{id}", a.deleteSeries)
}

// seriesCreateMu makes finding and creating a series one step, so two calls do not create it twice.
var seriesCreateMu sync.Mutex

type previewVolumeJSON struct {
	Number   float64 `json:"number"`
	Title    string  `json:"title"`
	Author   string  `json:"author"`
	Date     string  `json:"date"`
	Released bool    `json:"released"`
	Extra    bool    `json:"extra"`
}

type previewSourceJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type seriesPreviewJSON struct {
	MediaType     metadata.MediaType  `json:"media_type"`
	Title         string              `json:"title"`
	Authors       []string            `json:"authors"`
	Author        string              `json:"author"`
	Year          int                 `json:"year"`
	Summary       string              `json:"summary"`
	Cover         string              `json:"cover"`
	Status        string              `json:"status"`
	Total         *int                `json:"total"`
	Sources       []previewSourceJSON `json:"sources"`
	Failed        []string            `json:"failed"`
	Volumes       []previewVolumeJSON `json:"volumes"`
	SeriesID      *int64              `json:"series_id"`
	Libraries     []importLibraryJSON `json:"libraries"`
	LibraryID     *int64              `json:"library_id"`
	Language      string              `json:"language"`
	RequestStatus requests.Status     `json:"request_status"`
	CanWatch      bool                `json:"can_watch"`
}

// previewVolumes lists the volumes of a preview the way the volume plan of a series sees them.
func previewVolumes(p *metadata.SeriesPreview, today time.Time) []previewVolumeJSON {
	info := requests.VolumeInfo{Total: p.Total, Finished: p.Status == metadata.StatusEnded, Checked: true}
	listed := map[float64]metadata.PreviewVolume{}
	for _, v := range p.Volumes {
		listed[v.Number] = v
		info.Known = append(info.Known, requests.KnownVolume{Number: v.Number, Date: v.Date})
	}
	plan := requests.PlanVolumes(info, nil, nil, today)
	out := []previewVolumeJSON{}
	add := func(n float64, released, extra bool) {
		v := listed[n]
		out = append(out, previewVolumeJSON{Number: n, Title: v.Title, Author: v.Author, Date: v.Date, Released: released, Extra: extra})
	}
	for _, n := range plan.Missing {
		add(n, true, false)
	}
	for _, k := range plan.Announced {
		add(k.Number, false, false)
	}
	for _, k := range plan.Extras {
		add(k.Number, slices.Contains(plan.Released, k.Number), true)
	}
	slices.SortFunc(out, func(x, y previewVolumeJSON) int { return cmpFloat(x.Number, y.Number) })
	return out
}

// seriesWant is what names a series that is looked for in the libraries.
type seriesWant struct {
	mt      metadata.MediaType
	title   string
	authors []string
	ids     [][2]string // provider, ID
}

// findSeries returns for each want the series of that kind of library the user may see: by provider ID,
// else by normalized title and author; nil if there is none.
func (a *requestsAPI) findSeries(ctx context.Context, u *auth.User, wants []seriesWant) ([]*int64, error) {
	out := make([]*int64, len(wants))
	if len(wants) == 0 {
		return out, nil
	}
	sv, sa := seriesVisible(u)

	var or []string
	args := slices.Clone(sa)
	for _, w := range wants {
		for _, id := range w.ids {
			or = append(or, "(p.provider = ? AND p.value = ?)")
			args = append(args, strings.ToLower(id[0]), id[1])
		}
	}
	byID := map[string]int64{} // kind, provider, ID
	if len(or) > 0 {
		rows, err := a.db.QueryContext(ctx, `SELECT l.kind, p.provider, p.value, s.id FROM series_provider_ids p
			JOIN series s ON s.id = p.series_id JOIN libraries l ON l.id = s.library_id
			WHERE (`+sv+`) AND (`+strings.Join(or, " OR ")+`) ORDER BY s.id DESC`, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var kind, provider, value string
			var id int64
			if err := rows.Scan(&kind, &provider, &value, &id); err != nil {
				return nil, err
			}
			byID[kind+"\x00"+provider+"\x00"+value] = id
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		rows.Close()
	}

	type entry struct {
		id      int64
		authors string
	}
	byTitle := map[string][]entry{} // kind + normalized title
	rows, err := a.db.QueryContext(ctx, `SELECT s.id, l.kind, s.title, COALESCE(own.name, ''), COALESCE(group_concat(a.name, '|'), '')
		FROM series s JOIN libraries l ON l.id = s.library_id LEFT JOIN authors own ON own.id = s.author_id
		LEFT JOIN series_authors sa ON sa.series_id = s.id LEFT JOIN authors a ON a.id = sa.author_id
		WHERE (`+sv+`) GROUP BY s.id ORDER BY s.id`, sa...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e entry
		var kind, title, own string
		if err := rows.Scan(&e.id, &kind, &title, &own, &e.authors); err != nil {
			return nil, err
		}
		e.authors = strings.Trim(e.authors+"|"+own, "|")
		if t := metadata.NormalizeTitle(title); t != "" {
			byTitle[kind+"\x00"+t] = append(byTitle[kind+"\x00"+t], e)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i, w := range wants {
		for _, ref := range w.ids {
			if id, ok := byID[string(w.mt)+"\x00"+strings.ToLower(ref[0])+"\x00"+ref[1]]; ok && out[i] == nil {
				out[i] = &id
			}
		}
		if out[i] != nil {
			continue
		}
		for _, e := range byTitle[string(w.mt)+"\x00"+metadata.NormalizeTitle(w.title)] {
			if e.authors == "" || len(w.authors) == 0 || authorsOverlap(strings.Split(e.authors, "|"), w.authors) {
				out[i] = &e.id
				break
			}
		}
	}
	return out, nil
}

// visibleTargets are the managed libraries of the media type the user may see.
func (a *requestsAPI) visibleTargets(ctx context.Context, u *auth.User, mt metadata.MediaType) ([]importLibraryJSON, error) {
	cond, args := libraryVisible(u, "l.id")
	rows, err := a.db.QueryContext(ctx, `SELECT l.id, l.name FROM libraries l WHERE l.mode = 'managed' AND l.kind = ? AND `+cond+`
		ORDER BY l.name, l.id`, append([]any{string(mt)}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []importLibraryJSON{}
	for rows.Next() {
		var l importLibraryJSON
		if err := rows.Scan(&l.ID, &l.Name); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// commonLanguage is the most common language of the books of a library, "" if none has one.
func (a *requestsAPI) commonLanguage(ctx context.Context, libraryID int64) (string, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT language, COUNT(*) FROM books WHERE library_id = ? AND language <> ''
		GROUP BY language`, libraryID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var l string
		var n int
		if err := rows.Scan(&l, &n); err != nil {
			return "", err
		}
		if c := metadata.LanguageCode(l); c != "" {
			counts[c] += n
		}
	}
	best := ""
	for c, n := range counts {
		if n > counts[best] || (n == counts[best] && c < best) {
			best = c
		}
	}
	return best, rows.Err()
}

func (a *requestsAPI) previewSeries(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	ctx := r.Context()
	q := r.URL.Query()
	mt := metadata.MediaType(q.Get("type"))
	var refs []metadata.EntryRef
	for _, s := range q["ref"] {
		provider, id, ok := strings.Cut(s, ":")
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a ref is <provider>:<id>", "field": "refs"})
			return
		}
		refs = append(refs, metadata.EntryRef{Provider: provider, ID: id})
	}
	lang := metadata.LanguageCode(q.Get("lang"))
	libs, err := a.visibleTargets(ctx, u, mt)
	if err != nil {
		serverError(w, err)
		return
	}
	var libraryID *int64
	if target, err := a.store.ImportTarget(ctx, mt); err != nil {
		serverError(w, err)
		return
	} else if target != nil && slices.ContainsFunc(libs, func(l importLibraryJSON) bool { return l.ID == target.ID }) {
		libraryID = &target.ID
	} else if len(libs) == 1 {
		libraryID = &libs[0].ID
	}
	if libraryID != nil {
		common, err := a.commonLanguage(ctx, *libraryID)
		if err != nil {
			serverError(w, err)
			return
		}
		if common != "" {
			lang = common
		}
	}
	p, err := a.meta.ReadSeries(ctx, mt, refs, lang)
	if err != nil {
		previewError(w, err)
		return
	}
	want := seriesWant{mt: mt, title: p.Title, authors: p.Authors}
	for k, v := range p.ProviderIDs() {
		want.ids = append(want.ids, [2]string{k, v})
	}
	found, err := a.findSeries(ctx, u, []seriesWant{want})
	if err != nil {
		serverError(w, err)
		return
	}
	out := seriesPreviewJSON{MediaType: mt, Title: p.Title, Authors: append([]string{}, firstN(p.Authors, 3)...),
		Author: strings.Join(firstN(p.Authors, 3), ", "), Year: p.Year, Summary: p.Summary,
		Cover: a.coverURL(mt, p.CoverProvider, p.CoverURL), Status: p.Status, Sources: []previewSourceJSON{},
		Failed: append([]string{}, p.Failed...), Volumes: previewVolumes(p, time.Now().UTC()), SeriesID: found[0],
		Libraries: libs, LibraryID: libraryID, Language: lang, RequestStatus: startStatus(u), CanWatch: isStaff(u)}
	if p.Total > 0 {
		out.Total = &p.Total
	}
	for _, s := range p.Sources {
		out.Sources = append(out.Sources, previewSourceJSON{s.ID, s.Name})
	}
	writeJSON(w, http.StatusOK, out)
}

// previewError answers a failed ReadSeries: 502 when no provider could be read.
func previewError(w http.ResponseWriter, err error) {
	var se *metadata.SearchError
	if errors.As(err, &se) {
		writeError(w, http.StatusBadGateway, "the provider could not be read: "+se.Error())
		return
	}
	metadataError(w, err)
}

var errNoVolumeChosen = errors.New("no volume chosen")

func (a *requestsAPI) createSeries(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	ctx := r.Context()
	var in struct {
		MediaType metadata.MediaType  `json:"media_type"`
		Refs      []metadata.EntryRef `json:"refs"`
		LibraryID *int64              `json:"library_id"`
		Lang      string              `json:"lang"`
		Language  string              `json:"language"`
		Total     *int                `json:"total"`
		Numbers   []float64           `json:"numbers"`
		Watch     bool                `json:"watch"`
	}
	if !decode(w, r, &in) {
		return
	}
	bad := func(field, msg string) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg, "field": field})
	}
	if !in.MediaType.Valid() {
		bad("media_type", "unknown media type")
		return
	}
	staff := isStaff(u)
	numbers := slices.Clone(in.Numbers)
	slices.Sort(numbers)
	numbers = slices.Compact(numbers)
	switch {
	case len(numbers) > maxMissingPerCall:
		bad("numbers", "too many volumes at once")
		return
	case len(numbers) == 0 && !staff:
		bad("numbers", "choose at least one volume")
		return
	case in.Total != nil && (*in.Total < 1 || *in.Total > metadata.MaxPreviewTotal):
		bad("total", "the number of volumes must be between 1 and 1000")
		return
	}
	language := metadata.LanguageCode(in.Language)
	if language == "" && strings.TrimSpace(in.Language) != "" {
		bad("language", "unknown language")
		return
	}
	libs, err := a.visibleTargets(ctx, u, in.MediaType)
	if err != nil {
		serverError(w, err)
		return
	}
	if in.LibraryID == nil || !slices.ContainsFunc(libs, func(l importLibraryJSON) bool { return l.ID == *in.LibraryID }) {
		bad("library_id", "choose a managed library of this type")
		return
	}
	lang := language
	if lang == "" {
		lang = metadata.LanguageCode(in.Lang)
	}
	p, err := a.meta.ReadSeries(ctx, in.MediaType, in.Refs, lang)
	if err != nil {
		previewError(w, err)
		return
	}
	// The total typed in only stands in where the providers know nothing about the volumes.
	if p.Total == 0 && len(p.Volumes) == 0 && in.Total != nil {
		p.Total = *in.Total
	}
	released := []float64{}
	for _, v := range previewVolumes(p, time.Now().UTC()) {
		if v.Released {
			released = append(released, v.Number)
		}
	}

	id, created, err := a.findOrCreateSeries(ctx, p, *in.LibraryID, language, staff, func(created bool) error {
		if created && !staff && !slices.ContainsFunc(numbers, func(n float64) bool { return slices.Contains(released, n) }) {
			return errNoVolumeChosen
		}
		return nil
	})
	if errors.Is(err, errNoVolumeChosen) {
		bad("numbers", "none of these volumes can be requested")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if created && !staff {
		// A new series is kept like a librarian's one until its requests are filed, so that a scan in
		// between does not take it away.
		defer func() {
			if _, err := a.db.ExecContext(context.WithoutCancel(ctx), `UPDATE series SET wanted = ? WHERE id = ?`,
				library.WantedByReader, id); err != nil {
				slog.Error("requests: marking a series of a reader failed", "series", id, "err", err)
			}
		}()
	}

	v, err := a.store.SeriesVolumes(ctx, id)
	if err != nil {
		requestsError(w, err)
		return
	}
	// What the series itself knows (hand-kept volumes included) counts too.
	plan := requests.PlanVolumes(v.Info, nil, nil, time.Now().UTC())
	allowed := append(released, plan.Missing...)
	for _, k := range plan.Extras {
		if slices.Contains(plan.Released, k.Number) {
			allowed = append(allowed, k.Number)
		}
	}
	var want []float64
	skipped := []float64{}
	for _, n := range numbers {
		if slices.Contains(allowed, n) && !slices.Contains(v.Owned, n) && !v.Info.Hidden[n] {
			want = append(want, n)
		} else {
			skipped = append(skipped, n)
		}
	}
	ref, err := a.store.Series(ctx, id)
	if err != nil {
		requestsError(w, err)
		return
	}
	if language != "" {
		ref.Language = language
	}
	status := startStatus(u)
	var by *int64
	if status == requests.StatusApproved {
		by = &u.ID
	}
	made, existing, err := a.store.RequestVolumes(ctx, ref, want, u.ID, status, by)
	if len(made) > 0 && status == requests.StatusApproved {
		a.dl.Kick()
	}
	if err != nil {
		requestsError(w, err)
		return
	}
	if in.Watch && staff && !v.MarkedComplete {
		if err := a.store.SetWatch(ctx, id, u.ID, true, time.Now().UTC()); err != nil {
			serverError(w, err)
			return
		}
	}
	code := http.StatusOK
	if created {
		code = http.StatusCreated
		if err := a.meta.QueueSeriesRefresh(ctx, id); err != nil {
			serverError(w, err)
			return
		}
	}
	writeJSON(w, code, map[string]any{"series_id": id, "library_id": *in.LibraryID, "created": created,
		"requested": len(made), "existing": len(existing), "skipped": skipped})
}

// findOrCreateSeries returns the series of the library that p describes, creating it if there is none.
// An existing one without books is marked as wanted (by a librarian if staff). check runs before the
// transaction is committed and can call it off.
func (a *requestsAPI) findOrCreateSeries(ctx context.Context, p *metadata.SeriesPreview, libraryID int64, language string, staff bool,
	check func(created bool) error) (int64, bool, error) {
	seriesCreateMu.Lock()
	defer seriesCreateMu.Unlock()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	// Write first: the transaction takes the write lock at once and cannot fail with SQLITE_BUSY later.
	if _, err := tx.ExecContext(ctx, `UPDATE libraries SET id = id WHERE id = ?`, libraryID); err != nil {
		return 0, false, err
	}
	want := library.WantedSeries{LibraryID: libraryID, Title: p.Title, Year: p.Year, Status: p.Status, Total: p.Total,
		Language: language, Wanted: library.WantedByStaff, ProviderIDs: p.ProviderIDs()}
	if len(p.Authors) > 0 {
		want.Author = p.Authors[0]
	}
	id, created, err := library.CreateWantedSeries(ctx, tx, want)
	if err != nil {
		return 0, false, err
	}
	if err := check(created); err != nil {
		return 0, false, err
	}
	if created {
		err = a.meta.StoreSeries(ctx, tx, id, p, language)
	} else {
		err = keepSeries(ctx, tx, id, staff)
	}
	if err != nil {
		return 0, false, err
	}
	return id, created, tx.Commit()
}

// keepSeries marks an existing series without books as wanted, so the next scan does not remove it, and
// lets a librarian take over one a reader created.
func keepSeries(ctx context.Context, tx *sql.Tx, id int64, staff bool) error {
	wanted := library.WantedByReader
	if staff {
		wanted = library.WantedByStaff
	}
	_, err := tx.ExecContext(ctx, `UPDATE series SET wanted = ? WHERE id = ? AND (wanted = 0 OR wanted > ?)
		AND NOT EXISTS (SELECT 1 FROM books b WHERE b.series_id = series.id)`, wanted, id, wanted)
	return err
}

// deleteSeries removes a series without books (librarians and admins): its requests are cancelled.
func (a *requestsAPI) deleteSeries(w http.ResponseWriter, r *http.Request) {
	ref, ok := a.visibleSeries(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	hasBooks := func() (bool, error) {
		var b bool
		err := a.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM books WHERE series_id = ?)`, ref.ID).Scan(&b)
		return b, err
	}
	const conflict = "only a series without books can be removed"
	if b, err := hasBooks(); err != nil {
		serverError(w, err)
		return
	} else if b {
		writeError(w, http.StatusConflict, conflict)
		return
	}
	open, err := a.store.ActiveOfSeries(ctx, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, req := range open {
		a.dl.ForgetDownload(ctx, req)
		if _, err := a.store.Transition(ctx, req.ID, requests.Active, requests.StatusCancelled, nil, ""); err != nil &&
			!errors.Is(err, requests.ErrConflict) {
			requestsError(w, err)
			return
		}
	}
	res, err := a.db.ExecContext(ctx, `DELETE FROM series WHERE id = ? AND NOT EXISTS (SELECT 1 FROM books b WHERE b.series_id = series.id)`, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusConflict, conflict)
		return
	}
	os.Remove(library.SeriesCoverPath(a.meta.DataDir, ref.ID))
	os.Remove(library.SeriesBannerPath(a.meta.DataDir, ref.ID))
	if _, err := a.db.ExecContext(ctx, library.OrphanAuthorsSQL); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
