package requests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// Errors of the download service.
var (
	// ErrNoIndexer: Prowlarr is not set up or switched off.
	ErrNoIndexer = errors.New("Prowlarr is not configured")
	// ErrNoClient: no enabled download client for the protocol of a release.
	ErrNoClient = errors.New("no download client for this protocol")
	// ErrBadRelease: a release that cannot be handed over (no address, an address of another host).
	ErrBadRelease = errors.New("the release cannot be downloaded")
	// ErrNoDownload: the request has no download in a client.
	ErrNoDownload = errors.New("the request has no download in a client")
)

// Converter queues the conversion of books into the target format of their library. The importer
// calls it for the files it placed; books that need nothing are skipped by the implementation.
type Converter interface {
	EnqueueBooks(ctx context.Context, ids []int64) (int, error)
}

// BookEditor changes single books of a library; *library.BookService does.
type BookEditor interface {
	Delete(ctx context.Context, bookID int64) (*library.DeleteResult, error)
	SetSeries(ctx context.Context, bookID int64, in library.SeriesChange) (*library.SeriesResult, error)
}

// Service searches for approved requests, hands releases to download clients and follows the
// downloads. See docs/requests.md.
type Service struct {
	Store *Store
	// Now replaces the clock (tests).
	Now func() time.Time
	// HTTP replaces the HTTP client for Prowlarr and the download clients (tests).
	HTTP *http.Client
	// Scans scans the library an import went into; Meta queues the metadata lookup of what was imported
	// (nil: none). Without Scans nothing can be imported.
	Scans *library.Manager
	Meta  *metadata.Service
	// Convert queues the format conversion of imported books (nil: none). It must not block.
	Convert Converter
	// Books puts imported books into the series of their request, and removes the books an import placed
	// when the request was cancelled meanwhile (nil: they stay where the scan put them).
	Books BookEditor
	// DataDir is Tsundoku's data directory; downloads inside or around it are refused.
	DataDir string
	// KickNaming is called after an import, for the service that renames the files once their metadata
	// is known (nil: none). It must not block.
	KickNaming func()

	// Intervals; the zero value means the default.
	SearchEvery  time.Duration // how often the worker looks for requests to search for (default 30 s)
	PollActive   time.Duration // between polls while downloads run (default 15 s)
	PollIdle     time.Duration // between polls while none runs (default 60 s)
	WatchEvery   time.Duration // between passes over the watched series (default 1 h)
	WatchRefresh time.Duration // how old the metadata of a watched series gets before it is refreshed (default 24 h)

	mu       sync.Mutex // grabs and changes of downloads
	kick     chan struct{}
	pollKick chan struct{}
	missMu   sync.Mutex
	misses   map[int64]int // polls in a row that did not find the item of a request
	cacheMu  sync.Mutex
	clients  map[int64]cachedClient
	rels     map[int64]cachedReleases
	status   statusCache
	imp      importState
}

type cachedClient struct {
	stamp string
	c     DownloadClient
}

type cachedReleases struct {
	at   time.Time
	list []Release
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func orDefault(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// wake returns the channel in *ch, made on first use.
func (s *Service) wake(ch *chan struct{}) chan struct{} {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if *ch == nil {
		*ch = make(chan struct{}, 1)
	}
	return *ch
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Kick wakes the search worker, for instance after a request was approved. Safe on a nil Service.
func (s *Service) Kick() {
	if s == nil {
		return
	}
	signal(s.wake(&s.kick))
}

// Run searches and polls until ctx is done.
func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		s.importLoop(ctx)
	}()
	go func() {
		defer wg.Done()
		s.searchLoop(ctx)
	}()
	go func() {
		defer wg.Done()
		s.pollLoop(ctx)
	}()
	go func() {
		defer wg.Done()
		s.watchLoop(ctx)
	}()
	wg.Wait()
}

func sleep(ctx context.Context, d time.Duration, wake <-chan struct{}) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	case <-wake:
	}
}

func (s *Service) searchLoop(ctx context.Context) {
	for ctx.Err() == nil {
		s.SearchDue(ctx)
		sleep(ctx, orDefault(s.SearchEvery, 30*time.Second), s.wake(&s.kick))
	}
}

