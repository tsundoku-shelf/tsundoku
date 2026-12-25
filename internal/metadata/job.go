package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media"
)

// targetInfo is what is known about a series or book when it is looked up.
type targetInfo struct {
	Target
	LibraryID int64
	Media     MediaType
	Query     Query
}

// loadInfo builds the search query for a series or book from the database.
func loadInfo(ctx context.Context, q db.Queryer, t Target) (*targetInfo, error) {
	info := &targetInfo{Target: t}
	var kind string
	var title string
	var year, authorID sql.NullInt64
	var lang, authorName, isbn, seriesTitle, publisher, seriesPublisher sql.NullString
	var seriesID sql.NullInt64
	var number sql.NullFloat64
	var err error
	if t.Type == TargetSeries {
		err = q.QueryRowContext(ctx, `
			SELECT s.library_id, l.kind, s.title, s.year, s.language, a.name, s.publisher
			FROM series s JOIN libraries l ON l.id = s.library_id LEFT JOIN authors a ON a.id = s.author_id
			WHERE s.id = ?`, t.ID).Scan(&info.LibraryID, &kind, &title, &year, &lang, &authorName, &publisher)
	} else {
		err = q.QueryRowContext(ctx, `
			SELECT b.library_id, l.kind, b.title, b.year, b.language, b.isbn, b.number, s.title, s.author_id,
			       b.publisher, s.publisher, b.series_id
			FROM books b JOIN libraries l ON l.id = b.library_id LEFT JOIN series s ON s.id = b.series_id
			WHERE b.id = ?`, t.ID).Scan(&info.LibraryID, &kind, &title, &year, &lang, &isbn, &number, &seriesTitle, &authorID,
			&publisher, &seriesPublisher, &seriesID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTargetGone
	}
	if err != nil {
		return nil, err
	}
	info.Media = MediaType(kind)
	parsed := ParseTitle(title)
	qu := Query{MediaType: info.Media, Title: parsed.Title, Year: int(year.Int64), Language: lang.String,
		ISBN: NormalizeISBN(isbn.String), SeriesTitle: ParseTitle(seriesTitle.String).Title,
		Publisher: strings.TrimSpace(publisher.String)}
	if qu.Publisher == "" {
		qu.Publisher = strings.TrimSpace(seriesPublisher.String)
	}
	if qu.ISBN != "" {
		qu.ISBNs = []string{qu.ISBN}
	}
	if qu.Title == "" {
		qu.Title = title
	}
	if qu.Year == 0 {
		qu.Year = parsed.Year
	}
	switch {
	case number.Valid:
		qu.VolumeNumber = &number.Float64
	case parsed.Volume != nil:
		qu.VolumeNumber = parsed.Volume
	}

	// Authors: the entry's own, else its folder author, else those of its volumes.
	var names []string
	collect := func(query string, args ...any) error {
		rows, err := q.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return err
			}
			names = append(names, n)
		}
		return rows.Err()
	}
	if t.Type == TargetSeries {
		err = collect(`SELECT a.name FROM series_authors sa JOIN authors a ON a.id = sa.author_id WHERE sa.series_id = ? ORDER BY sa.rowid LIMIT 5`, t.ID)
		if err == nil && len(names) == 0 && authorName.String != "" {
			names = append(names, authorName.String)
		}
		if err == nil && len(names) == 0 {
			err = collect(`SELECT DISTINCT a.name FROM books b JOIN book_authors ba ON ba.book_id = b.id
				JOIN authors a ON a.id = ba.author_id WHERE b.series_id = ? LIMIT 5`, t.ID)
		}
		if err == nil {
			// Other titles the series is known by (from an earlier lookup or its NFO).
			var alts, orig sql.NullString
			if e := q.QueryRowContext(ctx, `SELECT alt_titles, original_title FROM series WHERE id = ?`, t.ID).Scan(&alts, &orig); e == nil {
				var list []string
				if alts.Valid && json.Unmarshal([]byte(alts.String), &list) != nil {
					list = nil
				}
				for _, a := range append([]string{orig.String}, list...) {
					if a = strings.TrimSpace(a); a != "" && a != qu.Title && !slices.Contains(qu.AltTitles, a) && len(qu.AltTitles) < 8 {
						qu.AltTitles = append(qu.AltTitles, a)
					}
				}
			}
			if err = localFacts(ctx, q, t.ID, &qu, true); err != nil {
				return nil, err
			}
			// A series is found by the ISBN of its first volume, where a provider knows it.
			var first sql.NullString
			e := q.QueryRowContext(ctx, `SELECT isbn FROM books WHERE series_id = ? AND isbn IS NOT NULL
				ORDER BY number IS NULL, number LIMIT 1`, t.ID).Scan(&first)
			if e == nil {
				qu.ISBN = NormalizeISBN(first.String)
			}
		}
	} else {
		err = collect(`SELECT a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id WHERE ba.book_id = ? ORDER BY ba.rowid LIMIT 5`, t.ID)
		if err == nil && len(names) == 0 && authorID.Valid {
			err = collect(`SELECT name FROM authors WHERE id = ?`, authorID.Int64)
		}
		if err == nil && seriesID.Valid {
			err = localFacts(ctx, q, seriesID.Int64, &qu, false)
		}
	}
	if err != nil {
		return nil, err
	}
	qu.Authors = names
	for _, n := range qu.Authors {
		names = nil // collect closes its rows before the next query
		if err := collect(`SELECT al.name FROM author_aliases al JOIN authors a ON a.id = al.author_id
			WHERE a.name = ? ORDER BY al.name`, n); err != nil {
			return nil, err
		}
		if len(names) == 0 {
			continue
		}
		if qu.AuthorAliases == nil {
			qu.AuthorAliases = map[string][]string{}
		}
		qu.AuthorAliases[n] = names
	}
	info.Query = qu
	// The language of the series or book, else the most common one of its books.
	info.Query.Language = preferredLanguage(ctx, q, info)
	if info.Query.Language == "" {
		// The ISBNs of the books hint at the language of the edition (see ISBNLanguage).
		info.Query.Language = ISBNsLanguage(info.Query.ISBNs)
	}
	return info, nil
}

