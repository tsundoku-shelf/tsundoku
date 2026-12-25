package server

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
)

// metadataAPI configures metadata providers (admins) and starts and reviews automatic matching
// (librarians and admins). Network access happens in background jobs, never in a request.
// Like everything else it only reaches what the signed-in user may see.
type metadataAPI struct {
	db   *sql.DB
	svc  *metadata.Service
	libs *libraryAPI
	box  *secrets.Box // signs the candidate cover addresses (see coverSig)
}

func (a *metadataAPI) routes(r chi.Router) {
	admin := r.With(requireRole(auth.RoleAdmin))
	admin.Get("/metadata/providers", a.listProviders)
	admin.Put("/metadata/providers/{provider}", a.updateProvider)
	admin.Put("/metadata/priority/{mediaType}", a.setPriority)
	admin.Get("/metadata/settings", a.getSettings)
	admin.Put("/metadata/settings", a.putSettings)
	admin.Get("/admin/metadata/match-corpus", a.matchCorpus)

	lib := r.With(requireRole(auth.RoleLibrarian))
	lib.Get("/metadata/jobs", a.jobs)
	lib.Post("/libraries/{id}/metadata/refresh", a.refreshLibrary)
	lib.Get("/libraries/{id}/metadata/review", a.review)
	lib.Post("/libraries/{id}/metadata/writeback", a.writeLibrary)
	lib.Post("/series/{id}/metadata/refresh", a.refreshTarget(metadata.TargetSeries))
	lib.Get("/series/{id}/metadata/matches", a.matches(metadata.TargetSeries))
	lib.Post("/series/{id}/metadata/match", a.match(metadata.TargetSeries))
	lib.Post("/books/{id}/metadata/refresh", a.refreshTarget(metadata.TargetBook))
	lib.Get("/books/{id}/metadata/matches", a.matches(metadata.TargetBook))
	lib.Post("/books/{id}/metadata/match", a.match(metadata.TargetBook))
	a.editRoutes(lib)
}

type providerJSON struct {
	ID                  string                     `json:"id"`
	Name                string                     `json:"name"`
	MediaTypes          []metadata.MediaType       `json:"media_types"`
	Capabilities        metadata.Capabilities      `json:"capabilities"`
	Enabled             bool                       `json:"enabled"`
	RequiresCredentials bool                       `json:"requires_credentials"`
	Description         string                     `json:"description"`
	KeyURL              string                     `json:"key_url"`         // where to request a key; empty if there is none
	Paid                bool                       `json:"paid"`            // the key costs money
	DefaultEnabled      bool                       `json:"default_enabled"` // state before an admin decides
	CredentialsSet      bool                       `json:"credentials_set"` // the credentials themselves are never returned
	CredentialFields    []credentialFieldJSON      `json:"credential_fields"`
	Scraper             bool                       `json:"scraper"`        // reads web pages, not an API
	SettingFields       []settingFieldJSON         `json:"setting_fields"` // options rendered as selects
	Settings            map[string]any             `json:"settings"`
	DefaultRate         metadata.Rate              `json:"default_rate"`
	Priority            map[metadata.MediaType]int `json:"priority"` // position per media type, 0 = asked first
}

// credentialFieldJSON is an input of the credentials form. A provider with one field takes the
// value as its credentials; with several, the web UI sends them as a JSON object keyed by name.
type credentialFieldJSON struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Secret bool   `json:"secret"`
}

// settingFieldJSON is an option of a provider with a list of allowed values.
type settingFieldJSON struct {
	Name    string              `json:"name"`
	Default string              `json:"default"`
	Options []settingOptionJSON `json:"options"`
}

type settingOptionJSON struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