func (s *Service) pollLoop(ctx context.Context) {
	for ctx.Err() == nil {
		active := s.Poll(ctx)
		d := orDefault(s.PollIdle, time.Minute)
		if active {
			d = orDefault(s.PollActive, 15*time.Second)
		}
		sleep(ctx, d, s.wake(&s.pollKick))
	}
}

// ---- search ----

// Wanted describes what a request is looking for. The language is the request's, else its series'.
func (s *Service) Wanted(ctx context.Context, r *Request) Wanted {
	w := Wanted{MediaType: r.MediaType, Title: r.Title, Author: s.Store.refreshVolumeAuthor(ctx, r), Series: r.Series, Volume: r.Volume, Language: r.Language}
	w.Prefer, _ = s.Store.PreferredProtocol(ctx)
	if (w.Language == "" || w.Series == "") && r.SeriesID != nil {
		// Requests made before the series was stored apart carry its name as title; take it from the series.
		var lang, title sql.NullString
		if err := s.Store.DB.QueryRowContext(ctx, `SELECT language, title FROM series WHERE id = ?`, *r.SeriesID).Scan(&lang, &title); err == nil {
			if w.Language == "" {
				w.Language = lang.String
			}
			if w.Series == "" {
				w.Series = title.String
			}
		}
	}
	return w
}

// maxQueries is how many searches one run makes for a request at most.
const maxQueries = 3

// Queries are the search terms for a request, the most specific first, at most maxQueries. For a book:
// the clean title (no edition words, no subtitle) with the surname of the author, the clean title alone,
// then the series with the volume number.
func Queries(w Wanted) []string {
	var qs []string
	add := func(q string) {
		q = strings.Join(strings.Fields(q), " ")
		if q != "" && !slices.Contains(qs, q) && len(qs) < maxQueries {
			qs = append(qs, q)
		}
	}
	num := func() string { return strconv.FormatFloat(*w.Volume, 'f', -1, 64) }
	switch w.MediaType {
	case metadata.MediaBook:
		title := metadata.SearchTitle(w.Title)
		if title == "" {
			title = w.Title
		}
		if f := strings.Fields(firstAuthor(w.Author)); len(f) > 0 {
			add(title + " " + f[len(f)-1])
		}
		add(title)
		if w.Series != "" && w.Volume != nil {
			add(metadata.SearchTitle(w.Series) + " " + num())
		}
	default:
		if w.Volume != nil {
			add(w.Title + " " + num())
		}
		add(w.Title)
	}
	return qs
}

func (c *IndexerConfig) categoriesFor(mt metadata.MediaType) []int {
	switch mt {
	case metadata.MediaBook:
		return c.Categories.Book
	case metadata.MediaManga:
		return c.Categories.Manga
	}
	return c.Categories.Comic
}

func (s *Service) prowlarr(ctx context.Context) (*Prowlarr, *IndexerConfig, error) {
	cfg, err := s.Store.Indexer(ctx)
	if err != nil {
		return nil, nil, err
	}
	if cfg == nil || !cfg.Enabled || cfg.APIKey == "" {
		return nil, nil, ErrNoIndexer
	}
	return &Prowlarr{BaseURL: cfg.BaseURL, APIKey: cfg.APIKey, HTTP: s.HTTP}, cfg, nil
}

// Releases searches Prowlarr for a request now and returns every release found with its score, the
// best first. A search that fails for all queries returns the error.
//
// With custom set, Prowlarr is asked with that query instead of the generated ones, and once more without
// the author's words if it gives nothing acceptable; the results are scored against the request as usual.
func (s *Service) Releases(ctx context.Context, r *Request, custom string) ([]Scored, error) {
	return s.search(ctx, r, custom, nil)
}

// AutoQuery is the first query of the automatic search, what the manual search starts with.
func (s *Service) AutoQuery(ctx context.Context, r *Request) string {
	if qs := Queries(s.Wanted(ctx, r)); len(qs) > 0 {
		return qs[0]
	}
	return ""
}

// anyAcceptable tells whether one of the releases is not rejected.
func anyAcceptable(rs []Scored) bool {
	return slices.ContainsFunc(rs, func(x Scored) bool { return x.Score.Rejected == "" })
}