// maxQueryISBNs bounds the ISBNs of a series that go into a query.
const maxQueryISBNs = 60

// localFacts adds what the library knows about the volumes of a series to the query: how many there
// are, the highest number, their ISBNs (series queries only: a book is not found by the ISBN of its
// neighbours), and the publisher where the entry has none of its own.
func localFacts(ctx context.Context, q db.Queryer, seriesID int64, qu *Query, isbns bool) error {
	var count int
	var highest sql.NullFloat64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*), MAX(number) FROM books WHERE series_id = ?`, seriesID).Scan(&count, &highest); err != nil {
		return err
	}
	qu.LocalVolumes, qu.HighestVolume = count, highest.Float64
	if isbns {
		rows, err := q.QueryContext(ctx, `SELECT isbn FROM books WHERE series_id = ? AND isbn IS NOT NULL AND isbn <> ''
			ORDER BY number IS NULL, number LIMIT ?`, seriesID, maxQueryISBNs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return err
			}
			if n := NormalizeISBN(s); n != "" && !slices.Contains(qu.ISBNs, n) {
				qu.ISBNs = append(qu.ISBNs, n)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if qu.Publisher == "" {
		var p sql.NullString
		err := q.QueryRowContext(ctx, `SELECT publisher FROM books WHERE series_id = ? AND publisher IS NOT NULL AND publisher <> ''
			GROUP BY publisher ORDER BY COUNT(*) DESC, publisher LIMIT 1`, seriesID).Scan(&p)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		qu.Publisher = strings.TrimSpace(p.String)
	}
	return nil
}

// authSuspension is how long a provider that rejected our credentials is left alone.
const authSuspension = 15 * time.Minute

// suspendFor leaves a provider alone after an error that will hit every other job as well: rejected
// credentials (a fixed time) or a long wait the provider asked for (a daily quota, a long
// Retry-After), for as long as that wait is.
func (s *Service) suspendFor(a Active, err error) {
	var rl *RateLimitedError
	switch {
	case errors.As(err, &rl):
		s.Registry.Suspend(a.Info.ID, *rl)
	case authRejected(a, err):
		var he *HTTPError
		errors.As(err, &he)
		s.Registry.Suspend(a.Info.ID, RateLimitedError{RetryAfter: authSuspension, Blocked: true, Status: he.Status})
	}
}

// authRejected reports whether the provider turned our credentials down. A provider without stored
// credentials (AniList, MangaDex, MangaUpdates, Open Library ...) has none to reject: its 401 or 403
// is a block or a bad request, which never pauses the provider and is not the admin's to fix.
func authRejected(a Active, err error) bool { return a.HasCredentials && IsAuthError(err) }

func (s *Service) thresholds() Thresholds {
	if s.Thresholds.Auto == 0 {
		return DefaultThresholds
	}
	return s.Thresholds
}

// accepted is a provider entry the target is matched with.
type accepted struct {
	Active
	externalID string
}

// searchedHits are the hits of one provider's search, waiting for the decision; use and match are the
// places reserved in the lists of accepted entries and new matches.
type searchedHits struct {
	provider   string
	found      []Candidate
	use, match int
}

// process runs one job: find the provider entries of the series or book (searching where needed),
// fetch their metadata, merge it and write the result. Searching and fetching happen without a
// transaction; everything is written in one short transaction at the end, so the UI never waits on
// the network.
func (s *Service) process(ctx context.Context, job *Job) error {
	t := job.Target
	r := &jobRun{s: s, t: t, isSeries: t.Type == TargetSeries}
	active, matches, err := r.load(ctx)
	if err != nil {
		return err
	}
	if len(active) == 0 {
		return nil
	}
	if err := r.matchEntries(ctx, job.Kind, active, matches); err != nil {
		return err
	}
	if err := r.fetchRecords(ctx); err != nil {
		return err
	}
	if err := r.volumeDetails(ctx); err != nil {
		return err
	}
	if err := r.fetchPictures(ctx); err != nil {
		return err
	}
	changed, renumbered, err := r.save(ctx)
	if err != nil {
		return err
	}

	if r.bannerData != nil {
		s.refreshFocus(ctx, t.ID)
	}
	if _, ok := s.idWritten.LoadAndDelete(t); ok && len(r.fetched) > 0 {
		changed = true
	}
	s.logRenumbered(t.ID, renumbered)
	job.Renumbered = renumbered
	job.Changed = changed || len(renumbered) > 0
	return nil
}

// jobRun is the state the phases of one process share.
type jobRun struct {
	s        *Service
	t        Target
	isSeries bool
	info     *targetInfo
	all      []Active          // the providers for the media type
	pins     map[string]string // the provider IDs stored for the target

	use        []accepted
	newMatches []MatchState

	ent         entry
	vols        []providerVolumes
	extIDs      map[string]string
	fetched     []accepted
	banner      bannerSource
	knownTitles []string // titles the providers gave the series, for the banner lookup

	volEntries []entry
	renumber   []Renumbering // books whose number the volume titles correct (see renumber.go)

	entries    []entry // ent and volEntries
	thumbs     []map[string]coverImages
	bannerData []byte
}

// load reads the target and returns the providers that can be asked about it, with the matches stored so far.
func (r *jobRun) load(ctx context.Context) (active []Active, matches map[string]MatchState, err error) {
	r.info, err = loadInfo(ctx, r.s.DB, r.t)
	if err != nil {
		return nil, nil, err
	}
	r.all, err = r.s.Registry.Active(ctx, r.info.Media)
	if err != nil {
		return nil, nil, err
	}
	for _, a := range r.all {
		if (r.isSeries && a.Info.Capabilities.SeriesSearch) || (!r.isSeries && a.Info.Capabilities.BookSearch) {
			active = append(active, a)
		}
	}
	if len(active) == 0 {
		return nil, nil, nil // nothing to ask; the entry stays "not processed" until a provider is enabled
	}
	matches, err = loadMatches(ctx, r.s.DB, r.t)
	if err != nil {
		return nil, nil, err
	}
	r.pins, err = loadProviderIDs(ctx, r.s.DB, r.t)
	if err != nil {
		return nil, nil, err
	}
	return active, matches, nil
}

// matchEntries picks the provider entries the target is matched with, searching where needed.
func (r *jobRun) matchEntries(ctx context.Context, kind JobKind, active []Active, matches map[string]MatchState) error {
	var searched []searchedHits
	for _, a := range active {
		id := a.Info.ID
		st, have := matches[id]
		pin := r.pins[id]
		switch {
		case pin != "" && !(st.ExternalID == pin && (st.Status == MatchAuto || st.Status == MatchConfirmed)):
			// An ID from series.nfo or an earlier confirmation: no search needed.
			r.newMatches = append(r.newMatches, MatchState{Provider: id, ExternalID: pin, Score: 1, Status: MatchConfirmed})
			r.use = append(r.use, accepted{a, pin})
		case st.Status == MatchRejected:
		case st.Status == MatchAuto || st.Status == MatchConfirmed:
			r.use = append(r.use, accepted{a, st.ExternalID})
		case have && kind == JobMatch:
			// Searched before without a result; only a refresh looks again.
		default:
			var found []Candidate
			var err error
			if r.isSeries {
				found, err = a.Provider.SearchSeries(ctx, r.info.Query)
			} else {
				found, err = a.Provider.SearchBook(ctx, r.info.Query)
			}
			if errors.Is(err, ErrUnsupported) {
				continue
			}
			if err != nil {
				r.s.suspendFor(a, err)
				if ctx.Err() != nil || IsTemporary(err) || authRejected(a, err) {
					return fmt.Errorf("%s: search: %w", id, err)
				}
				r.s.log().Warn("metadata: search failed", "provider", id, "target", r.t, "err", err)
				continue
			}
			for i := range found {
				found[i].Provider = id
			}
			// Decided below, once every provider has answered (they confirm each other's hits).
			searched = append(searched, searchedHits{provider: id, found: found, use: len(r.use), match: len(r.newMatches)})
			r.use = append(r.use, accepted{a, ""})
			r.newMatches = append(r.newMatches, MatchState{Provider: id})
		}
	}
	r.decide(searched)
	return nil
}

// decide judges the search hits and drops the providers without an accepted entry.
func (r *jobRun) decide(searched []searchedHits) {
	for _, sh := range searched {
		var others []Candidate // what the other providers found
		for _, o := range searched {
			if o.provider != sh.provider {
				others = append(others, o.found...)
			}
		}
		d := DecideWith(r.info.Query, sh.found, others, r.s.thresholds())
		m := MatchState{Provider: sh.provider, Status: d.Status}
		if d.Best != nil {
			m.Score = d.Best.Score
		}
		switch d.Status {
		case MatchAuto:
			m.ExternalID = d.Best.ExternalID
			r.use[sh.use].externalID = m.ExternalID
			m.Candidates = d.Candidates
		case MatchPending:
			m.Candidates = d.Candidates
		}
		r.newMatches[sh.match] = m
	}
	r.use = slices.DeleteFunc(r.use, func(a accepted) bool { return a.externalID == "" })
}

// fetchRecords fetches the metadata of the matched entries.
func (r *jobRun) fetchRecords(ctx context.Context) error {
	settings, err := r.s.Settings(ctx)
	if err != nil {
		return err
	}
	r.ent = entry{Target: r.t, Fields: BookFields, PreferPlot: settings.PreferPlotSummaries}
	if r.isSeries {
		r.ent.Fields = SeriesFields
	}
	r.extIDs = map[string]string{}
	for _, a := range r.use {
		rec, err := r.s.fetchRecord(ctx, a.Active, r.info, a.externalID)
		if err := r.s.fetchError(ctx, a, r.t, err); errors.Is(err, errSkip) {
			continue
		} else if err != nil {
			return err
		}
		if rec == nil {
			continue
		}
		f, common := rec.Fields, rec.Common
		if md := rec.Series; md != nil {
			r.knownTitles = append(append(r.knownTitles, md.Title, md.OriginalTitle), md.AltTitles...)
			if r.banner.url == "" && md.BannerURL != "" {
				r.banner = bannerSource{provider: a.Info.ID, url: md.BannerURL}
			}
			if len(md.Volumes) > 0 {
				r.vols = append(r.vols, providerVolumes{provider: a.Info.ID, series: md.Title, list: md.Volumes})
			}
		}
		for k, v := range common.ExternalIDs {
			if k = strings.ToLower(strings.TrimSpace(k)); k != "" && v != "" && r.extIDs[k] == "" {
				r.extIDs[k] = v
			}
		}
		r.ent.Sources = append(r.ent.Sources, Source{Provider: a.Info.ID, Fields: f})
		r.fetched = append(r.fetched, a)
	}
	return nil
}

// volumeDetails prepares the per-volume details from the series metadata (ISBN, release date, page
// count, cover).
func (r *jobRun) volumeDetails(ctx context.Context) error {
	if r.isSeries && len(r.vols) > 0 && len(r.fetched) > 0 {
		known, err := mergeKnownVolumes(ctx, r.s.DB, r.t.ID, r.vols, r.info.Query.Language)
		if err != nil {
			return err
		}
		if r.renumber, err = planRenumber(ctx, r.s.DB, r.t.ID, known); err != nil {
			return err
		}
	}
	newNumber := map[int64]float64{}
	for _, c := range r.renumber {
		newNumber[c.BookID] = c.To
	}
	if r.isSeries && len(r.vols) > 0 {
		rows, err := r.s.DB.QueryContext(ctx, `SELECT id, number FROM books WHERE series_id = ? AND number IS NOT NULL`, r.t.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var n float64
			if err := rows.Scan(&id, &n); err != nil {
				rows.Close()
				return err
			}
			if to, ok := newNumber[id]; ok {
				n = to // the volume details are those of the number the book is about to get
			}
			ve := entry{Target: Target{TargetBook, id}, Fields: []Field{FieldISBN, FieldReleaseDate, FieldYear, FieldCover}, PreferPlot: r.ent.PreferPlot}
			for _, v := range r.vols {
				for _, vm := range v.list {
					if vm.Number != n {
						continue
					}
					f := Fields{ISBN: NormalizeISBN(vm.ISBN), ReleaseDate: vm.ReleaseDate, Cover: vm.CoverURL}
					if len(vm.ReleaseDate) >= 4 {
						f.Year = atoiPrefix(vm.ReleaseDate[:4])
					}
					ve.Sources = append(ve.Sources, Source{Provider: v.provider, Fields: f})
					break
				}
			}
			if len(ve.Sources) > 0 {
				r.volEntries = append(r.volEntries, ve)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return nil
}

// fetchPictures downloads the covers and the series picture, before the transaction starts.
func (r *jobRun) fetchPictures(ctx context.Context) error {
	r.entries = append([]entry{r.ent}, r.volEntries...)
	r.thumbs = make([]map[string]coverImages, len(r.entries))
	for i := range r.entries {
		e := &r.entries[i]
		if len(e.Sources) == 0 {
			continue
		}
		th, err := r.s.fetchCover(ctx, e)
		if err != nil {
			return err
		}
		r.thumbs[i] = th
	}

	if r.isSeries && r.banner.url == "" {
		var err error
		r.banner, err = r.s.findBanner(ctx, r.all, r.info, r.knownTitles)
		if err != nil {
			return err
		}
	}
	if r.isSeries && r.banner.url != "" {
		var err error
		if r.bannerData, err = r.s.fetchBanner(ctx, r.t, r.banner); err != nil {
			return err
		}
	}
	return nil
}

// save writes the result in one transaction. changed says that something that goes into the files changed.
func (r *jobRun) save(ctx context.Context) (changed bool, renumbered []Renumbering, err error) {
	tx, err := r.s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, nil, err
	}
	defer tx.Rollback()
	table := "series"
	if !r.isSeries {
		table = "books"
	}
	// The first statement of a transaction is a write: it takes the write lock at once. A transaction
	// that reads first and upgrades later fails with SQLITE_BUSY when another writer got in between,
	// and busy_timeout does not apply to that.
	if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET metadata_refreshed_at = datetime('now') WHERE id = ?`, r.t.ID); err != nil {
		return false, nil, err
	}
	for _, m := range r.newMatches {
		if err := saveMatch(ctx, tx, r.t, r.info.LibraryID, m); err != nil {
			return false, nil, err
		}
	}
	for i := range r.entries {
		e := &r.entries[i]
		if len(e.Sources) == 0 {
			continue
		}
		_, res, err := e.merge(ctx, tx)
		if err != nil {
			return false, nil, err
		}
		if err := r.s.write(ctx, tx, e, res, r.thumbs[i]); err != nil {
			return false, nil, err
		}
		changed = changed || len(res.Changed) > 0
	}
	for _, a := range r.fetched {
		changed = changed || r.pins[a.Info.ID] != a.externalID
		if err := setProviderID(ctx, tx, r.t, a.Info.ID, a.externalID, false); err != nil {
			return false, nil, err
		}
	}
	for k, v := range r.extIDs {
		if slices.ContainsFunc(r.fetched, func(a accepted) bool { return a.Info.ID == k }) {
			continue
		}
		changed = changed || r.pins[k] == ""
		if err := setProviderID(ctx, tx, r.t, k, v, true); err != nil {
			return false, nil, err
		}
	}
	if r.isSeries && len(r.fetched) > 0 {
		if err := saveKnownVolumes(ctx, tx, r.t.ID, r.vols, r.info.Query.Language); err != nil {
			return false, nil, err
		}
		if renumbered, err = applyRenumbering(ctx, tx, r.t.ID, r.renumber); err != nil {
			return false, nil, err
		}
	}
	if r.bannerData != nil {
		if err := media.WriteFileAtomic(library.SeriesBannerPath(r.s.DataDir, r.t.ID), r.bannerData); err != nil {
			return false, nil, fmt.Errorf("write series picture: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE series SET banner_source = ?, banner_url = ?, banner_mtime = NULL,
			banner_version = ? WHERE id = ?`, r.banner.provider, r.banner.url, time.Now().Unix(), r.t.ID); err != nil {
			return false, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, nil, err
	}
	return changed, renumbered, nil
}

// fetchError classifies an error of GetSeries/GetBook: nil means "carry on without this provider".
func (s *Service) fetchError(ctx context.Context, a accepted, t Target, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrUnsupported):
		s.log().Warn("metadata: entry not found at provider", "provider", a.Info.ID, "id", a.externalID, "target", t)
		return errSkip
	case ctx.Err() != nil || IsTemporary(err) || authRejected(a.Active, err):
		s.suspendFor(a.Active, err)
		return fmt.Errorf("%s: fetch: %w", a.Info.ID, err)
	}
	s.log().Warn("metadata: fetch failed", "provider", a.Info.ID, "id", a.externalID, "target", t, "err", err)
	return errSkip
}

var errSkip = errors.New("skip provider")

// fetchCover downloads the cover the merge would pick, if it would change the entry. The result is a
// map from URL to thumbnail; a failed download only costs the cover.
func (s *Service) fetchCover(ctx context.Context, e *entry) (map[string]coverImages, error) {
	_, res, err := e.merge(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(res.Changed, FieldCover) {
		return nil, nil
	}
	url, provider := res.Values.Cover, res.Owners[FieldCover]
	body, err := s.downloadImage(ctx, provider, url)
	if err == errNoProvider {
		return nil, nil
	}
	var thumb []byte
	if err == nil {
		thumb, err = media.Thumbnail(body)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.log().Warn("metadata: cover download failed", "provider", provider, "target", e.Target, "err", err)
		return nil, nil
	}
	return map[string]coverImages{url: {Thumb: thumb, Orig: body}}, nil
}

var errNoProvider = errors.New("provider not available")

// downloadImage fetches an image URL taken from a provider response through the guarded image fetcher (images.go):
// it refuses non-public addresses, limits redirects and size and checks that the body is an image. errNoProvider
// means the provider is unknown or cannot start.
func (s *Service) downloadImage(ctx context.Context, providerID, url string) ([]byte, error) {
	p, err := s.Registry.ProviderFor(ctx, providerID)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errNoProvider
	}
	s.images.init(s)
	return s.images.fetch(ctx, p, url)
}

// bannerSource is the series picture a provider offers.
type bannerSource struct{ provider, url string }

// fetchBanner downloads the series picture of a provider and scales it down, unless the series has one from its
// folder or this very picture was stored before. nil (and no error) means there is nothing to write; a failed
// download only costs the picture.
func (s *Service) fetchBanner(ctx context.Context, t Target, b bannerSource) ([]byte, error) {
	var source string
	var last sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT banner_source, banner_url FROM series WHERE id = ?`, t.ID).Scan(&source, &last); err != nil {
		return nil, err
	}
	if source == library.BannerFile || source == library.BannerUpload || (source == b.provider && last.String == b.url) {
		return nil, nil
	}
	body, err := s.downloadImage(ctx, b.provider, b.url)
	if err == errNoProvider {
		return nil, nil
	}
	var data []byte
	if err == nil {
		data, err = media.ThumbnailAt(body, library.BannerWidth)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.log().Warn("metadata: series picture download failed", "provider", b.provider, "target", t, "err", err)
		return nil, nil
	}
	return data, nil
}

// findBanner asks the providers that only know pictures (Kitsu) for the series picture, when no matched provider gave
// one. It does nothing for a series that has a better picture already (an upload, a file in the folder, a picture
// from another provider), and only for media types such a provider serves. A failed lookup only costs the picture.
func (s *Service) findBanner(ctx context.Context, all []Active, info *targetInfo, titles []string) (bannerSource, error) {
	var finders []Active
	for _, a := range all {
		if _, ok := a.Provider.(BannerFinder); ok && a.Info.Capabilities.Banner {
			finders = append(finders, a)
		}
	}
	if len(finders) == 0 {
		return bannerSource{}, nil
	}
	var source string
	if err := s.DB.QueryRowContext(ctx, `SELECT banner_source FROM series WHERE id = ?`, info.ID).Scan(&source); err != nil {
		return bannerSource{}, err
	}
	q := info.Query
	for _, t := range titles {
		if t = strings.TrimSpace(t); t != "" && t != q.Title && !slices.Contains(q.AltTitles, t) && len(q.AltTitles) < 8 {
			q.AltTitles = append(q.AltTitles, t)
		}
	}
	for _, a := range finders {
		if source != "" && source != library.BannerGenerated && source != a.Info.ID {
			continue // a better picture is there; only a refresh from the same provider may replace it
		}
		u, err := a.Provider.(BannerFinder).FindBanner(ctx, q)
		if err != nil {
			if ctx.Err() != nil {
				return bannerSource{}, ctx.Err()
			}
			s.log().Warn("metadata: series picture lookup failed", "provider", a.Info.ID, "target", info.Target, "err", err)
			continue
		}
		if u != "" {
			return bannerSource{provider: a.Info.ID, url: u}, nil
		}
	}
	return bannerSource{}, nil
}
