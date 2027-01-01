package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// searchProwlarr answers every search with the same two releases.
func searchProwlarr(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "pkey" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		io.WriteString(w, strings.ReplaceAll(`[
		 {"guid":"g-epub","title":"Dune - Frank Herbert [EPUB]","indexer":"Books","indexerId":1,"protocol":"torrent","size":2097152,"seeders":30,"leechers":2,
		  "magnetUrl":"magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","publishDate":"2026-05-01T00:00:00Z","categories":[{"id":7020}]},
		 {"guid":"g-pdf","title":"Dune - Frank Herbert pdf","indexer":"Books","indexerId":1,"protocol":"torrent","size":9437184,"seeders":3,
		  "downloadUrl":"HOST/1/download?apikey=k","publishDate":"2020-05-01T00:00:00Z","categories":[{"id":7020}]},
		 {"guid":"g-bad","title":"Something else","indexer":"Books","indexerId":1,"protocol":"torrent","size":1000000,"seeders":3,"categories":[]}]`, "HOST", "http://"+r.Host))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fakeQB is a qBittorrent that keeps what it is told.
type fakeQB struct {
	mu    sync.Mutex
	added []string
	calls []string
	// deleted is "hash deleteFiles" for every removal.
	deleted []string
	state   string
	prog    float64
}

func (f *fakeQB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r.ParseForm()
	if r.URL.Path == "/api/v2/auth/login" {
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "abc", Path: "/"})
		io.WriteString(w, "Ok.")
		return
	}
	switch r.URL.Path {
	case "/api/v2/torrents/add":
		f.added = append(f.added, r.Form.Get("urls"))
		io.WriteString(w, "Ok.")
	case "/api/v2/torrents/info":
		json.NewEncoder(w).Encode([]map[string]any{{"hash": strings.Repeat("a", 40), "name": "Dune - Frank Herbert pdf",
			"progress": f.prog, "state": f.state, "save_path": "/downloads/tsundoku", "size": 2097152, "category": "tsundoku", "dlspeed": 1048576, "eta": 90}})
	case "/api/v2/torrents/delete":
		f.deleted = append(f.deleted, r.Form.Get("hashes")+" "+r.Form.Get("deleteFiles"))
	default:
		f.calls = append(f.calls, strings.TrimPrefix(r.URL.Path, "/api/v2/torrents/"))
	}
}

func (f *fakeQB) set(state string, prog float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state, f.prog = state, prog
}

type reqDL struct {
	ID         int64   `json:"id"`
	Status     string  `json:"status"`
	Detail     string  `json:"status_detail"`
	CanPick    bool    `json:"can_pick"`
	CanControl bool    `json:"can_control"`
	CanRemove  bool    `json:"can_remove"`
	NextSearch *string `json:"next_search_at"`
	Attempts   int     `json:"search_attempts"`
	Download   *struct {
		State    string  `json:"state"`
		Progress float64 `json:"progress"`
		ETA      int64   `json:"eta"`
		Speed    *int64  `json:"speed"`
		Client   string  `json:"client"`
		Release  string  `json:"release"`
		Protocol string  `json:"protocol"`
	} `json:"download"`
}

func TestDownloadEndpointsPermissions(t *testing.T) {
	ts, admin, librarian, _, reader := metadataFixture(t)
	anon := ts.client()
	owned := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", dune, http.StatusCreated))
	id := itoa(owned.Request.ID)
	for _, e := range []struct{ method, path, body string }{
		{"GET", "/api/v1/requests/downloads/status", ""},
		{"GET", "/api/v1/requests/" + id + "/releases", ""},
		{"POST", "/api/v1/requests/" + id + "/grab", `{"guid":"x"}`},
		{"POST", "/api/v1/requests/" + id + "/search", ""},
		{"POST", "/api/v1/requests/" + id + "/pause", ""},
		{"POST", "/api/v1/requests/" + id + "/resume", ""},
		{"POST", "/api/v1/requests/" + id + "/remove", ""},
		{"POST", "/api/v1/requests/" + id + "/import", ""},
	} {
		anon.mustDo(e.method, e.path, e.body, http.StatusUnauthorized)
		reader.mustDo(e.method, e.path, e.body, http.StatusForbidden) // even for their own request
		// Staff get past the role check; the answers below depend on the state.
		for _, c := range []*client{librarian, admin} {
			if rec := c.do(e.method, e.path, e.body); rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
				t.Errorf("%s %s as staff: %d", e.method, e.path, rec.Code)
			}
		}
	}
	librarian.mustDo("GET", "/api/v1/requests/9999/releases", "", http.StatusNotFound)
}