// search is Releases; with stop it asks the next query only while stop finds no release in the ranked
// results of the ones asked so far (the worker stops at the first query that has a release to grab; a
// pack is not enough to stop).
func (s *Service) search(ctx context.Context, r *Request, custom string, stop func([]Scored) bool) ([]Scored, error) {
	p, cfg, err := s.prowlarr(ctx)
	if err != nil {
		return nil, err
	}
	w := s.Wanted(ctx, r)
	var all []Release
	seen := map[string]bool{}
	var firstErr error
	ok := false
	queries := Queries(w)
	if custom != "" {
		queries = []string{custom}
		// The author may be spelled differently in the release names.
		if q := withoutAuthor(custom, w); q != "" {
			queries = append(queries, q)
			stop = anyAcceptable
		}
	}
	for _, q := range queries {
		rs, err := p.Search(ctx, q, cfg.categoriesFor(r.MediaType))
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		ok = true
		for _, rel := range rs {
			key := rel.GUID
			if key == "" {
				key = rel.Title + "\x00" + rel.Indexer
			}
			if !seen[key] {
				seen[key] = true
				all = append(all, rel)
			}
		}
		if stop != nil && stop(Rank(w, all, s.now())) {
			break
		}
	}
	if !ok && firstErr != nil {
		return nil, firstErr
	}
	s.cacheMu.Lock()
	if s.rels == nil {
		s.rels = map[int64]cachedReleases{}
	}
	for id, c := range s.rels {
		if s.now().Sub(c.at) > 30*time.Minute {
			delete(s.rels, id)
		}
	}
	s.rels[r.ID] = cachedReleases{at: s.now(), list: all}
	s.cacheMu.Unlock()
	return Rank(w, all, s.now()), nil
}

// SearchDue searches for every request that is due, one after the other.
func (s *Service) SearchDue(ctx context.Context) {
	due, err := s.Store.Due(ctx, s.now(), 20)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("requests: listing due searches failed", "err", err)
		}
		return
	}
	for _, r := range due {
		if ctx.Err() != nil {
			return
		}
		s.searchOne(ctx, r)
	}
}

func (s *Service) searchOne(ctx context.Context, r *Request) {
	now := s.now()
	if r.Status == StatusApproved {
		if _, err := s.Store.Transition(ctx, r.ID, []Status{StatusApproved}, StatusSearching, nil, ""); err != nil {
			return // changed in the meantime
		}
	}
	// taken: another request has this release; checked once per release, the answer is kept.
	taken := map[string]bool{}
	isTaken := func(rel Release) bool {
		key := rel.GUID + "\x00" + rel.Title + "\x00" + rel.Indexer
		if t, ok := taken[key]; ok {
			return t
		}
		t, err := s.Store.ReleaseTaken(ctx, r.ID, rel)
		if err != nil {
			slog.Warn("requests: checking whether a release is taken failed", "request", r.ID, "err", err)
		}
		taken[key] = t
		return t
	}
	pick := func(ranked []Scored) *Scored {
		if i := bestAuto(ranked, isTaken); i >= 0 {
			return &ranked[i]
		}
		return nil
	}
	// A pack is a last resort: the next queries may still find the volume alone.
	ranked, err := s.search(ctx, r, "", func(rs []Scored) bool {
		best := pick(rs)
		return best != nil && !best.Score.Pack
	})
	var rel *Scored
	if err == nil {
		rel = pick(ranked)
		s.logCandidates(r, ranked, rel, isTaken)
	}
	switch {
	case ctx.Err() != nil:
		return
	case errors.Is(err, ErrNoIndexer):
		s.searchDone(ctx, r, DetailNoProwlarr, now, now.Add(RetryService), false)
	case err != nil:
		s.searchDone(ctx, r, DetailProwlarrDown+": "+err.Error(), now, now.Add(RetryService), false)
	case rel == nil:
		n := r.SearchAttempts + 1
		s.searchDone(ctx, r, DetailNoRelease, now, now.Add(RetryDelay(n)), true)
	default:
		_, err := s.Grab(ctx, r.ID, rel.Release, []Status{StatusSearching})
		if err == nil {
			slog.Info("requests: release grabbed", "request", r.ID, "title", r.Title, "release", rel.Release.Title,
				"indexer", rel.Release.Indexer, "score", rel.Score.Total, "parts", formatParts(rel.Score.Parts))
		}
		switch {
		case err == nil, errors.Is(err, ErrConflict), ctx.Err() != nil:
		case errors.Is(err, ErrNoClient):
			s.searchDone(ctx, r, DetailNoClient+" "+rel.Release.Protocol, now, now.Add(RetryService), false)
		default:
			s.searchDone(ctx, r, DetailGrabFailed+": "+err.Error(), now, now.Add(RetryService), false)
		}
	}
}

