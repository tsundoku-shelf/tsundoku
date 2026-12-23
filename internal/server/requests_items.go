package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
)

// What users ask for. Everyone who is signed in may search and file requests; readers see only their
// own, librarians and admins see everyone's and decide on them. See docs/requests.md.

func (a *requestsAPI) itemRoutes(r chi.Router) {
	r.Get("/requests/search", a.search)
	r.Get("/requests/cover", a.cover)
	r.Get("/requests", a.list)
	r.Post("/requests", a.create)
	r.Post("/requests/dismiss", a.dismissFinished)
	r.Post("/requests/{id}/cancel", a.cancel)
	r.Post("/requests/{id}/dismiss", a.dismiss)
	staff := r.With(requireRole(auth.RoleLibrarian))
	staff.Post("/requests/{id}/approve", a.approve)
	staff.Post("/requests/{id}/deny", a.deny)
	a.downloadRoutes(staff)
}

func isStaff(u *auth.User) bool { return u.Role.AtLeast(auth.RoleLibrarian) }

// coverURL is where the browser gets the cover of a title: our own proxy, because the page may only
// load images from our origin and the providers should not see the readers' browsers.
// The address carries a signature (see secrets.Box.Sign), so only covers that the server itself
// handed out can be fetched; the endpoint is no open image fetcher for every signed-in user.
func (a *requestsAPI) coverURL(mt metadata.MediaType, provider, raw string) string {
	if raw == "" || provider == "" {
		return ""
	}
	return "/api/v1/requests/cover?type=" + string(mt) + "&provider=" + url.QueryEscape(provider) + "&url=" + url.QueryEscape(raw) +
		"&sig=" + a.box.Sign(coverSigContext, string(mt), provider, raw)
}

const coverSigContext = "request-cover"

// coverURLSigContext signs the provider address a client may send back when it requests a title. It is a
// separate context from the display signature, so a signature taken from a proxy address is not a
// permit to store an address, and the other way round.
const coverURLSigContext = "request-cover-url"

// coverSig is the proof that the server itself handed out this provider address for this media type.
func (a *requestsAPI) coverSig(mt metadata.MediaType, provider, raw string) string {
	if raw == "" || provider == "" {
		return ""
	}
	return a.box.Sign(coverURLSigContext, string(mt), provider, raw)
}

func (a *requestsAPI) cover(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	mt := metadata.MediaType(q.Get("type"))
	if !mt.Valid() {
		writeError(w, http.StatusBadRequest, "unknown media type")
		return
	}
	if !a.box.Verify(q.Get("sig"), coverSigContext, string(mt), q.Get("provider"), q.Get("url")) {
		writeError(w, http.StatusForbidden, "invalid cover signature")
		return
	}
	// A cover that does not come in time is not worth waiting for: the page shows a placeholder.
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	data, err := a.meta.FetchLookupImage(ctx, mt, q.Get("provider"), q.Get("url"))
	var inv *metadata.InvalidError
	switch {
	case err == nil:
	case errors.As(err, &inv), errors.Is(err, metadata.ErrUnknownProvider), errors.Is(err, metadata.ErrNotFound):
		metadataError(w, err)
		return
	default:
		writeError(w, http.StatusBadGateway, "the cover could not be fetched")
		return
	}
	writeCoverImage(w, r, data)
}

// hitJSON is a search result.
type hitJSON struct {
	Key        string                 `json:"key"`
	MediaType  metadata.MediaType     `json:"media_type"`
	Provider   string                 `json:"provider"`
	ProviderID string                 `json:"provider_id"`
	Title      string                 `json:"title"`
	Author     string                 `json:"author"`
	Authors    []string               `json:"authors"`
	Year       int                    `json:"year"`
	Volume     *float64               `json:"volume"`
	ISBN       string                 `json:"isbn"`
	Summary    string                 `json:"summary"`
	Cover      string                 `json:"cover"`
	CoverURL   string                 `json:"cover_url"` // the provider's address, sent back when requesting
	CoverSig   string                 `json:"cover_sig"` // proves cover_url came from us; sent back with it
	Series     string                 `json:"series"`    // set when the title names a volume of a series
	Editions   []editionJSON          `json:"editions"`
	Sources    []metadata.ProviderRef `json:"sources"`
	InLibrary  bool                   `json:"in_library"`
	Requested  bool                   `json:"requested"`
	Kind       string                 `json:"kind"`    // "series" or "book"
	Volumes    int                    `json:"volumes"` // of a series; 0 unknown
	Status     string                 `json:"status"`
	Collection bool                   `json:"collection"` // omnibus, box set ...
	SeriesID   *int64                 `json:"series_id"`  // series hits: the series in a library
	Refs       []metadata.EntryRef    `json:"refs"`       // series hits: for GET and POST /requests/series
}

