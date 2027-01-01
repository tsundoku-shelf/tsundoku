package requests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
)

// ---- fakes ----

type prowlarrFake struct {
	mu       sync.Mutex
	releases []map[string]any
	byQuery  map[string][]map[string]any // answers for single queries; the others get releases
	queries  []string
	fail     bool
}

func (f *prowlarrFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("X-Api-Key") != "pkey" {
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	if f.fail {
		http.Error(w, "boom", http.StatusInternalServerError)
		return
	}
	if r.URL.Path != "/api/v1/search" {
		http.NotFound(w, r)
		return
	}
	f.queries = append(f.queries, r.URL.Query().Get("query"))
	if rs, ok := f.byQuery[r.URL.Query().Get("query")]; ok {
		json.NewEncoder(w).Encode(rs)
		return
	}
	json.NewEncoder(w).Encode(f.releases)
}

func (f *prowlarrFake) searches() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.queries)
}

type qbItem struct {
	Hash, Name, State, Path string
	Progress                float64
	Speed, ETA              int64
}

type qbWorld struct {
	mu      sync.Mutex
	items   map[string]*qbItem
	added   []string
	cats    []string
	paused  []string
	resumed []string
	removed []string
	delFile []string
	nextID  int
	name    string // name given to torrents added by URL
}

func (f *qbWorld) set(h string, fn func(*qbItem)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f.items[h])
}

func (f *qbWorld) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r.ParseForm()
	if r.URL.Path == "/api/v2/auth/login" {
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "abc", Path: "/"})
		io.WriteString(w, "Ok.")
		return
	}
	if c, err := r.Cookie("SID"); err != nil || c.Value != "abc" {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	switch r.URL.Path {
	case "/api/v2/app/version":
		io.WriteString(w, "v4.6.5")
	case "/api/v2/torrents/add":
		u := r.Form.Get("urls")
		f.added = append(f.added, u)
		f.cats = append(f.cats, r.Form.Get("category"))
		if h := magnetHash(u); h != "" {
			f.items[h] = &qbItem{Hash: h, Name: f.name, State: "downloading", Path: "/downloads/tsundoku"}
		} else {
			f.nextID++
			h := fmt.Sprintf("%040d", f.nextID)
			f.items[h] = &qbItem{Hash: h, Name: f.name + ".epub", State: "downloading", Path: "/downloads/tsundoku"}
		}
		io.WriteString(w, "Ok.")
	case "/api/v2/torrents/info":
		var out []map[string]any
		for _, it := range f.items {
			out = append(out, map[string]any{"hash": it.Hash, "name": it.Name, "progress": it.Progress, "state": it.State,
				"save_path": it.Path, "size": 5000, "category": "tsundoku", "dlspeed": it.Speed, "eta": it.ETA})
		}
		json.NewEncoder(w).Encode(out)
	case "/api/v2/torrents/pause":
		f.paused = append(f.paused, r.Form.Get("hashes"))
	case "/api/v2/torrents/resume":
		f.resumed = append(f.resumed, r.Form.Get("hashes"))
	case "/api/v2/torrents/delete":
		f.removed = append(f.removed, r.Form.Get("hashes"))
		f.delFile = append(f.delFile, r.Form.Get("deleteFiles"))
		delete(f.items, r.Form.Get("hashes"))
	default:
		http.NotFound(w, r)
	}
}

type sabFake struct {
	mu      sync.Mutex
	queue   []map[string]any
	history []map[string]any
	added   []string
}

func (f *sabFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := r.URL.Query()
	if q.Get("apikey") != "skey" {
		io.WriteString(w, `{"status": false, "error": "API Key Incorrect"}`)
		return
	}
	switch q.Get("mode") {
	case "addurl":
		f.added = append(f.added, q.Get("name")+"|"+q.Get("cat")+"|"+q.Get("nzbname"))
		f.queue = append(f.queue, map[string]any{"nzo_id": "SABnzbd_nzo_1", "filename": q.Get("nzbname"), "percentage": "10",
			"status": "Downloading", "mb": "10", "cat": q.Get("cat"), "timeleft": "0:01:30"})
		io.WriteString(w, `{"status": true, "nzo_ids": ["SABnzbd_nzo_1"]}`)
	case "queue":
		json.NewEncoder(w).Encode(map[string]any{"queue": map[string]any{"kbpersec": "2048.0", "slots": f.queue}})
	case "history":
		json.NewEncoder(w).Encode(map[string]any{"history": map[string]any{"slots": f.history}})
	case "version":
		io.WriteString(w, `{"version": "4.3.1"}`)
	default:
		io.WriteString(w, `{"status": true}`)
	}
}

// ---- fixture ----

type fixture struct {
	t     *testing.T
	svc   *Service
	store *Store
	prow  *prowlarrFake
	qb    *qbWorld
	qbSrv *httptest.Server
	sab   *sabFake
	clock *time.Time
	user  int64
}