// formatParts is a score as one line: "title +40, author +15, ...".
func formatParts(ps []Part) string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Name + " " + strconv.FormatFloat(p.Points, 'f', -1, 64)
	}
	return strings.Join(out, ", ")
}

// logCandidates tells at debug level why the best releases that were not grabbed were not.
func (s *Service) logCandidates(r *Request, ranked []Scored, grabbed *Scored, isTaken func(Release) bool) {
	if !slog.Default().Enabled(context.Background(), slog.LevelDebug) {
		return
	}
	n := 0
	for i := range ranked {
		c := &ranked[i]
		if grabbed != nil && c == grabbed {
			continue
		}
		why := c.Score.Rejected
		switch {
		case why != "":
		case c.Score.NotAuto != "":
			why = "not automatic: " + c.Score.NotAuto
		case c.Score.AutoOK() && isTaken(c.Release):
			why = "already grabbed by another request"
		default:
			continue
		}
		slog.Debug("requests: release not grabbed", "request", r.ID, "release", c.Release.Title, "indexer", c.Release.Indexer,
			"reason", why, "score", c.Score.Total, "parts", formatParts(c.Score.Parts))
		if n++; n == 3 {
			return
		}
	}
	if len(ranked) == 0 {
		slog.Debug("requests: no releases found", "request", r.ID, "title", r.Title)
	}
}

func (s *Service) searchDone(ctx context.Context, r *Request, detail string, now, next time.Time, count bool) {
	if err := s.Store.SearchDone(ctx, r.ID, detail, now, next, count); err != nil && !errors.Is(err, ErrConflict) && ctx.Err() == nil {
		slog.Warn("requests: recording a search failed", "request", r.ID, "err", err)
	}
}

// ---- clients ----

func (s *Service) client(rec *ClientRecord) (DownloadClient, error) {
	stamp := rec.UpdatedAt
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if s.clients == nil {
		s.clients = map[int64]cachedClient{}
	}
	if c, ok := s.clients[rec.ID]; ok && c.stamp == stamp {
		return c.c, nil
	}
	cfg := rec.Config()
	cfg.HTTP = s.HTTP
	c, err := NewClient(cfg)
	if err != nil {
		return nil, err
	}
	s.clients[rec.ID] = cachedClient{stamp: stamp, c: c}
	return c, nil
}