func TestDownloadFlowThroughAPI(t *testing.T) {
	ts, admin, librarian, _, reader := metadataFixture(t)
	prow := searchProwlarr(t)
	qb := &fakeQB{state: "downloading", prog: 0.25}
	qbSrv := httptest.NewServer(qb)
	t.Cleanup(qbSrv.Close)

	// Nothing set up: the request waits and says why; the search endpoint answers 503.
	made := decodeJSON[createResp](t, librarian.mustDo("POST", "/api/v1/requests", dune, http.StatusCreated))
	rid := itoa(made.Request.ID)
	ts.dl.SearchDue(t.Context())
	if r := decodeJSON[reqDL](t, librarian.mustDo("POST", "/api/v1/requests/"+rid+"/search", "", http.StatusOK)); r.Status != "approved" {
		t.Fatalf("search again: %+v", r)
	}
	ts.dl.SearchDue(t.Context())
	got := decodeJSON[reqDL](t, librarian.mustDo("GET", "/api/v1/requests/"+rid+"/releases", "", http.StatusServiceUnavailable))
	_ = got
	l := decodeJSON[struct{ Items []reqDL }](t, librarian.mustDo("GET", "/api/v1/requests?filter=open", "", http.StatusOK))
	if len(l.Items) != 1 || l.Items[0].Status != "searching" || l.Items[0].Detail != "Prowlarr is not configured" || l.Items[0].NextSearch == nil || !l.Items[0].CanPick {
		t.Fatalf("waiting: %+v", l.Items)
	}

	admin.mustDo("PUT", "/api/v1/requests/prowlarr", `{"base_url":"`+prow.URL+`","api_key":"pkey","enabled":true}`, http.StatusOK)
	admin.mustDo("POST", "/api/v1/requests/download-clients",
		`{"name":"qB","kind":"qbittorrent","base_url":"`+qbSrv.URL+`","username":"u","password":"p","category":"tsundoku","enabled":true,"priority":1}`, http.StatusCreated)

	// Interactive search: scored, with the recommendation first.
	var rels struct {
		Items []struct {
			GUID        string  `json:"guid"`
			Format      string  `json:"format"`
			Score       float64 `json:"score"`
			Rejected    string  `json:"rejected"`
			Recommended bool    `json:"recommended"`
			Breakdown   []struct {
				Name string `json:"name"`
			} `json:"breakdown"`
		} `json:"items"`
	}
	if err := json.Unmarshal(librarian.mustDo("GET", "/api/v1/requests/"+rid+"/releases", "", http.StatusOK).Body.Bytes(), &rels); err != nil {
		t.Fatal(err)
	}
	if len(rels.Items) != 3 || rels.Items[0].GUID != "g-epub" || !rels.Items[0].Recommended || rels.Items[0].Format != "epub" || len(rels.Items[0].Breakdown) == 0 ||
		rels.Items[1].GUID != "g-pdf" || rels.Items[1].Recommended || rels.Items[2].Rejected == "" {
		t.Fatalf("releases: %+v", rels)
	}

	// Picking a release the search did not find, or an address elsewhere, is refused.
	librarian.mustDo("POST", "/api/v1/requests/"+rid+"/grab", `{"guid":"nope"}`, http.StatusNotFound)
	librarian.mustDo("POST", "/api/v1/requests/"+rid+"/grab", `{"download_url":"http://evil.example/x","protocol":"torrent"}`, http.StatusBadRequest)
	librarian.mustDo("POST", "/api/v1/requests/"+rid+"/grab", `{}`, http.StatusBadRequest)
	grabbed := decodeJSON[reqDL](t, librarian.mustDo("POST", "/api/v1/requests/"+rid+"/grab", `{"guid":"g-pdf"}`, http.StatusOK))
	if grabbed.Status != "downloading" || grabbed.Download == nil || grabbed.Download.Client != "qB" || grabbed.Download.Release != "Dune - Frank Herbert pdf" ||
		!grabbed.CanControl || grabbed.CanPick {
		t.Fatalf("grab: %+v", grabbed)
	}
	if len(qb.added) != 1 || qb.added[0] != prow.URL+"/1/download?apikey=k" {
		t.Fatalf("client got %v", qb.added)
	}
	librarian.mustDo("POST", "/api/v1/requests/"+rid+"/grab", `{"guid":"g-epub"}`, http.StatusConflict)

	// Poll: staff see client and speed, the owner sees progress only.
	ts.dl.Poll(t.Context())
	staff := decodeJSON[struct{ Items []reqDL }](t, librarian.mustDo("GET", "/api/v1/requests?filter=open", "", http.StatusOK)).Items[0]
	if staff.Download == nil || staff.Download.Progress != 0.25 || staff.Download.Speed == nil || *staff.Download.Speed != 1048576 || staff.Download.ETA != 90 {
		t.Fatalf("staff view: %+v", staff.Download)
	}

	owned := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", `{"media_type":"book","title":"Emma"}`, http.StatusCreated))
	librarian.mustDo("POST", "/api/v1/requests/"+itoa(owned.Request.ID)+"/approve", "", http.StatusOK)
	if _, err := ts.db.Exec(`UPDATE requests SET status = 'downloading', release_title = 'Secret Release', client_id = 1, client_item_id = 'x',
		download_progress = 0.4, download_speed = 99, download_eta = 5, download_state = 'downloading', status_detail = 'qB: download client is not reachable' WHERE id = ?`, owned.Request.ID); err != nil {
		t.Fatal(err)
	}
	mine := decodeJSON[struct{ Items []reqDL }](t, reader.mustDo("GET", "/api/v1/requests?filter=open", "", http.StatusOK)).Items
	if len(mine) != 1 || mine[0].Download == nil || mine[0].Download.Progress != 0.4 || mine[0].Download.Speed != nil || mine[0].Download.Client != "" ||
		mine[0].Download.Release != "" || mine[0].CanControl || mine[0].CanPick || mine[0].Detail != "download client is not reachable" {
		t.Fatalf("reader view: %+v %+v", mine, mine[0].Download)
	}
	ts.db.Exec(`UPDATE requests SET status = 'cancelled' WHERE id = ?`, owned.Request.ID)

	// Pause, resume, then done.
	librarian.mustDo("POST", "/api/v1/requests/"+rid+"/pause", "", http.StatusOK)
	if p := decodeJSON[reqDL](t, librarian.mustDo("POST", "/api/v1/requests/"+rid+"/resume", "", http.StatusOK)); p.Download.State != "downloading" {
		t.Fatalf("resume: %+v", p)
	}
	if len(qb.calls) != 2 {
		t.Fatalf("client calls: %v", qb.calls)
	}
	qb.set("stalledUP", 1)
	ts.dl.Poll(t.Context())
	done := decodeJSON[struct{ Items []reqDL }](t, librarian.mustDo("GET", "/api/v1/requests?filter=open", "", http.StatusOK)).Items[0]
	if done.Status != "importing" || !done.CanRemove || done.CanControl {
		t.Fatalf("done: %+v", done)
	}
	librarian.mustDo("POST", "/api/v1/requests/"+rid+"/pause", "", http.StatusConflict)

	// The status of the clients.
	var st struct {
		Clients []struct {
			Name      string `json:"name"`
			Kind      string `json:"kind"`
			Reachable bool   `json:"reachable"`
			Active    int    `json:"active"`
			Speed     int64  `json:"speed"`
		} `json:"clients"`
		Active int   `json:"active"`
		Speed  int64 `json:"speed"`
	}
	qb.set("downloading", 0.5)
	if err := json.Unmarshal(librarian.mustDo("GET", "/api/v1/requests/downloads/status", "", http.StatusOK).Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Clients) != 1 || !st.Clients[0].Reachable || st.Clients[0].Kind != "qbittorrent" || st.Clients[0].Active != 1 || st.Speed != 1048576 {
		t.Fatalf("status: %+v", st)
	}

	// Remove: back to the search, or cancelled.
	back := decodeJSON[reqDL](t, librarian.mustDo("POST", "/api/v1/requests/"+rid+"/remove", `{"delete_files":true}`, http.StatusOK))
	if back.Status != "approved" || back.Download != nil {
		t.Fatalf("remove: %+v", back)
	}
	librarian.mustDo("POST", "/api/v1/requests/"+rid+"/remove", "", http.StatusConflict)
	librarian.mustDo("POST", "/api/v1/requests/"+rid+"/remove", `{"bogus":1}`, http.StatusBadRequest)
}