func newFixture(t *testing.T, withProwlarr bool) *fixture {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	box, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := &Store{DB: d, Box: box}
	res, err := d.Exec(`INSERT INTO users (username, password_hash, role) VALUES ('u', 'x', 'reader')`)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	clock := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	f := &fixture{t: t, store: st, prow: &prowlarrFake{}, qb: &qbWorld{items: map[string]*qbItem{}, name: "Dune - Frank Herbert [EPUB]"}, sab: &sabFake{}, clock: &clock, user: uid}
	f.svc = &Service{Store: st, Now: func() time.Time { return *f.clock }}
	if withProwlarr {
		ps := httptest.NewServer(f.prow)
		t.Cleanup(ps.Close)
		if _, err := st.SaveIndexer(ctx(t), IndexerInput{Name: "Prowlarr", BaseURL: ps.URL, APIKey: "pkey", Enabled: true, Categories: DefaultCategories()}); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *fixture) addQB(priority int, mapping PathMapping) *ClientRecord {
	f.t.Helper()
	if f.qbSrv == nil {
		f.qbSrv = httptest.NewServer(f.qb)
		f.t.Cleanup(f.qbSrv.Close)
	}
	c, err := f.store.CreateClient(ctx(f.t), ClientInput{Name: "qBittorrent", Kind: QBittorrent, BaseURL: f.qbSrv.URL, Username: "admin", Password: "pw",
		Category: "tsundoku", Enabled: true, Priority: priority, Mapping: mapping})
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

func (f *fixture) addSAB() *ClientRecord {
	f.t.Helper()
	srv := httptest.NewServer(f.sab)
	f.t.Cleanup(srv.Close)
	c, err := f.store.CreateClient(ctx(f.t), ClientInput{Name: "SABnzbd", Kind: SABnzbd, BaseURL: srv.URL, APIKey: "skey", Category: "books", Enabled: true, Priority: 2})
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

func (f *fixture) request(status Status, mt metadata.MediaType, title, author string, vol *float64, lang string) *Request {
	f.t.Helper()
	r, _, err := f.store.Create(ctx(f.t), NewRequest{UserID: f.user, MediaType: mt, Title: title, Author: author, Volume: vol, Language: lang, Status: StatusApproved})
	if err != nil {
		f.t.Fatal(err)
	}
	if status != StatusApproved {
		f.store.DB.Exec(`UPDATE requests SET status = ? WHERE id = ?`, string(status), r.ID)
	}
	return f.get(r.ID)
}

func (f *fixture) get(id int64) *Request {
	f.t.Helper()
	r, err := f.store.Request(ctx(f.t), id)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

const hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func magnet(hash string) string { return "magnet:?xt=urn:btih:" + hash + "&dn=x" }

func rel(guid, title, proto string, size int64, seeders int) map[string]any {
	m := map[string]any{"guid": guid, "title": title, "indexer": "Indexer", "indexerId": 1, "protocol": proto, "size": size,
		"publishDate": "2026-05-25T00:00:00Z", "categories": []map[string]any{{"id": 7020}}}
	if proto == "torrent" {
		m["seeders"] = seeders
	}
	return m
}

// ---- tests ----

func TestWorkerGrabsFollowsAndCompletes(t *testing.T) {
	f := newFixture(t, true)
	f.addQB(1, PathMapping{Remote: "/downloads", Local: "/data/dl"})
	good := rel("g1", "Dune - Frank Herbert [EPUB]", "torrent", 2<<20, 40)
	good["magnetUrl"] = magnet(hashA)
	pdf := rel("g2", "Dune - Frank Herbert PDF", "torrent", 9<<20, 90)
	pdf["downloadUrl"] = "http://x/dl"
	f.prow.releases = []map[string]any{pdf, rel("g3", "Neuromancer epub", "torrent", 1<<20, 50), good}
	r := f.request(StatusApproved, metadata.MediaBook, "Dune", "Frank Herbert", nil, "")

	f.svc.SearchDue(ctx(t))

	r = f.get(r.ID)
	if r.Status != StatusDownloading || r.ReleaseTitle != "Dune - Frank Herbert [EPUB]" || r.ReleaseIndexer != "Indexer" || r.ReleaseProtocol != "torrent" ||
		r.ReleaseSize != 2<<20 || r.ClientID == nil || r.ClientName != "qBittorrent" || r.ClientItemID != hashA || r.GrabbedAt == nil {
		t.Fatalf("after grab: %+v", r)
	}
	if len(f.qb.added) != 1 || f.qb.added[0] != magnet(hashA) || f.qb.cats[0] != "tsundoku" {
		t.Fatalf("client got %v %v", f.qb.added, f.qb.cats)
	}
	if got := strings.Join(f.prow.queries, "|"); got != "Dune Herbert" {
		t.Fatalf("queries: %s", got)
	}

	// Progress.
	f.qb.set(hashA, func(i *qbItem) { i.Progress, i.Speed, i.ETA = 0.5, 4_300_000, 60 })
	if !f.svc.Poll(ctx(t)) {
		t.Fatal("a running download is active")
	}
	r = f.get(r.ID)
	if r.Status != StatusDownloading || r.DownloadProgress != 0.5 || r.DownloadSpeed != 4_300_000 || r.DownloadETA != 60 || r.DownloadState != StateDownloading {
		t.Fatalf("progress: %+v", r)
	}

	// Done: importing, with the path as this machine sees it.
	f.qb.set(hashA, func(i *qbItem) { i.Progress, i.State, i.Speed, i.ETA = 1, "stalledUP", 0, 8640000 })
	if f.svc.Poll(ctx(t)) {
		t.Fatal("nothing runs any more")
	}
	r = f.get(r.ID)
	if r.Status != StatusImporting || r.DownloadPath != "/data/dl/tsundoku/Dune - Frank Herbert [EPUB]" || r.DownloadProgress != 1 {
		t.Fatalf("complete: %+v", r)
	}
}

func TestWorkerHandsOverDownloadURLAndAdoptsByName(t *testing.T) {
	f := newFixture(t, true)
	f.addQB(1, PathMapping{})
	rl := rel("g1", "Dune - Frank Herbert [EPUB]", "torrent", 2<<20, 40)
	rl["downloadUrl"] = "http://prowlarr/1/download?apikey=k&link=x"
	f.prow.releases = []map[string]any{rl}
	r := f.request(StatusApproved, metadata.MediaBook, "Dune", "Frank Herbert", nil, "")
	f.svc.SearchDue(ctx(t))
	r = f.get(r.ID)
	if r.Status != StatusDownloading || r.ClientItemID != "" || f.qb.added[0] != "http://prowlarr/1/download?apikey=k&link=x" {
		t.Fatalf("grab: %+v %v", r, f.qb.added)
	}
	f.svc.Poll(ctx(t))
	r = f.get(r.ID)
	if r.ClientItemID != fmt.Sprintf("%040d", 1) || r.Status != StatusDownloading {
		t.Fatalf("adopted: %+v", r)
	}
	// A download that never shows up fails after the wait.
	r2 := f.request(StatusApproved, metadata.MediaBook, "Other", "", nil, "")
	if _, err := f.store.MarkGrabbed(ctx(t), r2.ID, []Status{StatusApproved}, Grabbed{ReleaseTitle: "Nothing like it", ClientID: *r.ClientID, At: *f.clock}); err != nil {
		t.Fatal(err)
	}
	*f.clock = f.clock.Add(adoptWait + time.Minute)
	f.svc.Poll(ctx(t))
	if r2 = f.get(r2.ID); r2.Status != StatusFailed || r2.StatusDetail != DetailNotListed {
		t.Fatalf("not listed: %+v", r2)
	}
}

func TestWorkerNoReleaseRetrySchedule(t *testing.T) {
	f := newFixture(t, true)
	f.addQB(1, PathMapping{})
	f.prow.releases = []map[string]any{rel("g3", "Neuromancer epub", "torrent", 1<<20, 50), rel("g4", "Dune epub", "torrent", 1<<20, 0)}
	r := f.request(StatusApproved, metadata.MediaBook, "Dune", "Frank Herbert", nil, "")

	start := *f.clock
	want := []time.Duration{6 * time.Hour, 12 * time.Hour, 24 * time.Hour, 24 * time.Hour}
	for i, d := range want {
		f.svc.SearchDue(ctx(t))
		r = f.get(r.ID)
		if r.Status != StatusSearching || r.StatusDetail != DetailNoRelease || r.SearchAttempts != i+1 || r.LastSearchAt == nil || r.NextSearchAt == nil {
			t.Fatalf("attempt %d: %+v", i+1, r)
		}
		if got := r.NextSearchAt.Sub(*f.clock); got != d {
			t.Fatalf("attempt %d: next in %v, want %v", i+1, got, d)
		}
		// Not due yet: another pass does not search.
		n := f.prow.searches()
		f.svc.SearchDue(ctx(t))
		if f.prow.searches() != n {
			t.Fatal("searched before the time")
		}
		*f.clock = f.clock.Add(d)
	}
	_ = start

	// When a good release shows up, the next try grabs it.
	good := rel("g1", "Dune - Frank Herbert epub", "torrent", 2<<20, 5)
	good["magnetUrl"] = magnet(hashA)
	f.prow.releases = append(f.prow.releases, good)
	f.svc.SearchDue(ctx(t))
	if r = f.get(r.ID); r.Status != StatusDownloading || r.NextSearchAt != nil {
		t.Fatalf("grab on retry: %+v", r)
	}
}

func TestWorkerServiceProblems(t *testing.T) {
	// Prowlarr not set up.
	f := newFixture(t, false)
	f.addQB(1, PathMapping{})
	r := f.request(StatusApproved, metadata.MediaBook, "Dune", "", nil, "")
	f.svc.SearchDue(ctx(t))
	r = f.get(r.ID)
	if r.Status != StatusSearching || r.StatusDetail != DetailNoProwlarr || r.SearchAttempts != 0 || r.NextSearchAt.Sub(*f.clock) != RetryService {
		t.Fatalf("no prowlarr: %+v", r)
	}

	// Prowlarr unreachable.
	f = newFixture(t, true)
	f.addQB(1, PathMapping{})
	f.prow.fail = true
	r = f.request(StatusApproved, metadata.MediaBook, "Dune", "", nil, "")
	f.svc.SearchDue(ctx(t))
	r = f.get(r.ID)
	if r.Status != StatusSearching || !strings.HasPrefix(r.StatusDetail, DetailProwlarrDown) || r.SearchAttempts != 0 || r.NextSearchAt.Sub(*f.clock) != RetryService {
		t.Fatalf("prowlarr down: %+v", r)
	}

	// No client for the protocol of the best release.
	f = newFixture(t, true)
	f.addQB(1, PathMapping{})
	nzb := rel("n1", "Dune epub", "usenet", 2<<20, 0)
	nzb["downloadUrl"] = "http://x/nzb"
	f.prow.releases = []map[string]any{nzb}
	r = f.request(StatusApproved, metadata.MediaBook, "Dune", "", nil, "")
	f.svc.SearchDue(ctx(t))
	r = f.get(r.ID)
	if r.Status != StatusSearching || !strings.HasPrefix(r.StatusDetail, DetailNoClient) || r.NextSearchAt.Sub(*f.clock) != RetryService {
		t.Fatalf("no client: %+v", r)
	}
}

func TestWorkerUsenetWithSABnzbd(t *testing.T) {
	f := newFixture(t, true)
	f.addQB(1, PathMapping{})
	f.addSAB()
	nzb := rel("n1", "Berserk v03 cbz", "usenet", 90<<20, 0)
	nzb["downloadUrl"] = "http://prowlarr/1/download?apikey=k"
	v := 3.0
	r := f.request(StatusApproved, metadata.MediaManga, "Berserk", "", &v, "")
	f.prow.releases = []map[string]any{nzb}
	f.qb.added = nil
	f.svc.SearchDue(ctx(t))
	r = f.get(r.ID)
	if r.Status != StatusDownloading || r.ClientKind != SABnzbd || r.ClientItemID != "SABnzbd_nzo_1" || r.ReleaseProtocol != "usenet" || len(f.qb.added) != 0 {
		t.Fatalf("usenet grab: %+v", r)
	}
	if len(f.sab.added) != 1 || f.sab.added[0] != "http://prowlarr/1/download?apikey=k|books|Berserk v03 cbz" {
		t.Fatalf("sab got %v", f.sab.added)
	}
	f.svc.Poll(ctx(t))
	r = f.get(r.ID)
	if r.DownloadProgress != 0.1 || r.DownloadSpeed != 2048*1024 || r.DownloadETA != 90 {
		t.Fatalf("sab progress: %+v", r)
	}
	f.sab.mu.Lock()
	f.sab.queue = nil
	f.sab.history = []map[string]any{{"nzo_id": "SABnzbd_nzo_1", "name": "Berserk v03", "storage": "/complete/books/Berserk v03", "bytes": 1000, "status": "Completed", "category": "books"}}
	f.sab.mu.Unlock()
	f.svc.Poll(ctx(t))
	if r = f.get(r.ID); r.Status != StatusImporting || r.DownloadPath != "/complete/books/Berserk v03" {
		t.Fatalf("sab complete: %+v", r)
	}
}

func TestPollFailures(t *testing.T) {
	f := newFixture(t, true)
	c := f.addQB(1, PathMapping{})
	grab := func(h string) *Request {
		r := f.request(StatusApproved, metadata.MediaBook, "Dune "+h[:3], "", nil, "")
		out, err := f.store.MarkGrabbed(ctx(t), r.ID, []Status{StatusApproved}, Grabbed{ReleaseTitle: "x", ClientID: c.ID, ClientItemID: h, At: *f.clock})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	hErr, hGone := strings.Repeat("e", 40), strings.Repeat("f", 40)
	f.qb.items[hErr] = &qbItem{Hash: hErr, Name: "e", State: "error", Path: "/d"}
	rErr, rGone := grab(hErr), grab(hGone)

	f.svc.Poll(ctx(t))
	if r := f.get(rErr.ID); r.Status != StatusFailed || !strings.HasPrefix(r.StatusDetail, DetailClientError) {
		t.Fatalf("error: %+v", r)
	}
	// One miss is tolerated (SABnzbd moves jobs from the queue to the history), the second one fails.
	if r := f.get(rGone.ID); r.Status != StatusDownloading {
		t.Fatalf("first miss: %+v", r)
	}
	f.svc.Poll(ctx(t))
	if r := f.get(rGone.ID); r.Status != StatusFailed || r.StatusDetail != DetailItemGone {
		t.Fatalf("gone: %+v", r)
	}

	// An unreachable client leaves the request downloading with a note, which goes when it is back.
	r := grab(strings.Repeat("d", 40))
	f.qbSrv.Close()
	f.svc.Poll(ctx(t))
	if r = f.get(r.ID); r.Status != StatusDownloading || !strings.Contains(r.StatusDetail, DetailClientDown) {
		t.Fatalf("unreachable: %+v", r)
	}

	// A deleted client fails its downloads.
	if err := f.store.DeleteClient(ctx(t), c.ID); err != nil {
		t.Fatal(err)
	}
	f.svc.Poll(ctx(t))
	if r = f.get(r.ID); r.Status != StatusFailed || r.StatusDetail != DetailClientRemoved {
		t.Fatalf("client removed: %+v", r)
	}
}

func TestControlPauseResumeRemove(t *testing.T) {
	f := newFixture(t, true)
	f.addQB(1, PathMapping{})
	good := rel("g1", "Dune - Frank Herbert [EPUB]", "torrent", 2<<20, 40)
	good["magnetUrl"] = magnet(hashA)
	f.prow.releases = []map[string]any{good}
	r := f.request(StatusApproved, metadata.MediaBook, "Dune", "Frank Herbert", nil, "")
	f.svc.SearchDue(ctx(t))
	r = f.get(r.ID)

	if err := f.svc.Pause(ctx(t), r); err != nil || f.qb.paused[0] != hashA {
		t.Fatalf("pause: %v %v", err, f.qb.paused)
	}
	if r = f.get(r.ID); r.DownloadState != StatePaused {
		t.Fatalf("paused: %+v", r)
	}
	if err := f.svc.Resume(ctx(t), r); err != nil || f.qb.resumed[0] != hashA {
		t.Fatalf("resume: %v", err)
	}

	// Remove with files and search again.
	out, err := f.svc.Remove(ctx(t), r, true, false)
	if err != nil || out.Status != StatusApproved || out.ClientID != nil || out.ReleaseTitle != "" || f.qb.delFile[0] != "true" {
		t.Fatalf("remove: %+v %v %v", out, err, f.qb.delFile)
	}
	if _, err := f.svc.Remove(ctx(t), out, false, false); err != ErrConflict {
		t.Fatalf("second remove: %v", err)
	}
	if err := f.svc.Pause(ctx(t), out); err != ErrConflict {
		t.Fatalf("pause of an idle request: %v", err)
	}

	// Grab again by hand, then remove and cancel.
	r, err = f.svc.GrabByGUID(ctx(t), out, "g1", []Status{StatusApproved})
	if err != nil || r.Status != StatusDownloading {
		t.Fatalf("manual grab: %+v %v", r, err)
	}
	if _, err := f.svc.GrabByGUID(ctx(t), r, "g1", []Status{StatusApproved}); err != ErrConflict {
		t.Fatalf("grab while downloading: %v", err)
	}
	out, err = f.svc.Remove(ctx(t), r, false, true)
	if err != nil || out.Status != StatusCancelled || f.qb.delFile[1] != "false" {
		t.Fatalf("remove+cancel: %+v %v", out, err)
	}
	if _, err := f.svc.GrabByGUID(ctx(t), f.get(out.ID), "nope", []Status{StatusCancelled}); err != ErrUnknownRelease {
		t.Fatalf("unknown release: %v", err)
	}
}

func TestCancelRemovesTheDownload(t *testing.T) {
	const other = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const name = "Dune - Frank Herbert [EPUB]"
	unfinished := qbItem{Hash: hashA, Name: name, State: "downloading", Progress: 0.5}
	seeding := qbItem{Hash: hashA, Name: name, State: "stalledUP", Progress: 1}
	for _, tc := range []struct {
		label   string
		status  Status
		itemID  string // what the request knows
		items   []qbItem
		removed string // "hash deleteFiles", "" for nothing
	}{
		{"unfinished", StatusDownloading, hashA, []qbItem{unfinished}, hashA + " true"},
		{"finished, not polled yet", StatusDownloading, hashA, []qbItem{seeding}, hashA + " false"},
		{"completed and paused", StatusDownloading, hashA, []qbItem{{Hash: hashA, Name: name, State: "pausedUP", Progress: 1}}, hashA + " false"},
		{"importing", StatusImporting, hashA, []qbItem{seeding}, hashA + " false"},
		{"importing, client says unfinished", StatusImporting, hashA, []qbItem{unfinished}, hashA + " false"},
		{"not listed", StatusDownloading, hashA, nil, hashA + " false"},
		{"found by name", StatusDownloading, "", []qbItem{unfinished, {Hash: other, Name: "Emma", State: "downloading"}}, hashA + " true"},
		{"exact name wins", StatusDownloading, "", []qbItem{{Hash: other, Name: name + " Deluxe", State: "downloading"}, unfinished}, hashA + " true"},
		{"several alike", StatusDownloading, "", []qbItem{{Hash: hashA, Name: name + " 1", State: "downloading"}, {Hash: other, Name: name + " 2", State: "downloading"}}, ""},
		{"nothing matches", StatusDownloading, "", []qbItem{{Hash: other, Name: "Emma", State: "downloading"}}, ""},
		{"searching", StatusSearching, "", []qbItem{unfinished}, ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			f := newFixture(t, false)
			rec := f.addQB(1, PathMapping{})
			for _, it := range tc.items {
				f.qb.items[it.Hash] = &it
			}
			r := f.request(tc.status, metadata.MediaBook, "Dune", "Frank Herbert", nil, "")
			if tc.status != StatusSearching {
				f.store.DB.Exec(`UPDATE requests SET client_id = ?, client_item_id = ?, release_title = ? WHERE id = ?`, rec.ID, tc.itemID, name, r.ID)
			}
			out, err := f.svc.Cancel(ctx(t), r.ID)
			if err != nil || out.Status != StatusCancelled {
				t.Fatalf("cancel: %+v %v", out, err)
			}
			var got []string
			for i := range f.qb.removed {
				got = append(got, f.qb.removed[i]+" "+f.qb.delFile[i])
			}
			if strings.Join(got, ",") != tc.removed {
				t.Fatalf("removed %v, want %q", got, tc.removed)
			}
			if _, err := f.svc.Cancel(ctx(t), r.ID); err != ErrConflict {
				t.Fatalf("again: %v", err)
			}
		})
	}
}

func TestCancelLeavesTheItemOfAnotherRequest(t *testing.T) {
	f := newFixture(t, false)
	rec := f.addQB(1, PathMapping{})
	const name = "Dune - Frank Herbert [EPUB]"
	f.qb.items[hashA] = &qbItem{Hash: hashA, Name: name, State: "downloading"}
	mine := f.request(StatusDownloading, metadata.MediaBook, "Dune", "Frank Herbert", nil, "")
	theirs := f.request(StatusDownloading, metadata.MediaBook, "Emma", "Jane Austen", nil, "")
	f.store.DB.Exec(`UPDATE requests SET client_id = ?, release_title = ? WHERE id IN (?, ?)`, rec.ID, name, mine.ID, theirs.ID)
	f.store.DB.Exec(`UPDATE requests SET client_item_id = ? WHERE id = ?`, hashA, theirs.ID)
	if _, err := f.svc.Cancel(ctx(t), mine.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.qb.removed) != 0 || f.get(theirs.ID).Status != StatusDownloading {
		t.Fatalf("touched the other request: %v", f.qb.removed)
	}
}

func TestCancelWithTheClientDown(t *testing.T) {
	f := newFixture(t, false)
	rec := f.addQB(1, PathMapping{})
	f.qbSrv.Close()
	for _, itemID := range []string{hashA, ""} {
		r := f.request(StatusDownloading, metadata.MediaBook, "Dune "+itemID, "Frank Herbert", nil, "")
		f.store.DB.Exec(`UPDATE requests SET client_id = ?, client_item_id = ? WHERE id = ?`, rec.ID, itemID, r.ID)
		if out, err := f.svc.Cancel(ctx(t), r.ID); err != nil || out.Status != StatusCancelled {
			t.Fatalf("cancel: %+v %v", out, err)
		}
	}
}

func TestStatusAndAddressCheck(t *testing.T) {
	f := newFixture(t, true)
	c := f.addQB(1, PathMapping{})
	f.qb.items[hashA] = &qbItem{Hash: hashA, Name: "a", State: "downloading", Speed: 1000}
	f.qb.items[strings.Repeat("b", 40)] = &qbItem{Hash: strings.Repeat("b", 40), Name: "b", State: "downloading", Speed: 500}
	f.qb.items[strings.Repeat("c", 40)] = &qbItem{Hash: strings.Repeat("c", 40), Name: "c", State: "stalledUP"}
	if _, err := f.store.CreateClient(ctx(t), ClientInput{Name: "Off", Kind: Transmission, BaseURL: "http://127.0.0.1:1", Enabled: false, Priority: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.CreateClient(ctx(t), ClientInput{Name: "Dead", Kind: Transmission, BaseURL: "http://127.0.0.1:1", Enabled: true, Priority: 6}); err != nil {
		t.Fatal(err)
	}
	st, err := f.svc.Status(ctx(t))
	if err != nil || len(st) != 3 {
		t.Fatalf("status: %+v %v", st, err)
	}
	if s := st[0]; s.ID != c.ID || !s.Reachable || s.Active != 2 || s.Speed != 1500 || s.Kind != QBittorrent {
		t.Fatalf("qb: %+v", s)
	}
	if s := st[1]; s.Enabled || s.Reachable || s.Name != "Off" {
		t.Fatalf("disabled: %+v", s)
	}
	if s := st[2]; !s.Enabled || s.Reachable || s.Error != string(CodeUnreachable) {
		t.Fatalf("dead: %+v", s)
	}

	base := f.prow
	_ = base
	cfg, _ := f.store.Indexer(ctx(t))
	for addr, ok := range map[string]bool{magnet(hashA): true, cfg.BaseURL + "/1/download?apikey=k": true, "http://evil.example/x": false,
		"file:///etc/passwd": false, "http://127.0.0.1:22/": false} {
		err := f.svc.CheckAddress(ctx(t), addr)
		if (err == nil) != ok {
			t.Errorf("CheckAddress(%q) = %v", addr, err)
		}
	}
}

func TestRetryDelay(t *testing.T) {
	for n, want := range map[int]time.Duration{0: 6 * time.Hour, 1: 6 * time.Hour, 2: 12 * time.Hour, 3: 24 * time.Hour, 4: 24 * time.Hour, 20: 24 * time.Hour} {
		if got := RetryDelay(n); got != want {
			t.Errorf("RetryDelay(%d) = %v, want %v", n, got, want)
		}
	}
}

func TestQueries(t *testing.T) {
	v := 3.0
	for _, c := range []struct {
		w    Wanted
		want string
	}{
		{Wanted{MediaType: metadata.MediaBook, Title: "Dune", Author: "Frank Herbert, Brian"}, "Dune Herbert|Dune"},
		{Wanted{MediaType: metadata.MediaBook, Title: "Das NEINhorn und die Schlangeweile (German Edition)", Author: "Marc-Uwe Kling", Series: "Das NEINhorn", Volume: &v},
			"Das NEINhorn und die Schlangeweile Kling|Das NEINhorn und die Schlangeweile|Das NEINhorn 3"},
		{Wanted{MediaType: metadata.MediaBook, Title: "Canvas: Roman", Author: "Poznanski, Ursula"}, "Canvas Poznanski|Canvas"},
		{Wanted{MediaType: metadata.MediaBook, Title: "Dune"}, "Dune"},
		{Wanted{MediaType: metadata.MediaManga, Title: "Berserk", Volume: &v}, "Berserk 3|Berserk"},
		{Wanted{MediaType: metadata.MediaComic, Title: "Saga", Author: "ignored"}, "Saga"},
	} {
		if got := strings.Join(Queries(c.w), "|"); got != c.want {
			t.Errorf("Queries(%+v) = %q, want %q", c.w, got, c.want)
		}
	}
}

func TestWorkerFallsBackToTheNextQuery(t *testing.T) {
	f := newFixture(t, true)
	f.addQB(1, PathMapping{})
	good := rel("g1", "Frank Herbert - Dune [EPUB]", "torrent", 2<<20, 40)
	good["magnetUrl"] = magnet(hashA)
	f.prow.releases = []map[string]any{}
	f.prow.byQuery = map[string][]map[string]any{"Dune": {good}}
	r := f.request(StatusApproved, metadata.MediaBook, "Dune", "Frank Herbert", nil, "")
	f.svc.SearchDue(ctx(t))
	if r = f.get(r.ID); r.Status != StatusDownloading {
		t.Fatalf("status %s", r.Status)
	}
	if got := strings.Join(f.prow.queries, "|"); got != "Dune Herbert|Dune" {
		t.Fatalf("queries: %s", got)
	}
}

// A pack does not end the search: a later query may find the volume alone.
func TestWorkerTakesAPackOnlyAsALastResort(t *testing.T) {
	pack := rel("p", "Berserk v01-41 (Digital) CBZ", "torrent", 4<<30, 50)
	single := rel("s", "Berserk v03 (Digital) CBZ", "torrent", 80<<20, 5)
	pack["magnetUrl"], single["magnetUrl"] = magnet(hashA), magnet(strings.Repeat("b", 40))
	for _, c := range []struct {
		name    string
		byTitle []map[string]any // answer of the second query
		want    string
	}{
		{"single in the second query", []map[string]any{pack, single}, "Berserk v03 (Digital) CBZ"},
		{"only the pack", []map[string]any{pack}, "Berserk v01-41 (Digital) CBZ"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, true)
			f.addQB(1, PathMapping{})
			f.prow.byQuery = map[string][]map[string]any{"Berserk 3": {pack}, "Berserk": c.byTitle}
			v := 3.0
			r := f.request(StatusApproved, metadata.MediaManga, "Berserk", "", &v, "")
			f.svc.SearchDue(t.Context())
			if got := f.get(r.ID); got.Status != StatusDownloading || got.ReleaseTitle != c.want {
				t.Fatalf("%s %q", got.Status, got.ReleaseTitle)
			}
			if f.prow.searches() != 2 {
				t.Fatalf("queries %q", f.prow.queries)
			}
		})
	}
}

func TestWorkerDoesNotGrabAReleaseAnotherRequestHas(t *testing.T) {
	f := newFixture(t, true)
	f.addQB(1, PathMapping{})
	one := rel("g1", "Frank Herbert - Dune [EPUB]", "torrent", 2<<20, 40)
	one["magnetUrl"] = magnet(hashA)
	f.prow.releases = []map[string]any{one}
	a := f.request(StatusApproved, metadata.MediaBook, "Dune", "Frank Herbert", nil, "")
	b := f.request(StatusApproved, metadata.MediaBook, "Dune", "F. Herbert", nil, "")
	if a.ID == b.ID {
		t.Fatal("two requests expected")
	}
	f.svc.SearchDue(ctx(t))
	a, b = f.get(a.ID), f.get(b.ID)
	if a.Status != StatusDownloading || b.Status != StatusSearching || b.StatusDetail != DetailNoRelease || len(f.qb.added) != 1 {
		t.Fatalf("a: %s, b: %s %q, added %v", a.Status, b.Status, b.StatusDetail, f.qb.added)
	}
	// The same request may grab its own release again (after the download was removed), another release goes to the other.
	other := rel("g2", "Frank Herbert - Dune epub", "torrent", 2<<20, 40)
	other["magnetUrl"] = magnet("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	f.prow.releases = []map[string]any{one, other}
	*f.clock = f.clock.Add(48 * time.Hour)
	f.svc.SearchDue(ctx(t))
	if b = f.get(b.ID); b.Status != StatusDownloading || b.ReleaseTitle != "Frank Herbert - Dune epub" {
		t.Fatalf("b: %s %q", b.Status, b.ReleaseTitle)
	}
}

func TestRequestOfASeriesVolumeKeepsTheVolumeTitle(t *testing.T) {
	f := newFixture(t, false)
	d := f.store.DB
	for _, q := range []string{
		`INSERT INTO libraries (id, name, root_path, kind, mode) VALUES (1, 'Books', '/x', 'book', 'managed')`,
		`INSERT INTO series (id, library_id, title) VALUES (1, 1, 'Das NEINhorn')`,
		`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (1, 2, '', 'p', 'Das NEINhorn und die Schlangeweile')`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	id := int64(1)
	two, one := 2.0, 1.0
	r, _, err := f.store.Create(ctx(t), NewRequest{UserID: f.user, MediaType: metadata.MediaBook, Title: "Das NEINhorn", Volume: &two, SeriesID: &id, Status: StatusApproved})
	if err != nil || r.Title != "Das NEINhorn und die Schlangeweile" || r.Series != "Das NEINhorn" {
		t.Fatalf("%+v %v", r, err)
	}
	// No known title: the series name stays as title.
	r, _, err = f.store.Create(ctx(t), NewRequest{UserID: f.user, MediaType: metadata.MediaBook, Title: "Das NEINhorn", Volume: &one, SeriesID: &id, Status: StatusApproved})
	if err != nil || r.Title != "Das NEINhorn" || r.Series != "Das NEINhorn" {
		t.Fatalf("%+v %v", r, err)
	}
	// The same volume asked for under the volume's title is the same request.
	_, created, err := f.store.Create(ctx(t), NewRequest{UserID: f.user, MediaType: metadata.MediaBook, Title: "Something else", Volume: &two, SeriesID: &id, Status: StatusApproved})
	if err != nil || created {
		t.Fatalf("created %v %v", created, err)
	}
}

func TestDismissHidesFinishedRequestsOnly(t *testing.T) {
	f := newFixture(t, false)
	c := ctx(t)
	if _, err := f.store.DB.Exec(`INSERT INTO users (username, password_hash, role) VALUES ('other', 'x', 'reader')`); err != nil {
		t.Fatal(err)
	}
	var other int64
	if err := f.store.DB.QueryRow(`SELECT id FROM users WHERE username = 'other'`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'M', '/m', 'manga')`,
		`INSERT INTO series (id, library_id, title) VALUES (1, 1, 'S')`} {
		if _, err := f.store.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	add := func(user int64, vol float64, status Status) int64 {
		t.Helper()
		res, err := f.store.DB.Exec(`INSERT INTO requests (user_id, media_type, title, volume, status) VALUES (?, 'book', 'T', ?, ?)`, user, vol, string(status))
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	done1, done2 := add(f.user, 1, StatusAvailable), add(other, 2, StatusDenied)
	failed, active := add(f.user, 3, StatusFailed), add(f.user, 4, StatusPending)

	if err := f.store.Dismiss(c, active, nil); err != ErrConflict {
		t.Fatalf("active: %v", err)
	}
	if err := f.store.Dismiss(c, done2, &f.user); err != ErrNotFound {
		t.Fatalf("someone else's: %v", err)
	}
	if err := f.store.Dismiss(c, 9999, nil); err != ErrNotFound {
		t.Fatalf("missing: %v", err)
	}
	if err := f.store.Dismiss(c, done1, &f.user); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Dismiss(c, done1, &f.user); err != ErrNotFound {
		t.Fatalf("twice: %v", err)
	}
	if l, _ := f.store.List(c, FilterDone, nil); len(l) != 1 || l[0].ID != done2 {
		t.Fatalf("list: %+v", l)
	}
	if cnt, _ := f.store.Counts(c, nil); cnt[FilterDone] != 1 || cnt[FilterFailed] != 1 || cnt[FilterOpen] != 1 {
		t.Fatalf("counts: %v", cnt)
	}

	if _, err := f.store.DismissFinished(c, FilterOpen, nil); err == nil {
		t.Fatal("open must not be clearable")
	}
	if n, err := f.store.DismissFinished(c, FilterDone, nil); err != nil || n != 1 {
		t.Fatalf("bulk: %d %v", n, err)
	}
	if cnt, _ := f.store.Counts(c, nil); cnt[FilterDone] != 0 || cnt[FilterFailed] != 1 || cnt[FilterOpen] != 1 {
		t.Fatalf("counts after bulk: %v", cnt)
	}
	if n, _ := f.store.DismissFinished(c, FilterFailed, &other); n != 0 {
		t.Fatalf("other user's failed: %d", n)
	}
	_ = failed

	// The watcher still remembers the volumes.
	if _, err := f.store.DB.Exec(`UPDATE requests SET series_id = 1`); err != nil {
		t.Fatal(err)
	}
	ever, err := f.store.EverRequested(c, 1)
	if err != nil || !ever[1] || !ever[2] || !ever[3] {
		t.Fatalf("ever requested: %v %v", ever, err)
	}
}

func TestRequestOfASeriesVolumeUsesTheVolumeAuthor(t *testing.T) {
	f := newFixture(t, false)
	d := f.store.DB
	for _, q := range []string{
		`INSERT INTO libraries (id, name, root_path, kind, mode) VALUES (1, 'Books', '/x', 'book', 'managed')`,
		`INSERT INTO authors (id, name) VALUES (1, 'Douglas Adams')`,
		`INSERT INTO series (id, library_id, title, author_id) VALUES (1, 1, 'The Meaning of Liff', 1)`,
		`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title, author) VALUES (1, 3, '', 'p', 'Afterliff', 'John Lloyd, Jon Canter')`,
		`INSERT INTO series_known_volumes (series_id, number, release_date, provider, title) VALUES (1, 1, '', 'p', 'The Meaning of Liff')`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ref, err := f.store.Series(ctx(t), 1)
	if err != nil || ref.Author != "Douglas Adams" {
		t.Fatalf("%+v %v", ref, err)
	}
	created, _, err := f.store.RequestVolumes(ctx(t), ref, []float64{1, 3}, f.user, StatusApproved, nil)
	if err != nil || len(created) != 2 {
		t.Fatalf("%v %v", created, err)
	}
	byVol := map[float64]*Request{}
	for _, r := range created {
		byVol[*r.Volume] = r
	}
	if r := byVol[3]; r.Author != "John Lloyd, Jon Canter" || r.Title != "Afterliff" {
		t.Errorf("volume 3: %q %q", r.Author, r.Title)
	}
	// No known volume author: the series author stays.
	if r := byVol[1]; r.Author != "Douglas Adams" {
		t.Errorf("volume 1: %q", r.Author)
	}
	// A lookup in the language of the series overlays the author.
	if _, err := d.Exec(`INSERT INTO series_volume_lookups (series_id, number, language, title, provider, author, checked_at) VALUES (1, 1, 'de', 'Der Sinn von Liff', 'p', 'Douglas Adams, John Lloyd', '2026-01-01 00:00:00')`); err != nil {
		t.Fatal(err)
	}
	v, err := f.store.SeriesVolumes(ctx(t), 1)
	if err != nil || v.Info.Authors[1] != "Douglas Adams, John Lloyd" || v.Info.Authors[3] != "John Lloyd, Jon Canter" {
		t.Fatalf("%v %v", v.Info.Authors, err)
	}
	// A request made before the author was known gets it before the search.
	if _, err := d.Exec(`UPDATE requests SET author = 'Douglas Adams' WHERE id = ?`, byVol[3].ID); err != nil {
		t.Fatal(err)
	}
	old := f.get(byVol[3].ID)
	if w := f.svc.Wanted(ctx(t), old); w.Author != "John Lloyd, Jon Canter" {
		t.Errorf("wanted author %q", w.Author)
	}
	if got := f.get(byVol[3].ID); got.Author != "John Lloyd, Jon Canter" {
		t.Errorf("stored author %q", got.Author)
	}
}

func TestWorkerWaitsForTheRequestedVolume(t *testing.T) {
	f := newFixture(t, true)
	f.addSAB()
	release := func(guid, title string) map[string]any {
		m := rel(guid, title, "usenet", 62<<20, 0)
		m["downloadUrl"] = "http://prowlarr/" + guid
		return m
	}
	f.prow.releases = []map[string]any{release("n20", "Fate Stay night 20 (GER)(Tokyopop)(FG-Manga) cbz")}
	v := 21.0
	r := f.request(StatusApproved, metadata.MediaManga, "Fate-stay night", "", &v, "de")

	f.svc.SearchDue(ctx(t))
	r = f.get(r.ID)
	if r.Status != StatusSearching || r.StatusDetail != DetailNoRelease || r.ReleaseTitle != "" || len(f.sab.added) != 0 {
		t.Fatalf("volume 20 only: %+v %v", r, f.sab.added)
	}

	want := "Fate Stay night 21 (GER)(Tokyopop)(FG-Manga) cbz"
	f.prow.releases = append(f.prow.releases, release("n21", want))
	*f.clock = f.clock.Add(RetryDelay(1))
	f.svc.SearchDue(ctx(t))
	if r = f.get(r.ID); r.Status != StatusDownloading || r.ReleaseTitle != want {
		t.Fatalf("volume 21 appeared: %+v", r)
	}
}

func TestWithoutAuthor(t *testing.T) {
	book := bookWanted("Die Tagebücher der Apothekerin", "", "Hyuganatsu", nil)
	for _, c := range []struct {
		q    string
		w    Wanted
		want string
	}{
		{"Die Tagebücher der Apothekerin Hyuganatsu", book, "Die Tagebücher der Apothekerin"},
		{"Natsu Hyuuga - Die Tagebücher der Apothekerin", book, "Die Tagebücher der Apothekerin"},
		{"Apothekerin Hyuuga, Natsu 1", book, "Apothekerin 1"},
		{"Dune Frank Herbert", bookWanted("Dune", "", "Frank Herbert", nil), "Dune"},
		{"NEINhorn Mark-Uwe", bookWanted("Das NEINhorn", "", "Marc-Uwe Kling", nil), "NEINhorn"},
		{"Otomo Akira", Wanted{MediaType: metadata.MediaManga, Title: "Akira", Author: "Katsuhiro Ootomo"}, "Akira"},
		{"King Stephen King", bookWanted("King", "", "Stephen King", nil), "King King"},
		{"Die Tagebücher der Apothekerin", book, ""},
		{"Natsu Hyuuga", book, ""},
		{"Hyuganatsu epub", book, ""},
		{"Dune Frank Herbert", bookWanted("Dune", "", "", nil), ""},
	} {
		if got := withoutAuthor(c.q, c.w); got != c.want {
			t.Errorf("withoutAuthor(%q) = %q, want %q", c.q, got, c.want)
		}
	}
}

func TestCustomQueryFallsBackToOneWithoutTheAuthor(t *testing.T) {
	good := rel("g1", "Frank Herbert - Dune [EPUB]", "torrent", 2<<20, 40)
	other := rel("g2", "Neuromancer epub", "torrent", 2<<20, 40)
	for _, c := range []struct {
		name    string
		query   string
		first   []map[string]any
		queries string
		found   int
	}{
		{"nothing", "Dune Herbert", []map[string]any{}, "Dune Herbert|Dune", 1},
		{"only rejected", "Dune Herbert", []map[string]any{other}, "Dune Herbert|Dune", 2},
		{"acceptable", "Dune Herbert", []map[string]any{good}, "Dune Herbert", 1},
		{"no author word", "Dune Messiah", []map[string]any{}, "Dune Messiah", 0},
		{"only the author", "Frank Herbert", []map[string]any{}, "Frank Herbert", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, true)
			f.prow.byQuery = map[string][]map[string]any{c.query: c.first, "Dune": {good}}
			r := f.request(StatusApproved, metadata.MediaBook, "Dune", "Frank Herbert", nil, "")
			got, err := f.svc.Releases(ctx(t), r, c.query)
			if err != nil || len(got) != c.found {
				t.Fatalf("%d releases, %v", len(got), err)
			}
			if q := strings.Join(f.prow.queries, "|"); q != c.queries {
				t.Fatalf("queries: %s", q)
			}
		})
	}
}