// clientFor returns the stored client and a connection to it.
func (s *Service) clientFor(ctx context.Context, id int64) (*ClientRecord, DownloadClient, error) {
	rec, err := s.Store.Client(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	c, err := s.client(rec)
	return rec, c, err
}

// downloadAddress is what a client is given for a release.
func downloadAddress(r Release) string {
	if r.Protocol == string(Torrent) && r.MagnetURL != "" {
		return r.MagnetURL
	}
	if r.DownloadURL != "" {
		return r.DownloadURL
	}
	return r.MagnetURL
}

// Grab hands a release to the enabled download client of its protocol that comes first by priority
// (the next one if a client refuses) and moves the request from one of the states in from to
// "downloading". Grabs are serialized, so a request is handed over once.
func (s *Service) Grab(ctx context.Context, id int64, rel Release, from []Status) (*Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.Store.Request(ctx, id)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(from, cur.Status) {
		return nil, ErrConflict
	}
	addr := downloadAddress(rel)
	if addr == "" {
		return nil, ErrBadRelease
	}
	proto := Protocol(rel.Protocol)
	if proto != Torrent && proto != Usenet {
		return nil, ErrBadRelease
	}
	recs, err := s.Store.Clients(ctx)
	if err != nil {
		return nil, err
	}
	var lastErr error
	tried := false
	for _, rec := range recs {
		if !rec.Enabled || rec.Kind.Protocol() != proto {
			continue
		}
		tried = true
		c, err := s.client(rec)
		if err != nil {
			lastErr = err
			continue
		}
		itemID, err := c.Add(ctx, AddRequest{URL: addr, Title: rel.Title, Category: rec.Category})
		if err != nil {
			lastErr = fmt.Errorf("%s: %w", rec.Name, err)
			continue
		}
		out, err := s.Store.MarkGrabbed(ctx, id, from, Grabbed{ReleaseTitle: rel.Title, Indexer: rel.Indexer, Protocol: rel.Protocol,
			Size: rel.Size, ClientID: rec.ID, ClientItemID: itemID, At: s.now(), GUID: rel.GUID, Addr: addr})
		if err != nil && itemID != "" {
			_ = c.Remove(context.WithoutCancel(ctx), itemID, true) // the request moved on; do not leave a stray download
		}
		if err == nil {
			signal(s.wake(&s.pollKick)) // look at the new download soon, not after the idle wait
		}
		return out, err
	}
	if !tried {
		return nil, ErrNoClient
	}
	return nil, lastErr
}

// GrabByGUID hands over a release of the last search for the request (searching again if the list
// is gone), identified by its GUID.
func (s *Service) GrabByGUID(ctx context.Context, r *Request, guid string, from []Status) (*Request, error) {
	rel, err := s.findRelease(ctx, r, guid)
	if err != nil {
		return nil, err
	}
	return s.Grab(ctx, r.ID, *rel, from)
}

// ErrUnknownRelease: the release is not in the results of a search for the request.
var ErrUnknownRelease = errors.New("unknown release")

func (s *Service) findRelease(ctx context.Context, r *Request, guid string) (*Release, error) {
	find := func(list []Release) *Release {
		for i := range list {
			if list[i].GUID == guid {
				return &list[i]
			}
		}
		return nil
	}
	s.cacheMu.Lock()
	c, ok := s.rels[r.ID]
	s.cacheMu.Unlock()
	if ok {
		if rel := find(c.list); rel != nil {
			return rel, nil
		}
	}
	if _, err := s.Releases(ctx, r, ""); err != nil {
		return nil, err
	}
	s.cacheMu.Lock()
	c = s.rels[r.ID]
	s.cacheMu.Unlock()
	if rel := find(c.list); rel != nil {
		return rel, nil
	}
	return nil, ErrUnknownRelease
}

// CheckAddress allows a magnet link or an address on the Prowlarr server, nothing else: the download
// client fetches what it is given, so it must not be pointed anywhere.
func (s *Service) CheckAddress(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return ErrBadRelease
	}
	if u.Scheme == "magnet" {
		return nil
	}
	cfg, err := s.Store.Indexer(ctx)
	if err != nil {
		return err
	}
	if cfg == nil {
		return ErrNoIndexer
	}
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, base.Host) {
		return ErrBadRelease
	}
	return nil
}

// ---- control ----

// item returns the client and the ID of a request's download.
func (s *Service) item(ctx context.Context, r *Request) (*ClientRecord, DownloadClient, string, error) {
	if r.ClientID == nil || r.ClientItemID == "" {
		return nil, nil, "", ErrNoDownload
	}
	rec, c, err := s.clientFor(ctx, *r.ClientID)
	if err != nil {
		return nil, nil, "", err
	}
	return rec, c, r.ClientItemID, nil
}

// Pause pauses the download of a request.
func (s *Service) Pause(ctx context.Context, r *Request) error {
	if r.Status != StatusDownloading {
		return ErrConflict
	}
	_, c, id, err := s.item(ctx, r)
	if err != nil {
		return err
	}
	if err := c.Pause(ctx, id); err != nil {
		return err
	}
	return s.Store.SetPaused(ctx, r.ID, true)
}

// Resume resumes the download of a request.
func (s *Service) Resume(ctx context.Context, r *Request) error {
	if r.Status != StatusDownloading {
		return ErrConflict
	}
	_, c, id, err := s.item(ctx, r)
	if err != nil {
		return err
	}
	if err := c.Resume(ctx, id); err != nil {
		return err
	}
	return s.Store.SetPaused(ctx, r.ID, false)
}