func TestCustomReleaseSearch(t *testing.T) {
	_, admin, librarian, _, reader := metadataFixture(t)
	var mu sync.Mutex
	var queries []string
	prow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.Query().Get("query"))
		mu.Unlock()
		io.WriteString(w, `[{"guid":"g-1","title":"Dune - Frank Herbert [EPUB]","indexer":"Books","protocol":"torrent","size":2097152,"seeders":30,"magnetUrl":"magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","categories":[{"id":7020}]}]`)
	}))
	t.Cleanup(prow.Close)
	admin.mustDo("PUT", "/api/v1/requests/prowlarr", `{"base_url":"`+prow.URL+`","api_key":"pkey","enabled":true}`, http.StatusOK)
	made := decodeJSON[createResp](t, librarian.mustDo("POST", "/api/v1/requests", dune, http.StatusCreated))
	rid := itoa(made.Request.ID)

	reader.mustDo("GET", "/api/v1/requests/"+rid+"/releases?q=x", "", http.StatusForbidden)
	librarian.mustDo("GET", "/api/v1/requests/"+rid+"/releases?q="+strings.Repeat("a", 201), "", http.StatusBadRequest)

	var out struct {
		Items []struct{ GUID string } `json:"items"`
		Query string                  `json:"query"`
	}
	if err := json.Unmarshal(librarian.mustDo("GET", "/api/v1/requests/"+rid+"/releases?q=%20dune%20frank%20%20", "", http.StatusOK).Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 1 || queries[0] != "dune frank" || len(out.Items) != 1 || out.Query == "" {
		t.Fatalf("queries %q, out %+v", queries, out)
	}
}

