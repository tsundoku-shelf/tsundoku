package requests

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func ctx(t *testing.T) context.Context { t.Helper(); return t.Context() }

func newClient(t *testing.T, kind Kind, srv *httptest.Server, user, pass, key string) DownloadClient {
	t.Helper()
	c, err := NewClient(ClientConfig{Kind: kind, BaseURL: srv.URL, Username: user, Password: pass, APIKey: key})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func wantCode(t *testing.T, err error, code ErrorCode) {
	t.Helper()
	if err == nil {
		t.Fatalf("want error %s, got none", code)
	}
	if got := CodeOf(err); got != code {
		t.Fatalf("code = %s (%v), want %s", got, err, code)
	}
}

func TestValidateURL(t *testing.T) {
	ok := map[string]string{
		"http://localhost:9696":        "http://localhost:9696",
		" https://x.example/prowlarr/": "https://x.example/prowlarr",
	}
	for in, want := range ok {
		got, err := ValidateURL(in)
		if err != nil || got != want {
			t.Errorf("ValidateURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "localhost:9696", "ftp://x", "http://", "http://u:p@host", "http://h/?a=1", "javascript:alert(1)"} {
		if _, err := ValidateURL(in); err == nil {
			t.Errorf("ValidateURL(%q) should fail", in)
		}
	}
}

func TestPathMapping(t *testing.T) {
	m := PathMapping{Remote: "/downloads/", Local: "/data/dl"}
	for in, want := range map[string]string{
		"/downloads":         "/data/dl",
		"/downloads/books/x": "/data/dl/books/x",
		"/downloadsx/y":      "/downloadsx/y",
		"/other":             "/other",
	} {
		if got := m.Map(in); got != want {
			t.Errorf("Map(%q) = %q, want %q", in, got, want)
		}
	}
	w := PathMapping{Remote: `C:\Downloads`, Local: "/mnt/dl"}
	if got := w.Map(`C:\Downloads\Books\a.cbz`); got != "/mnt/dl/Books/a.cbz" {
		t.Errorf("windows: %q", got)
	}
	if got := (PathMapping{}).Map("/x"); got != "/x" {
		t.Errorf("empty mapping: %q", got)
	}
}

func TestProwlarr(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/system/status":
			io.WriteString(w, `{"appName":"Prowlarr","version":"1.21.2"}`)
		case "/api/v1/search":
			if r.URL.Query().Get("query") != "berserk" || strings.Join(r.URL.Query()["categories"], ",") != "7020,7030" {
				t.Errorf("query: %s", r.URL.RawQuery)
			}
			io.WriteString(w, `[{"guid":"g1","title":"Berserk v01","indexer":"X","indexerId":3,"protocol":"torrent","size":1234,
				"seeders":5,"leechers":1,"downloadUrl":"http://d","magnetUrl":"magnet:?xt=urn:btih:abc","publishDate":"2024-01-02T03:04:05Z",
				"categories":[{"id":7030,"name":"Comics"}]},{"guid":"g2","title":"NZB","protocol":"usenet","categories":[]}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := &Prowlarr{BaseURL: srv.URL, APIKey: "secret"}
	if v, err := p.Test(ctx(t)); err != nil || v != "1.21.2" {
		t.Fatalf("Test = %q, %v", v, err)
	}
	rel, err := p.Search(ctx(t), "berserk", []int{7020, 7030})
	if err != nil || len(rel) != 2 {
		t.Fatalf("Search = %v, %v", rel, err)
	}
	r := rel[0]
	if r.Title != "Berserk v01" || r.Protocol != "torrent" || *r.Seeders != 5 || r.MagnetURL == "" || r.Categories[0] != 7030 || r.PublishDate.Year() != 2024 {
		t.Errorf("release: %+v", r)
	}
	if rel[1].Seeders != nil {
		t.Error("usenet release should have no seeders")
	}

	wantErrTest := func(base, key string, code ErrorCode) {
		t.Helper()
		_, err := (&Prowlarr{BaseURL: base, APIKey: key}).Test(ctx(t))
		wantCode(t, err, code)
	}
	wantErrTest(srv.URL, "wrong", CodeUnauthorized)
	wantErrTest(srv.URL+"/nope", "secret", CodeNotFound)
	closed := httptest.NewServer(nil)
	closed.Close()
	wantErrTest(closed.URL, "secret", CodeUnreachable)

	html := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html>login</html>") }))
	defer html.Close()
	wantErrTest(html.URL, "secret", CodeBadResponse)
}

// qbFake is a minimal qBittorrent WebUI.
type qbFake struct {
	added    url.Values
	paused   string
	removed  url.Values
	loggedIn bool
}

func (f *qbFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	if r.URL.Path == "/api/v2/auth/login" {
		if r.Form.Get("username") == "admin" && r.Form.Get("password") == "pw" {
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "abc", Path: "/"})
			f.loggedIn = true
			io.WriteString(w, "Ok.")
		} else {
			io.WriteString(w, "Fails.")
		}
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
		f.added = r.Form
		io.WriteString(w, "Ok.")
	case "/api/v2/torrents/info":
		if r.URL.Query().Get("category") != "tsundoku" {
			io.WriteString(w, "[]")
			return
		}
		io.WriteString(w, `[{"hash":"aaaa","name":"Berserk","progress":0.5,"state":"downloading","save_path":"/downloads/tsundoku","size":1000,"category":"tsundoku"},
			{"hash":"bbbb","name":"Done","progress":1,"state":"stalledUP","save_path":"/downloads/tsundoku","size":2000,"category":"tsundoku"}]`)
	case "/api/v2/torrents/pause":
		http.NotFound(w, r) // qBittorrent 5
	case "/api/v2/torrents/stop":
		f.paused = r.Form.Get("hashes")
	case "/api/v2/torrents/delete":
		f.removed = r.Form
	default:
		http.NotFound(w, r)
	}
}

func TestQBittorrent(t *testing.T) {
	f := &qbFake{}
	srv := httptest.NewServer(f)
	defer srv.Close()

	v, err := newClient(t, QBittorrent, srv, "admin", "pw", "").Test(ctx(t))
	if err != nil || v != "4.6.5" {
		t.Fatalf("Test = %q, %v", v, err)
	}
	_, err = newClient(t, QBittorrent, srv, "admin", "bad", "").Test(ctx(t))
	wantCode(t, err, CodeUnauthorized)

	c := newClient(t, QBittorrent, srv, "admin", "pw", "")
	id, err := c.Add(ctx(t), AddRequest{URL: "magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567&dn=x", Category: "tsundoku"})
	if err != nil || id != "0123456789abcdef0123456789abcdef01234567" {
		t.Fatalf("Add = %q, %v", id, err)
	}
	if f.added.Get("category") != "tsundoku" || !strings.HasPrefix(f.added.Get("urls"), "magnet:") {
		t.Errorf("added: %v", f.added)
	}
	items, err := c.List(ctx(t), "tsundoku")
	if err != nil || len(items) != 2 {
		t.Fatalf("List = %v, %v", items, err)
	}
	if items[0].State != StateDownloading || items[0].Progress != 0.5 || items[0].SavePath != "/downloads/tsundoku" || items[0].Size != 1000 {
		t.Errorf("item 0: %+v", items[0])
	}
	if items[1].State != StateSeeding {
		t.Errorf("item 1: %+v", items[1])
	}
	if err := c.Pause(ctx(t), "aaaa"); err != nil || f.paused != "aaaa" {
		t.Errorf("Pause: %v, %q", err, f.paused)
	}
	if err := c.Remove(ctx(t), "aaaa", true); err != nil || f.removed.Get("deleteFiles") != "true" {
		t.Errorf("Remove: %v, %v", err, f.removed)
	}

	// An expired session is renewed by logging in again.
	f2 := &qbFake{}
	srv2 := httptest.NewServer(f2)
	defer srv2.Close()
	c2 := newClient(t, QBittorrent, srv2, "admin", "pw", "")
	if _, err := c2.List(ctx(t), "tsundoku"); err != nil || !f2.loggedIn {
		t.Errorf("List without session: %v (logged in %v)", err, f2.loggedIn)
	}
}

func TestMagnetHash(t *testing.T) {
	if got := magnetHash("magnet:?xt=urn:btih:MFRGGZDFMZTWQ2LKNNWG23TPOBYXE43U"); got != "6162636465666768696a6b6c6d6e6f7071727374" {
		t.Errorf("base32 magnet: %q", got)
	}
	if magnetHash("http://x/y.torrent") != "" {
		t.Error("not a magnet")
	}
}

func TestTransmission(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "u" || p != "p" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-Transmission-Session-Id") != "sess" {
			w.Header().Set("X-Transmission-Session-Id", "sess")
			http.Error(w, "409: Conflict", http.StatusConflict)
			return
		}
		var req struct {
			Method    string         `json:"method"`
			Arguments map[string]any `json:"arguments"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		calls = append(calls, req.Method)
		switch req.Method {
		case "session-get":
			io.WriteString(w, `{"result":"success","arguments":{"version":"4.0.5 (abc)"}}`)
		case "torrent-add":
			if req.Arguments["filename"] != "magnet:?xt=urn:btih:abc" {
				t.Errorf("args: %v", req.Arguments)
			}
			io.WriteString(w, `{"result":"success","arguments":{"torrent-added":{"hashString":"h1","name":"x"}}}`)
		case "torrent-get":
			io.WriteString(w, `{"result":"success","arguments":{"torrents":[
				{"hashString":"h1","name":"A","percentDone":1,"status":6,"downloadDir":"/dl","totalSize":10,"error":0,"labels":["tsundoku"]},
				{"hashString":"h2","name":"B","percentDone":0.2,"status":4,"downloadDir":"/dl","totalSize":10,"error":0,"labels":[]}]}}`)
		default:
			io.WriteString(w, `{"result":"success","arguments":{}}`)
		}
	}))
	defer srv.Close()

	c := newClient(t, Transmission, srv, "u", "p", "")
	v, err := c.Test(ctx(t))
	if err != nil || !strings.HasPrefix(v, "4.0.5") {
		t.Fatalf("Test = %q, %v", v, err)
	}
	id, err := c.Add(ctx(t), AddRequest{URL: "magnet:?xt=urn:btih:abc", Category: "tsundoku"})
	if err != nil || id != "h1" {
		t.Fatalf("Add = %q, %v", id, err)
	}
	items, err := c.List(ctx(t), "tsundoku")
	if err != nil || len(items) != 1 || items[0].State != StateSeeding || items[0].SavePath != "/dl" {
		t.Fatalf("List = %+v, %v", items, err)
	}
	if err := c.Remove(ctx(t), "h1", true); err != nil {
		t.Error(err)
	}
	_, err = newClient(t, Transmission, srv, "u", "wrong", "").Test(ctx(t))
	wantCode(t, err, CodeUnauthorized)
}

func TestDeluge(t *testing.T) {
	connected := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Method string `json:"method"`
			Params []any  `json:"params"`
			ID     int    `json:"id"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		reply := func(result string) { io.WriteString(w, `{"id":`+itoa(req.ID)+`,"result":`+result+`,"error":null}`) }
		switch req.Method {
		case "auth.login":
			if req.Params[0] == "deluge" {
				http.SetCookie(w, &http.Cookie{Name: "_session_id", Value: "s", Path: "/"})
				reply("true")
			} else {
				reply("false")
			}
		case "web.connected":
			reply(map[bool]string{true: "true", false: "false"}[connected])
		case "web.get_hosts":
			reply(`[["hostid","127.0.0.1",58846,"Online"]]`)
		case "web.connect":
			connected = true
			reply("null")
		case "daemon.info":
			reply(`"2.1.1"`)
		default:
			reply("null")
		}
	}))
	defer srv.Close()
	v, err := newClient(t, Deluge, srv, "", "deluge", "").Test(ctx(t))
	if err != nil || v != "2.1.1" || !connected {
		t.Fatalf("Test = %q, %v (connected %v)", v, err, connected)
	}
	_, err = newClient(t, Deluge, srv, "", "bad", "").Test(ctx(t))
	wantCode(t, err, CodeUnauthorized)
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestSABnzbd(t *testing.T) {
	var added url.Values
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api" || q.Get("output") != "json" {
			http.NotFound(w, r)
			return
		}
		mode := q.Get("mode")
		if mode != "version" && q.Get("apikey") != "key" {
			io.WriteString(w, `{"status":false,"error":"API Key Incorrect"}`)
			return
		}
		switch mode {
		case "version":
			io.WriteString(w, `{"version":"4.3.2"}`)
		case "addurl":
			added = q
			io.WriteString(w, `{"status":true,"nzo_ids":["SABnzbd_nzo_1"]}`)
		case "queue":
			if q.Get("name") == "delete" {
				deleted = append(deleted, "queue:"+q.Get("value"))
				io.WriteString(w, `{"status":true}`)
				return
			}
			io.WriteString(w, `{"queue":{"slots":[{"nzo_id":"SABnzbd_nzo_1","filename":"Berserk","percentage":"42","status":"Downloading","mb":"10.0","cat":"tsundoku"},
				{"nzo_id":"SABnzbd_nzo_x","filename":"Other","percentage":"1","status":"Paused","mb":"1","cat":"movies"}]}}`)
		case "history":
			io.WriteString(w, `{"history":{"slots":[{"nzo_id":"SABnzbd_nzo_2","name":"Done","storage":"/complete/Done","bytes":2048,"status":"Completed","category":"tsundoku"},
				{"nzo_id":"SABnzbd_nzo_3","name":"Bad","storage":"","bytes":1,"status":"Failed","category":"tsundoku"}]}}`)
		default:
			io.WriteString(w, `{"status":true}`)
		}
	}))
	defer srv.Close()

	c := newClient(t, SABnzbd, srv, "", "", "key")
	v, err := c.Test(ctx(t))
	if err != nil || v != "4.3.2" {
		t.Fatalf("Test = %q, %v", v, err)
	}
	_, err = newClient(t, SABnzbd, srv, "", "", "nope").Test(ctx(t))
	wantCode(t, err, CodeUnauthorized)

	id, err := c.Add(ctx(t), AddRequest{URL: "http://idx/getnzb/1", Title: "Berserk v01", Category: "tsundoku"})
	if err != nil || id != "SABnzbd_nzo_1" {
		t.Fatalf("Add = %q, %v", id, err)
	}
	if added.Get("name") != "http://idx/getnzb/1" || added.Get("cat") != "tsundoku" || added.Get("nzbname") != "Berserk v01" {
		t.Errorf("added: %v", added)
	}
	items, err := c.List(ctx(t), "tsundoku")
	if err != nil || len(items) != 3 {
		t.Fatalf("List = %+v, %v", items, err)
	}
	if items[0].State != StateDownloading || items[0].Progress != 0.42 {
		t.Errorf("queue item: %+v", items[0])
	}
	if items[1].State != StateCompleted || items[1].SavePath != "/complete/Done" || items[2].State != StateError {
		t.Errorf("history items: %+v %+v", items[1], items[2])
	}
	if err := c.Remove(ctx(t), "SABnzbd_nzo_1", false); err != nil || len(deleted) != 1 {
		t.Errorf("Remove: %v %v", err, deleted)
	}
}

func TestNZBGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "nzbget" || p != "pw" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		var req struct {
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "version":
			io.WriteString(w, `{"version":"1.1","result":"21.1"}`)
		case "append":
			io.WriteString(w, `{"result":7}`)
		case "listgroups":
			io.WriteString(w, `{"result":[{"NZBID":7,"NZBName":"A","Status":"DOWNLOADING","Category":"tsundoku","DestDir":"/d","FileSizeMB":100,"RemainingSizeMB":50}]}`)
		case "history":
			io.WriteString(w, `{"result":[{"NZBID":6,"Name":"B","Status":"SUCCESS/ALL","Category":"tsundoku","DestDir":"/d/B","FileSizeMB":10}]}`)
		default:
			io.WriteString(w, `{"result":true}`)
		}
	}))
	defer srv.Close()
	c := newClient(t, NZBGet, srv, "nzbget", "pw", "")
	if v, err := c.Test(ctx(t)); err != nil || v != "21.1" {
		t.Fatalf("Test = %q, %v", v, err)
	}
	_, err := newClient(t, NZBGet, srv, "nzbget", "bad", "").Test(ctx(t))
	wantCode(t, err, CodeUnauthorized)
	if id, err := c.Add(ctx(t), AddRequest{URL: "http://x/nzb", Title: "T", Category: "tsundoku"}); err != nil || id != "7" {
		t.Errorf("Add = %q, %v", id, err)
	}
	items, err := c.List(ctx(t), "tsundoku")
	if err != nil || len(items) != 2 || items[0].Progress != 0.5 || items[1].State != StateCompleted {
		t.Errorf("List = %+v, %v", items, err)
	}
	if err := c.Pause(ctx(t), "7"); err != nil {
		t.Error(err)
	}
}

func TestTestErrors(t *testing.T) {
	closed := httptest.NewServer(nil)
	closed.Close()
	for _, k := range Kinds {
		c, _ := NewClient(ClientConfig{Kind: k, BaseURL: closed.URL, APIKey: "k"})
		_, err := c.Test(ctx(t))
		wantCode(t, err, CodeUnreachable)
	}
	// HTML where an API is expected: wrong URL.
	html := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html>hello</html>") }))
	defer html.Close()
	for _, k := range []Kind{SABnzbd, NZBGet, Deluge} {
		c, _ := NewClient(ClientConfig{Kind: k, BaseURL: html.URL, APIKey: "k"})
		_, err := c.Test(ctx(t))
		wantCode(t, err, CodeBadResponse)
	}
	for _, k := range []Kind{QBittorrent, Transmission} {
		c, _ := NewClient(ClientConfig{Kind: k, BaseURL: html.URL})
		if _, err := c.Test(ctx(t)); err == nil {
			t.Errorf("%s: wrong URL should fail", k)
		}
	}
}

func TestKinds(t *testing.T) {
	for k, p := range map[Kind]Protocol{QBittorrent: Torrent, Transmission: Torrent, Deluge: Torrent, SABnzbd: Usenet, NZBGet: Usenet} {
		if k.Protocol() != p || !k.Valid() {
			t.Errorf("%s: %s", k, k.Protocol())
		}
	}
	if Kind("x").Valid() {
		t.Error("x is not a kind")
	}
}

func TestProwlarrCategories(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v1/indexer/categories" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `[{"id":2000,"name":"Movies","subCategories":[{"id":2010,"name":"Movies/Foreign"}]},
			{"id":3000,"name":"Audio","subCategories":[{"id":3030,"name":"Audio/Audiobook"}]},
			{"id":7000,"name":"Books","subCategories":[{"id":7010,"name":"Books/Mags"},{"id":7020,"name":"Books/EBook"},{"id":7030,"name":"Books/Comics"}]},
			{"id":100001,"name":"Custom Books","subCategories":null}]`)
	}))
	defer srv.Close()
	cs, err := (&Prowlarr{BaseURL: srv.URL, APIKey: "secret"}).Categories(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 3 || cs[0].ID != 3000 || cs[1].ID != 7000 || cs[2].ID != 100001 {
		t.Fatalf("groups: %+v", cs)
	}
	if len(cs[1].Children) != 3 || cs[1].Children[1].ID != 7020 || cs[1].Children[1].Name != "Books/EBook" {
		t.Errorf("children: %+v", cs[1].Children)
	}
	if cs[2].Children == nil {
		t.Error("children must be an empty list, not null")
	}
	_, err = (&Prowlarr{BaseURL: srv.URL, APIKey: "wrong"}).Categories(ctx(t))
	wantCode(t, err, CodeUnauthorized)
	if len(DefaultCategoryTree()) == 0 {
		t.Error("no default tree")
	}
}