// Remove takes the download out of its client (with its files if deleteFiles) and puts the request
// back to "approved" (search again) or, if cancel is set, to "cancelled".
func (s *Service) Remove(ctx context.Context, r *Request, deleteFiles, cancel bool) (*Request, error) {
	if r.Status != StatusDownloading && r.Status != StatusImporting {
		return nil, ErrConflict
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.removeFromClient(ctx, r, deleteFiles); err != nil {
		return nil, err
	}
	to := StatusApproved
	if cancel {
		to = StatusCancelled
	}
	out, err := s.Store.ReleaseGrab(ctx, r.ID, to)
	if err == nil && to == StatusApproved {
		s.Kick()
	}
	return out, err
}

// removeFromClient removes the download of a request; nothing to do if it has none or its client is gone.
func (s *Service) removeFromClient(ctx context.Context, r *Request, deleteFiles bool) error {
	if r.ClientID == nil || r.ClientItemID == "" {
		return nil
	}
	_, c, id, err := s.item(ctx, r)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return c.Remove(ctx, id, deleteFiles)
}

// cancelTimeout bounds the calls to a client for a cancelled request: an unreachable client must
// not keep the caller waiting for long.
const cancelTimeout = 15 * time.Second

// Cancel cancels an active request, whatever state it is in, and takes a download it has out of the
// client, best effort. The caller has checked that the user may do that. ErrConflict if the request
// is not active.
func (s *Service) Cancel(ctx context.Context, id int64) (*Request, error) {
	s.mu.Lock() // no grab and no removal meanwhile
	defer s.mu.Unlock()
	cur, err := s.Store.Request(ctx, id)
	if err != nil {
		return nil, err
	}
	if !cur.Status.IsActive() {
		return nil, ErrConflict
	}
	// First the request, so that neither the poller nor the importer can win any more (an importer that
	// is at work undoes it, see undoImport). A closed browser tab must not leave a stray download.
	out, err := s.Store.Transition(context.WithoutCancel(ctx), id, Active, StatusCancelled, nil, "")
	if err != nil {
		return nil, err
	}
	s.missed(id, false)
	// out has the item ID the poller may have found since cur was read; the status is the one from before.
	r := *out
	r.Status = cur.Status
	s.dropDownload(ctx, &r)
	return out, nil
}

// ForgetDownload removes the download of a request that is cancelled by other means, best effort.
func (s *Service) ForgetDownload(ctx context.Context, r *Request) {
	if r.Status != StatusDownloading && r.Status != StatusImporting {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropDownload(ctx, r)
}

// deletePartialData decides what happens to the files of a cancelled download: only those of a
// download that is known to be unfinished are deleted. it is the download as the client lists it now,
// nil if it does not; the poller may be behind, so status alone does not tell.
func deletePartialData(status Status, it *Item) bool {
	return status == StatusDownloading && it != nil && it.State != StateCompleted && it.State != StateSeeding && it.Progress < 1
}

// dropDownload takes the download of a cancelled request out of its client and logs what fails.
// r.Status is the state the request was cancelled in. The caller holds s.mu.
func (s *Service) dropDownload(ctx context.Context, r *Request) {
	if (r.Status != StatusDownloading && r.Status != StatusImporting) || r.ClientID == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cancelTimeout)
	defer cancel()
	warn := func(msg string, err error) {
		slog.Warn("requests: "+msg, "request", r.ID, "release", r.ReleaseTitle, "err", err)
	}
	rec, c, err := s.clientFor(ctx, *r.ClientID)
	if errors.Is(err, ErrNotFound) {
		return
	}
	if err != nil {
		warn("removing a cancelled download failed", err)
		return
	}
	id := r.ClientItemID
	var it *Item
	items, err := c.List(ctx, rec.Category)
	switch {
	case err != nil && id == "":
		warn("removing a cancelled download failed", err)
		return
	case err != nil:
		warn("listing downloads failed, a cancelled download is removed without its files", err)
	case id != "":
		it = findItem(items, id)
	default:
		// The client did not tell the ID and the poller has not found the download yet.
		if it, err = s.findByName(ctx, r, items); it == nil {
			warn("the download of a cancelled request was not found in its client", err)
			return
		}
		id = it.ID
	}
	if err := c.Remove(ctx, id, deletePartialData(r.Status, it)); err != nil {
		warn("removing a cancelled download failed", err)
	}
}

// findByName finds the download of a request without an item ID by the release name, leaving out the
// items of other requests of the client. An exact name wins; of several that only start alike none is
// taken ("Vol 1" and "Vol 10").
func (s *Service) findByName(ctx context.Context, r *Request, items []Item) (*Item, error) {
	others, err := s.Store.query(ctx, `r.status IN ('downloading', 'importing')`)
	if err != nil {
		return nil, err
	}
	claimed := map[string]bool{}
	for _, o := range others {
		if o.ID != r.ID && o.ClientID != nil && *o.ClientID == *r.ClientID {
			claimed[o.ClientItemID] = true
		}
	}
	want := strings.Join(fold(trimExt(r.ReleaseTitle)), " ")
	var alike []*Item
	for i := range items {
		if claimed[items[i].ID] || !sameName(items[i].Name, r.ReleaseTitle) {
			continue
		}
		if strings.Join(fold(trimExt(items[i].Name)), " ") == want {
			return &items[i], nil
		}
		alike = append(alike, &items[i])
	}
	if len(alike) == 1 {
		return alike[0], nil
	}
	return nil, nil
}

// ---- progress ----

func (s *Service) missed(id int64, miss bool) int {
	s.missMu.Lock()
	defer s.missMu.Unlock()
	if s.misses == nil {
		s.misses = map[int64]int{}
	}
	if !miss {
		delete(s.misses, id)
		return 0
	}
	s.misses[id]++
	return s.misses[id]
}

// Poll updates the requests that are downloading from their clients. It reports whether any
// download is still running.
func (s *Service) Poll(ctx context.Context) bool {
	reqs, err := s.Store.Downloading(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("requests: listing downloads failed", "err", err)
		}
		return false
	}
	byClient := map[int64][]*Request{}
	for _, r := range reqs {
		if r.ClientID == nil {
			_ = s.Store.Fail(ctx, r.ID, DetailClientRemoved)
			continue
		}
		byClient[*r.ClientID] = append(byClient[*r.ClientID], r)
	}
	for cid, rs := range byClient {
		s.pollClient(ctx, cid, rs)
	}
	n, err := s.Store.Downloading(ctx)
	return err == nil && len(n) > 0
}