func TestReaderCancelsOwnDownload(t *testing.T) {
	_, admin, librarian, _, reader := metadataFixture(t)
	qb := &fakeQB{state: "downloading", prog: 0.25}
	qbSrv := httptest.NewServer(qb)
	t.Cleanup(qbSrv.Close)
	admin.mustDo("PUT", "/api/v1/requests/prowlarr", `{"base_url":"`+searchProwlarr(t).URL+`","api_key":"pkey","enabled":true}`, http.StatusOK)
	admin.mustDo("POST", "/api/v1/requests/download-clients",
		`{"name":"qB","kind":"qbittorrent","base_url":"`+qbSrv.URL+`","username":"u","password":"p","category":"tsundoku","enabled":true,"priority":1}`, http.StatusCreated)
	made := decodeJSON[createResp](t, reader.mustDo("POST", "/api/v1/requests", dune, http.StatusCreated))
	id := itoa(made.Request.ID)
	librarian.mustDo("POST", "/api/v1/requests/"+id+"/approve", "", http.StatusOK)
	librarian.mustDo("POST", "/api/v1/requests/"+id+"/grab", `{"guid":"g-epub"}`, http.StatusOK)
	got := decodeJSON[reqDL](t, reader.mustDo("POST", "/api/v1/requests/"+id+"/cancel", "", http.StatusOK))
	if got.Status != "cancelled" || got.Download != nil {
		t.Fatalf("cancel: %+v", got)
	}
	if want := strings.Repeat("a", 40) + " true"; len(qb.deleted) != 1 || qb.deleted[0] != want {
		t.Fatalf("client removals: %v", qb.deleted)
	}
}
