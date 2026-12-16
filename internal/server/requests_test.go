package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeProwlarr(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "prowlarr-key" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `{"version":"1.2.3"}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRequestsSettingsAdminOnly(t *testing.T) {
	_, admin, librarian, _, reader := metadataFixture(t)
	anon := admin.ts.client()
	for _, e := range []struct{ method, path, body string }{
		{"GET", "/api/v1/requests/prowlarr", ""},
		{"PUT", "/api/v1/requests/prowlarr", `{"base_url":"http://x","api_key":"k"}`},
		{"DELETE", "/api/v1/requests/prowlarr", ""},
		{"POST", "/api/v1/requests/prowlarr/test", `{"base_url":"http://x","api_key":"k"}`},
		{"POST", "/api/v1/requests/prowlarr/categories", `{}`},
		{"GET", "/api/v1/requests/settings", ""},
		{"PUT", "/api/v1/requests/settings", `{"preferred_protocol":"torrent"}`},
		{"GET", "/api/v1/requests/download-clients", ""},
		{"POST", "/api/v1/requests/download-clients", `{"name":"a","kind":"qbittorrent","base_url":"http://x"}`},
		{"POST", "/api/v1/requests/download-clients/test", `{"kind":"qbittorrent","base_url":"http://x"}`},
		{"PUT", "/api/v1/requests/download-clients/1", `{"name":"a","kind":"qbittorrent","base_url":"http://x"}`},
		{"DELETE", "/api/v1/requests/download-clients/1", ""},
		{"POST", "/api/v1/requests/download-clients/1/test", ""},
	} {
		if rec := anon.do(e.method, e.path, e.body); rec.Code != http.StatusUnauthorized {
			t.Errorf("anonymous %s %s: %d", e.method, e.path, rec.Code)
		}
		for name, c := range map[string]*client{"librarian": librarian, "reader": reader} {
			if rec := c.do(e.method, e.path, e.body); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s %s: %d, want 403", name, e.method, e.path, rec.Code)
			}
		}
	}
}

func TestProwlarrSettings(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	srv := fakeProwlarr(t)

	var p struct {
		Configured bool   `json:"configured"`
		BaseURL    string `json:"base_url"`
		HasAPIKey  bool   `json:"has_api_key"`
		Enabled    bool   `json:"enabled"`
		Categories struct{ Book, Manga, Comic []int }
	}
	get := func() {
		p = struct {
			Configured bool   `json:"configured"`
			BaseURL    string `json:"base_url"`
			HasAPIKey  bool   `json:"has_api_key"`
			Enabled    bool   `json:"enabled"`
			Categories struct{ Book, Manga, Comic []int }
		}{}
		rec := admin.mustDo("GET", "/api/v1/requests/prowlarr", "", http.StatusOK)
		if strings.Contains(rec.Body.String(), "prowlarr-key") {
			t.Fatal("the API key must never be returned")
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
	}
	get()
	if p.Configured || len(p.Categories.Book) != 1 || p.Categories.Book[0] != 7020 || p.Categories.Comic[0] != 7030 {
		t.Fatalf("defaults: %+v", p)
	}

	admin.mustDo("PUT", "/api/v1/requests/prowlarr", `{"base_url":"http://x"}`, http.StatusBadRequest)               // key missing
	admin.mustDo("PUT", "/api/v1/requests/prowlarr", `{"base_url":"nonsense","api_key":"k"}`, http.StatusBadRequest) // bad URL
	admin.mustDo("PUT", "/api/v1/requests/prowlarr", `{"base_url":"`+srv.URL+`/","api_key":"prowlarr-key","categories":{"book":[7020,7000],"manga":[],"comic":[7030]}}`, http.StatusOK)
	get()
	if !p.Configured || !p.HasAPIKey || p.BaseURL != srv.URL || len(p.Categories.Book) != 2 || len(p.Categories.Manga) != 0 {
		t.Fatalf("saved: %+v", p)
	}
	// The key is sealed in the database.
	var raw []byte
	if err := ts.db.QueryRow(`SELECT api_key FROM indexers`).Scan(&raw); err != nil || strings.Contains(string(raw), "prowlarr-key") || len(raw) == 0 {
		t.Fatalf("stored key: %q, %v", raw, err)
	}

	// Without a key in the body the stored one is kept and used for testing.
	admin.mustDo("PUT", "/api/v1/requests/prowlarr", `{"base_url":"`+srv.URL+`","enabled":false}`, http.StatusOK)
	get()
	if p.Enabled || !p.HasAPIKey || len(p.Categories.Book) != 2 {
		t.Fatalf("kept: %+v", p)
	}
	var res struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
		Code    string `json:"code"`
	}
	rec := admin.mustDo("POST", "/api/v1/requests/prowlarr/test", `{"base_url":"`+srv.URL+`"}`, http.StatusOK)
	json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.OK || res.Version != "1.2.3" {
		t.Fatalf("test with stored key: %s", rec.Body)
	}
	rec = admin.mustDo("POST", "/api/v1/requests/prowlarr/test", `{"base_url":"`+srv.URL+`","api_key":"wrong"}`, http.StatusOK)
	res.Code = ""
	json.Unmarshal(rec.Body.Bytes(), &res)
	if res.OK || res.Code != "unauthorized" {
		t.Fatalf("test with wrong key: %s", rec.Body)
	}

	admin.mustDo("DELETE", "/api/v1/requests/prowlarr", "", http.StatusNoContent)
	get()
	if p.Configured {
		t.Fatal("still configured after delete")
	}
}

func TestDownloadClientSettings(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	sab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("mode") != "version" && q.Get("apikey") != "sab-key" {
			io.WriteString(w, `{"status":false,"error":"API Key Incorrect"}`)
			return
		}
		io.WriteString(w, `{"version":"4.3.2","queue":{"slots":[]}}`)
	}))
	defer sab.Close()

	type view struct {
		ID         int64  `json:"id"`
		Kind       string `json:"kind"`
		Protocol   string `json:"protocol"`
		Username   string `json:"username"`
		HasPass    bool   `json:"has_password"`
		HasAPIKey  bool   `json:"has_api_key"`
		Enabled    bool   `json:"enabled"`
		RemotePath string `json:"remote_path"`
		LocalPath  string `json:"local_path"`
	}
	list := func() []view {
		rec := admin.mustDo("GET", "/api/v1/requests/download-clients", "", http.StatusOK)
		for _, s := range []string{"sab-key", "hunter2"} {
			if strings.Contains(rec.Body.String(), s) {
				t.Fatalf("secret %q in the list: %s", s, rec.Body)
			}
		}
		var v []view
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if len(list()) != 0 {
		t.Fatal("expected an empty list")
	}

	admin.mustDo("POST", "/api/v1/requests/download-clients", `{"name":"SAB","kind":"sabnzbd","base_url":"`+sab.URL+`"}`, http.StatusBadRequest) // key missing
	admin.mustDo("POST", "/api/v1/requests/download-clients", `{"name":"x","kind":"emule","base_url":"http://x"}`, http.StatusBadRequest)
	admin.mustDo("POST", "/api/v1/requests/download-clients", `{"name":"x","kind":"qbittorrent","base_url":"http://x","remote_path":"/a"}`, http.StatusBadRequest) // half a mapping
	admin.mustDo("POST", "/api/v1/requests/download-clients", `{"name":"SAB","kind":"sabnzbd","base_url":"`+sab.URL+`","api_key":"sab-key","category":"tsundoku"}`, http.StatusCreated)
	admin.mustDo("POST", "/api/v1/requests/download-clients", `{"name":"qB","kind":"qbittorrent","base_url":"http://127.0.0.1:1","username":"admin","password":"hunter2","priority":5,"remote_path":"/downloads","local_path":"/data/dl"}`, http.StatusCreated)
	l := list()
	if len(l) != 2 || l[0].Kind != "sabnzbd" || l[0].Protocol != "usenet" || !l[0].HasAPIKey || l[0].HasPass {
		t.Fatalf("list: %+v", l)
	}
	if l[1].Protocol != "torrent" || !l[1].HasPass || l[1].HasAPIKey || l[1].RemotePath != "/downloads" || l[1].LocalPath != "/data/dl" {
		t.Fatalf("qB: %+v", l[1])
	}
	var raw []byte
	if err := ts.db.QueryRow(`SELECT password FROM download_clients WHERE kind = 'qbittorrent'`).Scan(&raw); err != nil || len(raw) == 0 || strings.Contains(string(raw), "hunter2") {
		t.Fatalf("stored password: %q, %v", raw, err)
	}

	// Update keeps the secret when none is sent, and replaces it when one is.
	admin.mustDo("PUT", "/api/v1/requests/download-clients/2", `{"name":"qB 2","kind":"qbittorrent","base_url":"http://127.0.0.1:1","username":"admin","enabled":false}`, http.StatusOK)
	l = list()
	if l[1].Enabled || !l[1].HasPass || l[1].RemotePath != "" {
		t.Fatalf("after update: %+v", l[1])
	}
	admin.mustDo("PUT", "/api/v1/requests/download-clients/99", `{"name":"x","kind":"qbittorrent","base_url":"http://x"}`, http.StatusNotFound)

	// Test: stored client, an unsaved draft that borrows the stored key, a wrong key, an unreachable client.
	type result struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
		Code    string `json:"code"`
	}
	test := func(method, path, body string) result {
		var r result
		json.Unmarshal(admin.mustDo(method, path, body, http.StatusOK).Body.Bytes(), &r)
		return r
	}
	if r := test("POST", "/api/v1/requests/download-clients/1/test", ""); !r.OK || r.Version != "4.3.2" {
		t.Errorf("stored test: %+v", r)
	}
	if r := test("POST", "/api/v1/requests/download-clients/test", `{"id":1,"kind":"sabnzbd","base_url":"`+sab.URL+`"}`); !r.OK {
		t.Errorf("draft with stored key: %+v", r)
	}
	if r := test("POST", "/api/v1/requests/download-clients/test", `{"kind":"sabnzbd","base_url":"`+sab.URL+`","api_key":"bad"}`); r.OK || r.Code != "unauthorized" {
		t.Errorf("draft with wrong key: %+v", r)
	}
	if r := test("POST", "/api/v1/requests/download-clients/2/test", ""); r.OK || r.Code != "unreachable" {
		t.Errorf("unreachable: %+v", r)
	}
	admin.mustDo("POST", "/api/v1/requests/download-clients/test", `{"kind":"qbittorrent","base_url":"ftp://x"}`, http.StatusBadRequest)

	admin.mustDo("DELETE", "/api/v1/requests/download-clients/1", "", http.StatusNoContent)
	admin.mustDo("DELETE", "/api/v1/requests/download-clients/1", "", http.StatusNotFound)
	if len(list()) != 1 {
		t.Fatal("delete")
	}
}

func TestProwlarrCategoriesEndpoint(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "prowlarr-key" || r.URL.Path != "/api/v1/indexer/categories" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `[{"id":7000,"name":"Books","subCategories":[{"id":7020,"name":"Books/EBook"}]}]`)
	}))
	t.Cleanup(srv.Close)
	type answer struct {
		Source string `json:"source"`
		Items  []struct {
			ID       int `json:"id"`
			Children []struct {
				ID int `json:"id"`
			} `json:"children"`
		} `json:"items"`
	}
	ask := func(body string) answer {
		var a answer
		rec := admin.mustDo("POST", "/api/v1/requests/prowlarr/categories", body, http.StatusOK)
		if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	if a := ask(`{}`); a.Source != "default" || len(a.Items) == 0 {
		t.Fatalf("not configured: %+v", a)
	}
	if a := ask(`{"base_url":"` + srv.URL + `","api_key":"prowlarr-key"}`); a.Source != "prowlarr" || len(a.Items) != 1 || a.Items[0].Children[0].ID != 7020 {
		t.Fatalf("prowlarr: %+v", a)
	}
	if a := ask(`{"base_url":"` + srv.URL + `","api_key":"wrong"}`); a.Source != "default" {
		t.Fatalf("wrong key: %+v", a)
	}
}

func TestRequestSettingsPreferredProtocol(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	get := func() string {
		var out struct {
			P string `json:"preferred_protocol"`
		}
		rec := admin.mustDo("GET", "/api/v1/requests/settings", "", http.StatusOK)
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out.P
	}
	if get() != "usenet" {
		t.Fatalf("default = %q", get())
	}
	admin.mustDo("PUT", "/api/v1/requests/settings", `{"preferred_protocol":"bogus"}`, http.StatusBadRequest)
	admin.mustDo("PUT", "/api/v1/requests/settings", `{"preferred_protocol":"torrent"}`, http.StatusOK)
	if get() != "torrent" {
		t.Fatalf("after put = %q", get())
	}
	admin.mustDo("PUT", "/api/v1/requests/settings", `{"preferred_protocol":"none"}`, http.StatusOK)
	if get() != "none" {
		t.Fatalf("after none = %q", get())
	}
}

func TestStoredSecretsOnlyForSameOrigin(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	srv := fakeProwlarr(t)
	admin.mustDo("PUT", "/api/v1/requests/prowlarr", `{"base_url":"`+srv.URL+`","api_key":"prowlarr-key"}`, http.StatusOK)

	// Another origin without a key: refused for test and save, the field is api_key.
	for _, c := range [][2]string{{"POST", "/api/v1/requests/prowlarr/test"}, {"PUT", "/api/v1/requests/prowlarr"}} {
		rec := admin.mustDo(c[0], c[1], `{"base_url":"http://127.0.0.1:1"}`, http.StatusBadRequest)
		if !strings.Contains(rec.Body.String(), `"field":"api_key"`) {
			t.Errorf("%s %s: %s", c[0], c[1], rec.Body.String())
		}
	}
	// The same origin with another path keeps working.
	admin.mustDo("POST", "/api/v1/requests/prowlarr/test", `{"base_url":"`+srv.URL+`/sub"}`, http.StatusOK) // same origin: the stored key is used
}