func (s *Service) pollClient(ctx context.Context, cid int64, rs []*Request) {
	rec, c, err := s.clientFor(ctx, cid)
	if errors.Is(err, ErrNotFound) {
		for _, r := range rs {
			_ = s.Store.Fail(ctx, r.ID, DetailClientRemoved)
		}
		return
	}
	var items []Item
	if err == nil {
		lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		items, err = c.List(lctx, rec.Category)
		cancel()
	}
	if err != nil {
		if ctx.Err() == nil {
			for _, r := range rs {
				_ = s.Store.SetDetail(ctx, r.ID, rec.Name+": "+DetailClientDown)
			}
		}
		return
	}
	claimed := map[string]bool{}
	for _, r := range rs {
		if r.ClientItemID != "" {
			claimed[r.ClientItemID] = true
		}
	}
	for _, r := range rs {
		s.apply(ctx, r, rec, items, claimed)
	}
}

func findItem(items []Item, id string) *Item {
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	return nil
}

// sameName tells whether a client's name for a download is the name of the release.
func sameName(item, release string) bool {
	a, b := strings.Join(fold(trimExt(item)), " "), strings.Join(fold(trimExt(release)), " ")
	return a != "" && b != "" && (a == b || strings.HasPrefix(a, b) || strings.HasPrefix(b, a))
}

func trimExt(s string) string {
	for _, e := range []string{".nzb", ".torrent"} {
		s = strings.TrimSuffix(s, e)
	}
	return s
}

// adoptWait is how long the poller waits for a download to show up in its client when the client
// did not tell its ID.
const adoptWait = 10 * time.Minute