func (a *metadataAPI) provider(r *http.Request, info metadata.Info) (providerJSON, error) {
	cfg, err := a.svc.Registry.Config(r.Context(), info.ID)
	if err != nil {
		return providerJSON{}, err
	}
	p := providerJSON{ID: info.ID, Name: info.Name, MediaTypes: info.MediaTypes, Capabilities: info.Capabilities,
		Enabled: cfg.Enabled, RequiresCredentials: info.RequiresCredentials, CredentialsSet: cfg.CredentialsSet,
		Description: info.Description, KeyURL: info.KeyURL, Paid: info.Paid, DefaultEnabled: info.DefaultEnabled,
		Settings: cfg.Settings, DefaultRate: info.Rate, Priority: map[metadata.MediaType]int{}}
	for _, f := range info.Fields() {
		p.CredentialFields = append(p.CredentialFields, credentialFieldJSON{Name: f.Name, Label: f.Label, Secret: f.Secret})
	}
	p.Scraper = info.Scraper
	p.SettingFields = []settingFieldJSON{}
	for _, f := range info.SettingFields {
		sf := settingFieldJSON{Name: f.Name, Default: f.Default, Options: []settingOptionJSON{}}
		for _, o := range f.Options {
			sf.Options = append(sf.Options, settingOptionJSON{Value: o.Value, Label: o.Label})
		}
		p.SettingFields = append(p.SettingFields, sf)
	}
	if p.Settings == nil {
		p.Settings = map[string]any{}
	}
	for _, mt := range info.MediaTypes {
		order, err := a.svc.Registry.Priority(r.Context(), mt)
		if err != nil {
			return p, err
		}
		for i, id := range order {
			if id == info.ID {
				p.Priority[mt] = i
			}
		}
	}
	return p, nil
}

func (a *metadataAPI) listProviders(w http.ResponseWriter, r *http.Request) {
	out := []providerJSON{}
	for _, info := range a.svc.Registry.Infos() {
		p, err := a.provider(r, info)
		if err != nil {
			serverError(w, err)
			return
		}
		out = append(out, p)
	}
	writeJSON(w, http.StatusOK, out)
}

// metadataError answers errors of the metadata package.
func metadataError(w http.ResponseWriter, err error) {
	var inv *metadata.InvalidError
	var se *metadata.SearchError
	var le *metadata.LockedError
	switch {
	case errors.As(err, &le):
		writeError(w, http.StatusConflict, le.Error())
	case errors.As(err, &inv):
		writeInvalid(w, inv)
	case errors.As(err, &se):
		// The provider's answer, not ours: 503 if it is only busy, 502 if it failed.
		status, msg := http.StatusBadGateway, "the provider failed: "
		if se.Temporary() {
			status, msg = http.StatusServiceUnavailable, "the provider is busy or unreachable, try again later: "
		}
		code, retry := metadata.FailureCode(se.Err)
		if retry > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		}
		writeJSON(w, status, map[string]string{"error": msg + se.Error(), "code": code, "provider": se.Provider})
	case errors.Is(err, metadata.ErrUnknownProvider):
		writeError(w, http.StatusNotFound, "unknown provider")
	case errors.Is(err, metadata.ErrTargetGone), errors.Is(err, metadata.ErrNotFound), errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, metadata.ErrNoProviders):
		writeError(w, http.StatusConflict, err.Error())
	default:
		serverError(w, err)
	}
}

func (a *metadataAPI) updateProvider(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "provider")
	info, ok := a.svc.Registry.Info(id)
	if !ok {
		writeError(w, http.StatusNotFound, "unknown provider")
		return
	}
	var in struct {
		Enabled     *bool          `json:"enabled"`
		Settings    map[string]any `json:"settings"`
		Credentials *string        `json:"credentials"` // "" removes the stored credentials
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Credentials != nil {
		c := strings.TrimSpace(*in.Credentials)
		if len(c) > 4096 {
			writeError(w, http.StatusBadRequest, "credentials are too long")
			return
		}
		if c != "" {
			if err := metadata.ValidateCredentials(info, c); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		in.Credentials = &c
	}
	if err := a.svc.Registry.Update(r.Context(), id, metadata.ConfigUpdate{
		Enabled: in.Enabled, Settings: in.Settings, Credentials: in.Credentials}); err != nil {
		metadataError(w, err)
		return
	}
	p, err := a.provider(r, info)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (a *metadataAPI) setPriority(w http.ResponseWriter, r *http.Request) {
	mt := metadata.MediaType(chi.URLParam(r, "mediaType"))
	if !mt.Valid() {
		writeError(w, http.StatusNotFound, "media type must be book, manga or comic")
		return
	}
	var in struct {
		Providers []string `json:"providers"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := a.svc.Registry.SetPriority(r.Context(), mt, in.Providers); err != nil {
		metadataError(w, err)
		return
	}
	order, err := a.svc.Registry.Priority(r.Context(), mt)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"media_type": mt, "providers": order})
}

func (a *metadataAPI) getSettings(w http.ResponseWriter, r *http.Request) {
	st, err := a.svc.Settings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// matchCorpus exports the decided matches with their queries and candidates, to replay the matching
// offline (see docs/metadata.md). ?limit=N bounds the number of cases.
func (a *metadataAPI) matchCorpus(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	c, err := a.svc.ExportCorpus(r.Context(), limit)
	if err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="match-corpus.json"`)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, c)
}

func (a *metadataAPI) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PreferPlotSummaries *bool `json:"prefer_plot_summaries"`
	}
	if !decode(w, r, &in) {
		return
	}
	st, err := a.svc.Settings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if in.PreferPlotSummaries != nil {
		st.PreferPlotSummaries = *in.PreferPlotSummaries
	}
	if err := a.svc.SetSettings(r.Context(), st); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *metadataAPI) jobs(w http.ResponseWriter, r *http.Request) {
	c, err := a.svc.Queue.Counts(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"queue":                  c,
		"idle":                   c.Queued+c.Delayed+c.Running == 0,
		"refresh_interval_hours": a.svc.RefreshInterval.Hours(),
	})
}