// editionJSON is one provider's entry of a hit that was merged from several.
type editionJSON struct {
	Provider     string `json:"provider"`
	ProviderName string `json:"provider_name"`
	ProviderID   string `json:"provider_id"`
	Title        string `json:"title"`
	Year         int    `json:"year"`
	ISBN         string `json:"isbn"`
	Cover        string `json:"cover"`
}

func (a *requestsAPI) search(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	q := r.URL.Query()
	var types []metadata.MediaType
	switch t := q.Get("type"); t {
	case "", "all":
		types = metadata.MediaTypes
	default:
		if !metadata.MediaType(t).Valid() {
			writeError(w, http.StatusBadRequest, "unknown media type")
			return
		}
		types = []metadata.MediaType{metadata.MediaType(t)}
	}
	ctx := metadata.WithLanguage(r.Context(), q.Get("lang"))
	// One lookup per type, and one for the series of books (manga and comic hits are series already).
	type lookup struct {
		mt     metadata.MediaType
		series bool
		res    *metadata.LookupResult
		err    error
	}
	var lookups []*lookup
	for _, mt := range types {
		if mt == metadata.MediaBook {
			lookups = append(lookups, &lookup{mt: mt, series: true})
		}
		lookups = append(lookups, &lookup{mt: mt})
	}
	var wg sync.WaitGroup
	for _, l := range lookups {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.series {
				l.res, l.err = a.meta.LookupSeries(ctx, l.mt, q.Get("q"))
			} else {
				l.res, l.err = a.meta.Lookup(ctx, l.mt, q.Get("q"))
			}
		}()
	}
	wg.Wait()
	var hits []metadata.Hit
	failed := []string{}
	asked := map[[2]string]bool{} // media type and provider name
	for _, l := range lookups {
		if l.err != nil {
			metadataError(w, l.err)
			return
		}
		hits = append(hits, l.res.Hits...)
		for _, name := range l.res.Asked {
			asked[[2]string{string(l.mt), name}] = true
		}
		for _, f := range l.res.Failed {
			if !slices.Contains(failed, f) {
				failed = append(failed, f)
			}
		}
	}
	providers := len(asked)
	if len(types) > 1 {
		// The same work may be found under several types.
		hits = metadata.MergeHits(hits)
	}
	slices.SortStableFunc(hits, func(x, y metadata.Hit) int {
		switch {
		case x.Score > y.Score:
			return -1
		case x.Score < y.Score:
			return 1
		}
		return 0
	})
	items, err := a.hitViews(r.Context(), u, hits)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "providers": providers, "failed": failed})
}