func (s *Service) apply(ctx context.Context, r *Request, rec *ClientRecord, items []Item, claimed map[string]bool) {
	var it *Item
	if r.ClientItemID != "" {
		it = findItem(items, r.ClientItemID)
	} else {
		for i := range items {
			if !claimed[items[i].ID] && sameName(items[i].Name, r.ReleaseTitle) {
				it = &items[i]
				claimed[it.ID] = true
				if err := s.Store.SetItemID(ctx, r.ID, it.ID); err != nil {
					return
				}
				break
			}
		}
	}
	if it == nil {
		waited := r.GrabbedAt != nil && s.now().Sub(*r.GrabbedAt) < adoptWait
		switch {
		case r.ClientItemID == "" && waited:
		case r.ClientItemID == "":
			_ = s.Store.Fail(ctx, r.ID, DetailNotListed)
		case s.missed(r.ID, true) >= 2:
			s.missed(r.ID, false)
			_ = s.Store.Fail(ctx, r.ID, DetailItemGone)
		}
		return
	}
	s.missed(r.ID, false)
	switch it.State {
	case StateError:
		_ = s.Store.Fail(ctx, r.ID, DetailClientError+" ("+rec.Name+")")
	case StateCompleted, StateSeeding:
		if it.Progress >= 1 || it.State == StateCompleted {
			if s.Store.Complete(ctx, r.ID, rec.Mapping.Map(contentPath(rec.Kind, *it))) == nil {
				s.KickImport()
			}
			return
		}
		fallthrough
	default:
		_ = s.Store.SetProgress(ctx, r.ID, Progress{State: it.State, Fraction: it.Progress, Speed: it.Speed, ETA: it.ETA})
	}
}

// contentPath is where the files of a finished download are, as the client sees it: torrents live
// in a folder named after the content; usenet clients report the finished folder itself.
func contentPath(k Kind, it Item) string {
	if k.Protocol() == Usenet || it.Name == "" {
		return it.SavePath
	}
	if strings.Contains(it.SavePath, `\`) && !strings.Contains(it.SavePath, "/") {
		return strings.TrimRight(it.SavePath, `\`) + `\` + it.Name
	}
	return path.Join(it.SavePath, it.Name)
}

// ---- status of the clients ----

// ClientStatus is what the Downloads card shows.
type ClientStatus struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Kind      Kind   `json:"kind"`
	Protocol  string `json:"protocol"`
	Enabled   bool   `json:"enabled"`
	Reachable bool   `json:"reachable"`
	Error     string `json:"error,omitempty"`
	Active    int    `json:"active"` // downloads that are running or waiting
	Speed     int64  `json:"speed"`  // bytes per second, all downloads
	Version   string `json:"version,omitempty"`
}

type statusCache struct {
	at   time.Time
	list []ClientStatus
}

// statusTTL keeps several browsers from hitting the clients at once.
const statusTTL = 4 * time.Second

// Status asks every download client how it is doing.
func (s *Service) Status(ctx context.Context) ([]ClientStatus, error) {
	s.cacheMu.Lock()
	if s.status.list != nil && s.now().Sub(s.status.at) < statusTTL {
		out := slices.Clone(s.status.list)
		s.cacheMu.Unlock()
		return out, nil
	}
	s.cacheMu.Unlock()
	recs, err := s.Store.Clients(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ClientStatus, len(recs))
	var wg sync.WaitGroup
	for i, rec := range recs {
		out[i] = ClientStatus{ID: rec.ID, Name: rec.Name, Kind: rec.Kind, Protocol: string(rec.Kind.Protocol()), Enabled: rec.Enabled}
		if !rec.Enabled {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := s.client(rec)
			if err == nil {
				var items []Item
				cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
				defer cancel()
				items, err = c.List(cctx, rec.Category)
				for _, it := range items {
					switch it.State {
					case StateDownloading, StateQueued, StateChecking, StateProcessing:
						out[i].Active++
						out[i].Speed += it.Speed
					}
				}
			}
			if err != nil {
				out[i].Error = string(CodeOf(err))
				return
			}
			out[i].Reachable = true
		}()
	}
	wg.Wait()
	s.cacheMu.Lock()
	s.status = statusCache{at: s.now(), list: slices.Clone(out)}
	s.cacheMu.Unlock()
	return out, nil
}