// canSeeTarget answers 404 and returns false if the series or book does not exist for the user.
func (a *metadataAPI) canSeeTarget(w http.ResponseWriter, r *http.Request, t metadata.Target) bool {
	canSee := canSeeBook
	if t.Type == metadata.TargetSeries {
		canSee = canSeeSeries
	}
	found, err := canSee(r.Context(), a.db, currentUser(r), t.ID)
	if err != nil {
		serverError(w, err)
		return false
	}
	if !found {
		writeError(w, http.StatusNotFound, string(t.Type)+" not found")
		return false
	}
	return true
}

func (a *metadataAPI) refreshTarget(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		if err := a.svc.Refresh(r.Context(), t); err != nil {
			metadataError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"queued": 1})
	}
}

func (a *metadataAPI) refreshLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.libs.canSeeLibrary(w, r, id) {
		return
	}
	n, err := a.svc.RefreshLibrary(r.Context(), id)
	if err != nil {
		metadataError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": n})
}

// writeLibrary queues writing the metadata of a managed library into its files. Files that already
// carry it are not touched.
func (a *metadataAPI) writeLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.libs.canSeeLibrary(w, r, id) {
		return
	}
	n, err := a.svc.WriteLibrary(r.Context(), id)
	switch {
	case errors.Is(err, metadata.ErrLibraryReadOnly), errors.Is(err, metadata.ErrWritebackOff):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": n})
}

func (a *metadataAPI) matches(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		m, err := a.svc.Matches(r.Context(), t)
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, m)
	}
}

// match confirms a candidate, sets an external ID by hand, or rejects the candidates. A reject
// without provider rejects the pending candidates of all providers of the entry.
func (a *metadataAPI) match(typ metadata.TargetType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t := metadata.Target{Type: typ, ID: id}
		if !a.canSeeTarget(w, r, t) {
			return
		}
		var in struct {
			Provider   string `json:"provider"`
			Action     string `json:"action"` // confirm, set or reject
			ExternalID string `json:"external_id"`
		}
		if !decode(w, r, &in) {
			return
		}
		m, err := a.svc.Resolve(r.Context(), t, in.Provider, in.Action, in.ExternalID)
		if err != nil {
			metadataError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, m)
	}
}

type reviewItem struct {
	TargetType string `json:"target_type"` // series or book
	TargetID   int64  `json:"target_id"`
	Title      string `json:"title"`
	CoverURL   string `json:"cover_url"`
	// Providers are the providers with a pending suggestion for the entry.
	Providers []string `json:"providers"`
	// Score is the best score over the providers.
	Score float64 `json:"score"`
	// LocalCount is the number of books of the series in the library (of the book's series for a book).
	LocalCount int `json:"local_count"`
	// Candidates of all pending providers, best first.
	Candidates []candidateJSON `json:"candidates"`
}