func (a *requestsAPI) hitViews(ctx context.Context, u *auth.User, hits []metadata.Hit) ([]hitJSON, error) {
	out := make([]hitJSON, len(hits))
	open := map[metadata.MediaType][]*requests.Request{}
	for i, h := range hits {
		isbn := ""
		for _, s := range h.ISBNs {
			if isbn = metadata.NormalizeISBN(s); isbn != "" {
				break
			}
		}
		out[i] = hitJSON{Key: h.Provider + ":" + h.ExternalID, MediaType: h.MediaType, Provider: h.Provider, ProviderID: h.ExternalID,
			Title: h.Title, Author: strings.Join(firstN(h.Authors, 3), ", "), Authors: append([]string{}, firstN(h.Authors, 3)...), Year: h.Year, ISBN: isbn, Summary: h.Summary,
			Cover: a.coverURL(h.MediaType, h.Provider, h.CoverURL), CoverURL: h.CoverURL, CoverSig: a.coverSig(h.MediaType, h.Provider, h.CoverURL), Sources: h.Sources, Editions: []editionJSON{},
			Kind: h.Kind, Collection: h.Collection, Status: h.Status, Refs: []metadata.EntryRef{}}
		if h.Kind == metadata.KindSeries {
			// Unique beside a book hit with the same ID.
			out[i].Key, out[i].Volumes = "series:"+out[i].Key, h.SeriesCount
			out[i].Refs = append(out[i].Refs, firstRefs(h.Refs, metadata.MaxSeriesRefs)...)
		}
		if h.MediaType == metadata.MediaBook && h.Kind != metadata.KindSeries {
			if p := metadata.ParseTitle(h.Title); p.Volume != nil && p.Title != "" {
				out[i].Series, out[i].Volume = p.Title, p.Volume
			}
		}
		for _, e := range h.Editions {
			out[i].Editions = append(out[i].Editions, editionJSON{Provider: e.Provider, ProviderName: e.ProviderName, ProviderID: e.ExternalID,
				Title: e.Title, Year: e.Year, ISBN: e.ISBN, Cover: a.coverURL(h.MediaType, e.Provider, e.CoverURL)})
		}
		if _, ok := open[h.MediaType]; !ok {
			l, err := a.store.Active(ctx, h.MediaType)
			if err != nil {
				return nil, err
			}
			open[h.MediaType] = l
		}
		n := &requests.NewRequest{MediaType: h.MediaType, Title: out[i].Title, Author: out[i].Author, ISBN: isbn, Provider: h.Provider, ProviderID: h.ExternalID}
		out[i].Requested = slices.ContainsFunc(open[h.MediaType], func(r *requests.Request) bool { return r.Same(n) })
	}
	var seeSeries, seeBooks sqlCond
	seeSeries.cond, seeSeries.args = seriesVisible(u)
	seeBooks.cond, seeBooks.args = bookVisible(u)
	lib, err := a.inLibrary(ctx, hits, seeSeries, seeBooks)
	if err != nil {
		return nil, err
	}
	var wants []seriesWant
	var series []int
	for i, h := range hits {
		out[i].InLibrary = lib[i]
		if h.Kind == metadata.KindSeries {
			want := seriesWant{mt: h.MediaType, title: h.Title, authors: h.Authors}
			for _, ref := range h.Refs {
				want.ids = append(want.ids, [2]string{ref.Provider, ref.ID})
			}
			wants, series = append(wants, want), append(series, i)
		}
	}
	found, err := a.findSeries(ctx, u, wants)
	if err != nil {
		return nil, err
	}
	for j, i := range series {
		out[i].SeriesID, out[i].InLibrary = found[j], found[j] != nil
	}
	return out, nil
}

func firstRefs(refs []metadata.EntryRef, n int) []metadata.EntryRef {
	return refs[:min(len(refs), n)]
}

func firstN(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// sqlCond is an SQL condition with its arguments.
type sqlCond struct {
	cond string
	args []any
}

// hasBooksOrPlain leaves out wanted series that have no book yet: they are not a copy of a book.
const hasBooksOrPlain = `(s.wanted = 0 OR EXISTS (SELECT 1 FROM books wb WHERE wb.series_id = s.id))`

// inLibrary tells for each hit whether the library the user may see has it already: by ISBN, by the
// provider's ID, else by normalized title and author. series and books limit the search to what the user
// may see (on a series "s" and a book "b"), so a title of a library the user cannot see is not given away.
func (a *requestsAPI) inLibrary(ctx context.Context, hits []metadata.Hit, series, books sqlCond) ([]bool, error) {
	res := make([]bool, len(hits))
	if len(hits) == 0 {
		return res, nil
	}
	sv, sa := series.cond, series.args
	bv, ba := books.cond, books.args

	// ISBN and provider IDs.
	isbns := map[string]bool{}
	ids := map[[2]string]bool{}
	for _, h := range hits {
		for _, s := range h.ISBNs {
			if n := metadata.NormalizeISBN(s); n != "" {
				isbns[n] = true
			}
		}
		ids[[2]string{h.Provider, h.ExternalID}] = true
	}
	if len(isbns) > 0 {
		args := append([]any{}, ba...)
		var in []string
		for n := range isbns {
			in = append(in, "?")
			args = append(args, n)
		}
		rows, err := a.db.QueryContext(ctx, `SELECT DISTINCT REPLACE(b.isbn, '-', '') FROM books b WHERE (`+bv+`) AND REPLACE(b.isbn, '-', '') IN (`+strings.Join(in, ",")+`)`, args...)
		if err != nil {
			return nil, err
		}
		found := map[string]bool{}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				rows.Close()
				return nil, err
			}
			found[s] = true
		}
		rows.Close()
		for i, h := range hits {
			for _, s := range h.ISBNs {
				if found[metadata.NormalizeISBN(s)] && metadata.NormalizeISBN(s) != "" {
					res[i] = true
				}
			}
		}
	}
	for _, q := range []struct {
		cond string
		args []any
	}{
		{`SELECT p.provider, p.value FROM series_provider_ids p JOIN series s ON s.id = p.series_id WHERE (` + sv + `) AND ` + hasBooksOrPlain + ` AND (`, sa},
		{`SELECT p.provider, p.value FROM book_provider_ids p JOIN books b ON b.id = p.book_id WHERE (` + bv + `) AND (`, ba},
	} {
		args := append([]any{}, q.args...)
		var or []string
		for k := range ids {
			or = append(or, "(p.provider = ? AND p.value = ?)")
			args = append(args, k[0], k[1])
		}
		rows, err := a.db.QueryContext(ctx, q.cond+strings.Join(or, " OR ")+")", args...)
		if err != nil {
			return nil, err
		}
		found := map[[2]string]bool{}
		for rows.Next() {
			var p, v string
			if err := rows.Scan(&p, &v); err != nil {
				rows.Close()
				return nil, err
			}
			found[[2]string{p, v}] = true
		}
		rows.Close()
		for i, h := range hits {
			if found[[2]string{h.Provider, h.ExternalID}] {
				res[i] = true
			}
		}
	}

	// Title and author, within the kind of library.
	type entry struct{ kind, title, authors string }
	var entries []entry
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`SELECT l.kind, s.title, COALESCE(group_concat(a.name, '|'), '')
			FROM series s JOIN libraries l ON l.id = s.library_id
			LEFT JOIN series_authors sa ON sa.series_id = s.id LEFT JOIN authors a ON a.id = sa.author_id
			WHERE (` + sv + `) AND ` + hasBooksOrPlain + ` GROUP BY s.id`, sa},
		{`SELECT l.kind, b.title, COALESCE(group_concat(a.name, '|'), '')
			FROM books b JOIN libraries l ON l.id = b.library_id
			LEFT JOIN book_authors ba ON ba.book_id = b.id LEFT JOIN authors a ON a.id = ba.author_id
			WHERE b.series_id IS NULL AND (` + bv + `) GROUP BY b.id`, ba},
	} {
		rows, err := a.db.QueryContext(ctx, q.sql, q.args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var e entry
			if err := rows.Scan(&e.kind, &e.title, &e.authors); err != nil {
				rows.Close()
				return nil, err
			}
			entries = append(entries, e)
		}
		rows.Close()
	}
	byTitle := map[string][]string{} // kind + normalized title -> author lists
	for _, e := range entries {
		if t := metadata.NormalizeTitle(e.title); t != "" {
			k := e.kind + "\x00" + t
			byTitle[k] = append(byTitle[k], e.authors)
		}
	}
	for i, h := range hits {
		if res[i] {
			continue
		}
		cands := byTitle[string(h.MediaType)+"\x00"+metadata.NormalizeTitle(h.Title)]
		for _, authors := range cands {
			if authors == "" || len(h.Authors) == 0 || authorsOverlap(strings.Split(authors, "|"), h.Authors) {
				res[i] = true
				break
			}
		}
	}
	return res, nil
}

func authorsOverlap(a, b []string) bool {
	key := func(s string) string {
		f := strings.Fields(metadata.NormalizeTitle(s))
		slices.Sort(f)
		return strings.Join(f, " ")
	}
	for _, x := range a {
		for _, y := range b {
			if kx := key(x); kx != "" && kx == key(y) {
				return true
			}
		}
	}
	return false
}

// requestJSON is a request as the web UI shows it.
type requestJSON struct {
	ID           int64              `json:"id"`
	MediaType    metadata.MediaType `json:"media_type"`
	Title        string             `json:"title"`
	Author       string             `json:"author"`
	Volume       *float64           `json:"volume"`
	Year         int                `json:"year"`
	ISBN         string             `json:"isbn"`
	Provider     string             `json:"provider"`
	ProviderID   string             `json:"provider_id"`
	Cover        string             `json:"cover"`
	CoverURL     string             `json:"cover_url"` // the provider's address, to request the same title again
	CoverSig     string             `json:"cover_sig"` // proves cover_url came from us; sent back with it
	Description  string             `json:"description"`
	Language     string             `json:"language"`
	SeriesID     *int64             `json:"series_id"`
	Series       string             `json:"series"`  // series name of a volume request, if stored apart from the title
	BookID       *int64             `json:"book_id"` // the volume an import created
	Status       requests.Status    `json:"status"`
	StatusDetail string             `json:"status_detail"`
	Download     *downloadJSON      `json:"download"`       // while downloading or importing
	NextSearchAt *time.Time         `json:"next_search_at"` // when the worker looks again, while searching
	LastSearchAt *time.Time         `json:"last_search_at"` // librarians and admins
	Attempts     int                `json:"search_attempts"`
	CanPick      bool               `json:"can_pick"`         // choose a release, search again
	CanControl   bool               `json:"can_control"`      // pause, resume
	CanRemove    bool               `json:"can_remove"`       // take the download out of the client
	CanRetry     bool               `json:"can_retry_import"` // import the finished download again
	RequestedBy  string             `json:"requested_by"`     // only for librarians and admins
	Mine         bool               `json:"mine"`
	CanApprove   bool               `json:"can_approve"`
	CanDeny      bool               `json:"can_deny"`
	CanCancel    bool               `json:"can_cancel"`
	DecidedAt    *time.Time         `json:"decided_at"`
	CreatedAt    time.Time          `json:"created_at"`
	UpdatedAt    time.Time          `json:"updated_at"`
}