// review lists the entries of a library that wait for a decision, one item per entry with the
// candidates of all its pending providers. Pending matches have their own partial index, so this is
// a range scan however large the library is.
func (a *metadataAPI) review(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !a.libs.canSeeLibrary(w, r, id) {
		return
	}
	u := currentUser(r)
	sv, sargs := seriesVisible(u)
	bv, bargs := bookVisible(u)
	const from = `
		FROM metadata_matches m
		LEFT JOIN series s ON m.target_type = 'series' AND s.id = m.target_id
		LEFT JOIN books b ON m.target_type = 'book' AND b.id = m.target_id
		WHERE m.library_id = ? AND m.status = 'pending' AND `
	// Suggestions of a provider that is no longer built in cannot be confirmed, so they are not listed.
	// The unary plus keeps the query on the index for library and target.
	var known []any
	for _, info := range a.svc.Registry.Infos() {
		known = append(known, info.ID)
	}
	isKnown := `+m.provider IN (` + strings.TrimSuffix(strings.Repeat("?, ", len(known)), ", ") + `) AND `
	cond := `((m.target_type = 'series' AND ` + sv + `) OR (m.target_type = 'book' AND ` + bv + `))`
	cond = isKnown + cond
	args := append(append(append([]any{id}, known...), sargs...), bargs...)

	// First the page of distinct entries, then their pending rows.
	limit, offset := paging(r)
	rows, err := a.db.QueryContext(r.Context(), `
		SELECT m.target_type, m.target_id, COALESCE(s.title, b.title),
		       (SELECT COUNT(*) FROM books lb WHERE lb.series_id = COALESCE(s.id, b.series_id)), `+unixUpdated+from+cond+`
		GROUP BY m.target_type, m.target_id
		ORDER BY m.target_type, m.target_id LIMIT ? OFFSET ?`, append(slices.Clone(args), limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	items := []reviewItem{}
	type entry struct {
		typ string
		id  int64
	}
	index := map[entry]int{}
	for rows.Next() {
		var it reviewItem
		var title sql.NullString
		var version int64
		if err := rows.Scan(&it.TargetType, &it.TargetID, &title, &it.LocalCount, &version); err != nil {
			serverError(w, err)
			return
		}
		it.Title = title.String
		it.Providers = []string{}
		it.Candidates = []candidateJSON{}
		it.CoverURL = "/api/v1/series/" + strconv.FormatInt(it.TargetID, 10) + "/cover"
		if it.TargetType == "book" {
			it.CoverURL = bookCoverURL(it.TargetID, version)
		}
		index[entry{it.TargetType, it.TargetID}] = len(items)
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	rows.Close()

	if len(items) > 0 {
		ph := make([]string, len(items))
		pargs := []any{id}
		for i, it := range items {
			ph[i] = "(?, ?)"
			pargs = append(pargs, it.TargetType, it.TargetID)
		}
		prows, err := a.db.QueryContext(r.Context(), `
			SELECT m.target_type, m.target_id, m.provider, m.score, m.candidates FROM metadata_matches m
			WHERE m.library_id = ? AND m.status = 'pending' AND (m.target_type, m.target_id) IN (VALUES `+strings.Join(ph, ", ")+`)
			AND `+strings.TrimSuffix(isKnown, " AND ")+`
			ORDER BY m.target_type, m.target_id, m.provider`, append(pargs, known...)...)
		if err != nil {
			serverError(w, err)
			return
		}
		defer prows.Close()
		found := make([][]metadata.Candidate, len(items))
		for prows.Next() {
			var typ, provider string
			var tid int64
			var score sql.NullFloat64
			var cands sql.NullString
			if err := prows.Scan(&typ, &tid, &provider, &score, &cands); err != nil {
				serverError(w, err)
				return
			}
			i, ok := index[entry{typ, tid}]
			if !ok {
				continue
			}
			it := &items[i]
			it.Providers = append(it.Providers, provider)
			it.Score = max(it.Score, score.Float64)
			var cs []metadata.Candidate
			if cands.String != "" {
				_ = json.Unmarshal([]byte(cands.String), &cs)
			}
			for j := range cs {
				if cs[j].Provider == "" {
					cs[j].Provider = provider
				}
			}
			found[i] = append(found[i], cs...)
		}
		if err := prows.Err(); err != nil {
			serverError(w, err)
			return
		}
		for i := range items {
			cs := found[i]
			// Best first: by rank, else by score.
			slices.SortStableFunc(cs, func(x, y metadata.Candidate) int {
				return cmp.Compare(candidateRank(y), candidateRank(x))
			})
			items[i].Candidates = a.withCoverProxy(metadata.Target{Type: metadata.TargetType(items[i].TargetType), ID: items[i].TargetID}, cs)
		}
	}

	var total int
	if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM (SELECT 1`+from+cond+` GROUP BY m.target_type, m.target_id)`, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": items})
}

// candidateRank is what candidates are ordered by: the rank, else the score.
func candidateRank(c metadata.Candidate) float64 {
	if c.Rank != 0 {
		return c.Rank
	}
	return c.Score
}