func (a *requestsAPI) requestView(u *auth.User, r *requests.Request) requestJSON {
	staff, mine := isStaff(u), r.UserID == u.ID
	v := requestJSON{ID: r.ID, MediaType: r.MediaType, Title: r.Title, Author: r.Author, Volume: r.Volume, Year: r.Year,
		ISBN: r.ISBN, Provider: r.Provider, ProviderID: r.ProviderID, Cover: a.coverURL(r.MediaType, r.Provider, r.CoverURL), CoverURL: r.CoverURL, CoverSig: a.coverSig(r.MediaType, r.Provider, r.CoverURL),
		Description: r.Description, Language: r.Language, SeriesID: r.SeriesID, Series: r.Series, BookID: r.BookID, Status: r.Status, StatusDetail: r.StatusDetail,
		Mine: mine, DecidedAt: r.DecidedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	v.Download = downloadView(r, staff)
	if r.Status == requests.StatusSearching {
		v.NextSearchAt = r.NextSearchAt
	}
	if staff {
		v.RequestedBy = r.UserName
		v.LastSearchAt, v.Attempts = r.LastSearchAt, r.SearchAttempts
		v.CanPick = canSearch(r)
		v.CanControl = r.Status == requests.StatusDownloading
		v.CanRemove = r.Status == requests.StatusDownloading || r.Status == requests.StatusImporting
		v.CanRetry = (r.Status == requests.StatusFailed || r.Status == requests.StatusImporting) && r.DownloadPath != ""
	} else {
		v.StatusDetail = publicDetail(v.StatusDetail)
		if r.Status == requests.StatusFailed && r.DownloadPath != "" {
			v.StatusDetail = "import failed" // the real reason names folders of the server
		}
	}
	v.CanApprove = staff && r.Status == requests.StatusPending
	v.CanDeny = staff && (r.Status == requests.StatusPending || r.Status == requests.StatusApproved)
	v.CanCancel = r.Status.IsActive() && (staff || (mine && (r.Status == requests.StatusPending || r.Status == requests.StatusApproved)))
	return v
}

type createInput struct {
	MediaType   metadata.MediaType `json:"media_type"`
	Title       string             `json:"title"`
	Author      string             `json:"author"`
	Volume      *float64           `json:"volume"`
	Year        int                `json:"year"`
	ISBN        string             `json:"isbn"`
	Provider    string             `json:"provider"`
	ProviderID  string             `json:"provider_id"`
	CoverURL    string             `json:"cover_url"`
	CoverSig    string             `json:"cover_sig"` // from the lookup hit or request that carried cover_url
	Description string             `json:"description"`
	Language    string             `json:"language"`
	SeriesID    *int64             `json:"series_id"`
}

func (a *requestsAPI) create(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in createInput
	if !decode(w, r, &in) {
		return
	}
	// The server fetches the stored cover address later, so only addresses it handed out itself are kept.
	// A missing or wrong signature drops the cover instead of failing the request: the title is still
	// valid and a cover is cosmetic.
	if in.CoverURL != "" && !a.box.Verify(in.CoverSig, coverURLSigContext, string(in.MediaType), in.Provider, in.CoverURL) {
		in.CoverURL = ""
	}
	n := requests.NewRequest{UserID: u.ID, MediaType: in.MediaType, Title: in.Title, Author: in.Author, Volume: in.Volume, Year: in.Year,
		ISBN: in.ISBN, Provider: in.Provider, ProviderID: in.ProviderID, CoverURL: in.CoverURL, Description: in.Description,
		Language: in.Language, SeriesID: in.SeriesID, Status: requests.StatusPending}
	if isStaff(u) || u.AutoApprove {
		n.Status, n.DecidedBy = requests.StatusApproved, &u.ID
	}
	if in.SeriesID != nil {
		found, err := canSeeSeries(r.Context(), a.db, u, *in.SeriesID)
		if err != nil {
			serverError(w, err)
			return
		}
		if !found {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown series", "field": "series_id"})
			return
		}
	}
	req, created, err := a.store.Create(r.Context(), n)
	if err != nil {
		requestsError(w, err)
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	if created && req.Status == requests.StatusApproved {
		a.dl.Kick()
	}
	writeJSON(w, status, map[string]any{"request": a.requestView(u, req), "created": created})
}

func (a *requestsAPI) list(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	filter := r.URL.Query().Get("filter")
	if filter == "" {
		filter = requests.FilterOpen
	}
	var only *int64
	if !isStaff(u) {
		only = &u.ID
	}
	items, err := a.store.List(r.Context(), filter, only)
	if err != nil {
		requestsError(w, err)
		return
	}
	counts, err := a.store.Counts(r.Context(), only)
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]requestJSON, len(items))
	for i, it := range items {
		out[i] = a.requestView(u, it)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "counts": counts})
}

// target loads the request of the path. Readers get 404 for requests of others.
func (a *requestsAPI) target(w http.ResponseWriter, r *http.Request) (*requests.Request, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return nil, false
	}
	req, err := a.store.Request(r.Context(), id)
	if err == nil && req.UserID != currentUser(r).ID && !isStaff(currentUser(r)) {
		err = requests.ErrNotFound
	}
	if err != nil {
		requestsError(w, err)
		return nil, false
	}
	return req, true
}

func (a *requestsAPI) transition(w http.ResponseWriter, r *http.Request, from []requests.Status, to requests.Status, decide bool, detail string) {
	u := currentUser(r)
	req, ok := a.target(w, r)
	if !ok {
		return
	}
	var decider *int64
	if decide {
		decider = &u.ID
	}
	out, err := a.store.Transition(r.Context(), req.ID, from, to, decider, detail)
	if errors.Is(err, requests.ErrConflict) {
		writeError(w, http.StatusConflict, "the request is "+string(a.statusNow(r, req.ID))+" and cannot be changed that way")
		return
	}
	if err != nil {
		requestsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.requestView(u, out))
}

func (a *requestsAPI) statusNow(r *http.Request, id int64) requests.Status {
	if req, err := a.store.Request(r.Context(), id); err == nil {
		return req.Status
	}
	return ""
}

func (a *requestsAPI) approve(w http.ResponseWriter, r *http.Request) {
	a.transition(w, r, []requests.Status{requests.StatusPending}, requests.StatusApproved, true, "")
	a.dl.Kick()
}

func (a *requestsAPI) deny(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	a.transition(w, r, []requests.Status{requests.StatusPending, requests.StatusApproved}, requests.StatusDenied, true, in.Reason)
}

func (a *requestsAPI) cancel(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	from := []requests.Status{requests.StatusPending, requests.StatusApproved}
	if isStaff(u) {
		from = requests.Active
		// A download that is cancelled does not stay in the client.
		if id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64); err == nil {
			if req, err := a.store.Request(r.Context(), id); err == nil {
				a.dl.ForgetDownload(r.Context(), req)
			}
		}
	}
	a.transition(w, r, from, requests.StatusCancelled, false, "")
}

// dismiss hides one finished request from the lists. Readers may only hide their own.
func (a *requestsAPI) dismiss(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := a.store.Dismiss(r.Context(), id, a.ownerOnly(r)); err != nil {
		requestsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// dismissFinished hides all finished requests of a filter ("done" or "failed"); readers' own only.
func (a *requestsAPI) dismissFinished(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Filter string `json:"filter"`
	}
	if !decode(w, r, &in) {
		return
	}
	n, err := a.store.DismissFinished(r.Context(), in.Filter, a.ownerOnly(r))
	if err != nil {
		requestsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"dismissed": n})
}

// ownerOnly is the user whose requests the caller may touch: nil for staff, who may touch all.
func (a *requestsAPI) ownerOnly(r *http.Request) *int64 {
	if u := currentUser(r); !isStaff(u) {
		return &u.ID
	}
	return nil
}
