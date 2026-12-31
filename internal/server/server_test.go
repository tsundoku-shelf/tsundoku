package server

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/db"
	"github.com/tsundoku-shelf/tsundoku/internal/dictionary"
	"github.com/tsundoku-shelf/tsundoku/internal/library"
	"github.com/tsundoku-shelf/tsundoku/internal/media/mediatest"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
	"github.com/tsundoku-shelf/tsundoku/internal/metadata/metadatatest"
	"github.com/tsundoku-shelf/tsundoku/internal/requests"
	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
)

const adminPassword = "correct horse battery"

type testServer struct {
	t        *testing.T
	h        http.Handler
	db       *sql.DB
	data     string
	scans    *library.Manager
	setup    *auth.SetupToken
	token    string
	now      time.Time // the server's clock
	box      *secrets.Box
	guard    *auth.Guard
	meta     *metadata.Service
	dl       *requests.Service // the downloads worker; tests run it step by step
	dictURLs map[string]string // sources of the dictionaries, set by tests before installing
}

func (ts *testServer) dist() fstest.MapFS {
	return fstest.MapFS{"index.html": {Data: []byte("<html>tsundoku</html>")}}
}

func newTestServer(t *testing.T, proxies ...netip.Prefix) *testServer {
	t.Helper()
	return newTestServerWith(t, nil, proxies...)
}

// newTestServerWith lets opts change the dependencies.
func newTestServerWith(t *testing.T, opts []func(*Deps), proxies ...netip.Prefix) *testServer {
	t.Helper()
	data := t.TempDir()
	conn, err := db.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	scans := library.NewManager(t.Context(), &library.Scanner{DB: conn, DataDir: data}, 0)
	setup := &auth.SetupToken{}
	box, err := secrets.Load(data)
	if err != nil {
		t.Fatal(err)
	}
	meta := metadata.NewService(conn, data, box)
	meta.Registry.Register(metadatatest.New("fake").Factory())
	guard := auth.NewGuard()
	guard.IPBurst = 1000 // all test requests come from one address; per-address limits are tested in package auth
	ts := &testServer{dictURLs: map[string]string{}, t: t, db: conn, data: data, scans: scans, setup: setup, token: setup.Generate(), now: time.Now(),
		box: box, guard: guard, meta: meta, dl: &requests.Service{Store: &requests.Store{DB: conn, Box: box}}}
	freqAbs, _ := filepath.Abs("../dictionary/testdata/wordfreq_de.msgpack.gz")
	dicts := dictionary.New(t.Context(), data, ts.dictURLs)
	dicts.SetFrequencyURLs(map[string]string{"de": "file://" + freqAbs, "en": "file://" + freqAbs})
	annAbs, _ := filepath.Abs("../dictionary/testdata/hints_none.jsonl")
	dicts.SetAnnotationURLs(map[string]string{"de": "file://" + annAbs, "en": "file://" + annAbs})
	deps := Deps{
		DB: conn, Dist: fstest.MapFS{"index.html": {Data: []byte("<html>tsundoku</html>")}},
		Scans: scans, Metadata: meta, DataDir: data, Setup: setup, TrustedProxies: proxies, Box: box,
		Now:   func() time.Time { return ts.now },
		Guard: guard, Downloads: ts.dl, Dictionaries: dicts,
		DisableKoboStoreProxy: true, // keeps tests off the network; TestKoboStoreProxy uses a fake store
	}
	for _, opt := range opts {
		opt(&deps)
	}
	ts.h = New(deps)
	return ts
}

// client keeps cookies between requests, like a browser.
type client struct {
	ts       *testServer
	cookies  map[string]*http.Cookie
	header   http.Header
	password string // set by login, for steps that ask for the current password
}

func (ts *testServer) client() *client {
	return &client{ts: ts, cookies: map[string]*http.Cookie{}, header: http.Header{}}
}

func (c *client) do(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range c.header {
		req.Header[k] = v
	}
	for _, ck := range c.cookies {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	c.ts.h.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		if ck.MaxAge < 0 {
			delete(c.cookies, ck.Name)
		} else {
			c.cookies[ck.Name] = ck
		}
	}
	return rec
}

func (c *client) mustDo(method, path, body string, want int) *httptest.ResponseRecorder {
	c.ts.t.Helper()
	rec := c.do(method, path, body)
	if rec.Code != want {
		c.ts.t.Fatalf("%s %s: got %d, want %d: %s", method, path, rec.Code, want, rec.Body)
	}
	return rec
}

// admin runs first-time setup and returns a client signed in as the admin.
func (ts *testServer) admin() *client {
	c := ts.client()
	c.mustDo("POST", "/api/v1/auth/setup", `{"token":"`+ts.token+`","username":"admin","password":"`+adminPassword+`"}`, http.StatusCreated)
	return c
}

func (ts *testServer) login(user, password string) *client {
	c := ts.client()
	c.mustDo("POST", "/api/v1/auth/login", `{"username":"`+user+`","password":"`+password+`"}`, http.StatusOK)
	c.password = password
	return c
}

func TestHealthAndSPAFallback(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	for _, path := range []string{"/api/v1/health", "/", "/library/42"} {
		rec := c.mustDo("GET", path, "", http.StatusOK)
		if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: security headers missing", path)
		}
	}
}

func TestSetup(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()

	var st statusJSON
	json.Unmarshal(c.mustDo("GET", "/api/v1/auth/status", "", 200).Body.Bytes(), &st)
	if !st.SetupRequired || st.User != nil {
		t.Fatalf("status before setup: %+v", st)
	}
	c.mustDo("GET", "/api/v1/libraries", "", http.StatusUnauthorized)
	c.mustDo("POST", "/api/v1/auth/setup", `{"token":"WRONG","username":"admin","password":"`+adminPassword+`"}`, http.StatusForbidden)
	c.mustDo("POST", "/api/v1/auth/setup", `{"token":"`+ts.token+`","username":"admin","password":"short"}`, http.StatusBadRequest)

	// The token is accepted in lower case and without dashes, as people may type it.
	tok := strings.ToLower(strings.ReplaceAll(ts.token, "-", ""))
	rec := c.mustDo("POST", "/api/v1/auth/setup", `{"token":"`+tok+`","username":"admin","password":"`+adminPassword+`"}`, http.StatusCreated)
	ck := rec.Result().Cookies()
	if len(ck) != 1 || !ck[0].HttpOnly || ck[0].SameSite != http.SameSiteLaxMode || ck[0].Name != cookieInsecure {
		t.Fatalf("session cookie: %+v", ck)
	}
	json.Unmarshal(c.mustDo("GET", "/api/v1/auth/status", "", 200).Body.Bytes(), &st)
	if st.SetupRequired || st.User == nil || st.User.Role != auth.RoleAdmin {
		t.Fatalf("status after setup: %+v", st)
	}
	c.mustDo("GET", "/api/v1/libraries", "", http.StatusOK)

	// Setup works once only, also with the right token.
	ts.client().mustDo("POST", "/api/v1/auth/setup", `{"token":"`+ts.token+`","username":"evil","password":"`+adminPassword+`"}`, http.StatusConflict)
}

func TestSecureCookieBehindHTTPS(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	c.header.Set("X-Forwarded-Proto", "https")
	rec := c.mustDo("POST", "/api/v1/auth/setup", `{"token":"`+ts.token+`","username":"admin","password":"`+adminPassword+`"}`, http.StatusCreated)
	ck := rec.Result().Cookies()[0]
	if ck.Name != cookieSecure || !ck.Secure || ck.Path != "/" || ck.Domain != "" {
		t.Errorf("cookie over HTTPS: %+v", ck)
	}
	if rec.Header().Get("Strict-Transport-Security") == "" {
		t.Error("no HSTS over HTTPS")
	}
	c.mustDo("GET", "/api/v1/auth/me", "", http.StatusOK)
}

func TestLoginLogoutAndSessions(t *testing.T) {
	ts := newTestServer(t)
	ts.admin()

	ts.client().mustDo("POST", "/api/v1/auth/login", `{"username":"admin","password":"wrong password!"}`, http.StatusUnauthorized)
	ts.client().mustDo("POST", "/api/v1/auth/login", `{"username":"nobody","password":"wrong password!"}`, http.StatusUnauthorized)

	// Usernames are case-insensitive.
	phone := ts.login("ADMIN", adminPassword)
	laptop := ts.login("admin", adminPassword)

	var sessions []auth.Session
	json.Unmarshal(laptop.mustDo("GET", "/api/v1/auth/sessions", "", 200).Body.Bytes(), &sessions)
	if len(sessions) != 3 {
		t.Fatalf("sessions: %+v", sessions)
	}

	// Changing the password needs the current one and signs out all other devices.
	laptop.mustDo("POST", "/api/v1/auth/password", `{"current_password":"nope nope nope","new_password":"a whole new passphrase"}`, http.StatusForbidden)
	laptop.mustDo("POST", "/api/v1/auth/password", `{"current_password":"`+adminPassword+`","new_password":"a whole new passphrase"}`, http.StatusNoContent)
	phone.mustDo("GET", "/api/v1/auth/me", "", http.StatusUnauthorized)
	if len(phone.cookies) != 0 {
		t.Error("stale cookie was not cleared")
	}
	laptop.mustDo("GET", "/api/v1/auth/me", "", http.StatusOK)
	ts.client().mustDo("POST", "/api/v1/auth/login", `{"username":"admin","password":"`+adminPassword+`"}`, http.StatusUnauthorized)

	// Logout ends the session on the server, so a copied cookie is useless afterwards.
	stolen := map[string]*http.Cookie{}
	for k, v := range laptop.cookies {
		stolen[k] = v
	}
	laptop.mustDo("POST", "/api/v1/auth/logout", "", http.StatusNoContent)
	thief := ts.client()
	thief.cookies = stolen
	thief.mustDo("GET", "/api/v1/auth/me", "", http.StatusUnauthorized)
}

func TestLoginThrottling(t *testing.T) {
	ts := newTestServer(t)
	ts.admin()
	bad := `{"username":"admin","password":"not the password"}`
	for range 6 {
		ts.client().mustDo("POST", "/api/v1/auth/login", bad, http.StatusUnauthorized)
	}
	// After 5 free failures, the 6th starts a lockout; even the right password has to wait.
	rec := ts.client().do("POST", "/api/v1/auth/login", `{"username":"admin","password":"`+adminPassword+`"}`)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("locked login: %d %v", rec.Code, rec.Header())
	}
}

func TestCrossOriginRequestsRejected(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	c.header.Set("Sec-Fetch-Site", "cross-site")
	c.mustDo("POST", "/api/v1/auth/logout", "", http.StatusForbidden)
	c.mustDo("GET", "/api/v1/auth/me", "", http.StatusOK) // safe methods stay allowed
	c.header.Set("Sec-Fetch-Site", "same-origin")
	c.mustDo("POST", "/api/v1/auth/logout", "", http.StatusNoContent)
}

func TestClientIP(t *testing.T) {
	for _, tc := range []struct {
		name    string
		trusted string
		remote  string
		xff     string
		want    string
	}{
		{"untrusted peer cannot spoof", "", "203.0.113.9:1234", "1.2.3.4", "203.0.113.9"},
		{"trusted proxy", "10.0.0.0/8", "10.0.0.2:1234", "198.51.100.7", "198.51.100.7"},
		{"rightmost untrusted hop wins", "10.0.0.0/8", "10.0.0.2:1234", "1.2.3.4, 198.51.100.7, 10.0.0.5", "198.51.100.7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var trusted []netip.Prefix
			if tc.trusted != "" {
				trusted = []netip.Prefix{netip.MustParsePrefix(tc.trusted)}
			}
			var got string
			h := clientIP(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.RemoteAddr }))
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = tc.remote
			req.Header.Set("X-Forwarded-For", tc.xff)
			h.ServeHTTP(httptest.NewRecorder(), req)
			if got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestUserManagement(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()

	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"kid","password":"short","role":"reader"}`, http.StatusBadRequest)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"kid","password":"kid password 123","role":"superuser"}`, http.StatusBadRequest)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"kid","password":"kid password 123","role":"reader"}`, http.StatusCreated)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"KID","password":"kid password 123","role":"reader"}`, http.StatusConflict)

	kid := ts.login("kid", "kid password 123")
	kid.mustDo("GET", "/api/v1/users", "", http.StatusForbidden)
	kid.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"x","password":"kid password 123","role":"admin"}`, http.StatusForbidden)

	// The only admin can neither demote, disable nor delete themselves.
	admin.mustDo("PUT", "/api/v1/users/1", `{"current_password":"correct horse battery","username":"admin","role":"reader"}`, http.StatusConflict)
	admin.mustDo("PUT", "/api/v1/users/1", `{"current_password":"correct horse battery","username":"admin","role":"admin","disabled":true}`, http.StatusBadRequest)
	admin.mustDo("DELETE", "/api/v1/users/1", "", http.StatusBadRequest)

	// Disabling a user ends their sessions at once.
	admin.mustDo("PUT", "/api/v1/users/2", `{"current_password":"correct horse battery","username":"kid","role":"reader","disabled":true}`, http.StatusOK)
	kid.mustDo("GET", "/api/v1/auth/me", "", http.StatusUnauthorized)
	ts.client().mustDo("POST", "/api/v1/auth/login", `{"username":"kid","password":"kid password 123"}`, http.StatusUnauthorized)

	admin.mustDo("PUT", "/api/v1/users/2", `{"current_password":"correct horse battery","username":"kid","role":"reader"}`, http.StatusOK)
	admin.mustDo("POST", "/api/v1/users/2/password", `{"current_password":"correct horse battery","password":"reset by the admin"}`, http.StatusNoContent)
	ts.login("kid", "reset by the admin")
	admin.mustDo("DELETE", "/api/v1/users/2", "", http.StatusNoContent)
	admin.mustDo("GET", "/api/v1/users/2", "", http.StatusNotFound)
}

func TestLibraryAPI(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()

	root := t.TempDir()
	mediatest.Write(t, root, "Saga/Saga v01.cbz", mediatest.Zip(
		mediatest.File{Name: "1.png", Data: mediatest.PNG(40, 60, color.RGBA{1, 2, 3, 255})}))

	c.mustDo("POST", "/api/v1/libraries", `{"name":"Manga","root_path":"relative","kind":"manga"}`, http.StatusBadRequest)
	c.mustDo("POST", "/api/v1/libraries", `{"name":"Manga","root_path":`+strconv.Quote(root)+`,"kind":"manga"}`, http.StatusCreated)
	c.mustDo("POST", "/api/v1/libraries", `{"name":"Nested","root_path":`+strconv.Quote(root+"/Saga")+`,"kind":"manga"}`, http.StatusConflict)
	ts.scans.Wait()

	var series struct {
		Total int `json:"total"`
		Items []struct {
			ID        int64  `json:"id"`
			Title     string `json:"title"`
			BookCount int    `json:"book_count"`
			CoverURL  string `json:"cover_url"`
		} `json:"items"`
	}
	rec := c.mustDo("GET", "/api/v1/libraries/1/series", "", 200)
	if err := json.Unmarshal(rec.Body.Bytes(), &series); err != nil || series.Total != 1 || series.Items[0].Title != "Saga" || series.Items[0].BookCount != 1 {
		t.Fatalf("series: %s", rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"library_kind":"manga"`) {
		t.Errorf("series list lacks library_kind: %s", rec.Body)
	}
	if rec := c.mustDo("GET", series.Items[0].CoverURL, "", 200); rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("series cover: %v", rec.Header())
	}
	if rec := c.mustDo("GET", "/api/v1/series/1", "", 200); !strings.Contains(rec.Body.String(), `"number":1`) || !strings.Contains(rec.Body.String(), `"library_kind":"manga"`) {
		t.Errorf("series detail: %s", rec.Body)
	}
	if rec := c.mustDo("GET", "/api/v1/libraries/1/scan", "", 200); !strings.Contains(rec.Body.String(), `"added":1`) {
		t.Errorf("scan status: %s", rec.Body)
	}
	c.mustDo("DELETE", "/api/v1/libraries/1", "", http.StatusNoContent)
	c.mustDo("GET", "/api/v1/books/1/cover", "", http.StatusNotFound)
}

func TestLibraryAccess(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()

	root := t.TempDir()
	page := mediatest.Zip(mediatest.File{Name: "1.png", Data: mediatest.PNG(40, 60, color.RGBA{1, 2, 3, 255})})
	mediatest.Write(t, root, "Saga/Saga v01.cbz", page)
	mediatest.Write(t, root, "Yotsuba/Yotsuba v01.cbz", page)
	mediatest.Write(t, root, "Unrated/Unrated v01.cbz", page)
	admin.mustDo("POST", "/api/v1/libraries", `{"name":"Manga","root_path":`+strconv.Quote(root)+`,"kind":"manga"}`, http.StatusCreated)
	ts.scans.Wait()
	for title, rating := range map[string]string{"Saga": "Adults Only 18+", "Yotsuba": "Everyone"} {
		if _, err := ts.db.Exec(`UPDATE series SET age_rating = ? WHERE title = ?`, rating, title); err != nil {
			t.Fatal(err)
		}
	}

	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password","role":"reader"}`, http.StatusCreated)
	reader := ts.login("reader", "reader password")

	// Without access to the library, it does not exist for the reader.
	if rec := reader.mustDo("GET", "/api/v1/libraries", "", 200); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("libraries without access: %s", rec.Body)
	}
	reader.mustDo("GET", "/api/v1/libraries/1", "", http.StatusNotFound)
	reader.mustDo("GET", "/api/v1/libraries/1/series", "", http.StatusNotFound)
	reader.mustDo("GET", "/api/v1/series/1", "", http.StatusNotFound)
	reader.mustDo("GET", "/api/v1/books/1", "", http.StatusNotFound)
	reader.mustDo("GET", "/api/v1/books/1/cover", "", http.StatusNotFound)
	reader.mustDo("POST", "/api/v1/libraries/1/scan", "", http.StatusForbidden)
	reader.mustDo("DELETE", "/api/v1/libraries/1", "", http.StatusForbidden)

	admin.mustDo("PUT", "/api/v1/users/2", `{"current_password":"correct horse battery","username":"reader","role":"reader","library_ids":[1]}`, http.StatusOK)
	rec := reader.mustDo("GET", "/api/v1/libraries/1", "", 200)
	if strings.Contains(rec.Body.String(), "root_path") || !strings.Contains(rec.Body.String(), `"series_count":3`) {
		t.Errorf("library for reader: %s", rec.Body)
	}
	if rec := reader.mustDo("GET", "/api/v1/books/1", "", 200); strings.Contains(rec.Body.String(), `"path"`) {
		t.Errorf("book path shown to reader: %s", rec.Body)
	}

	titles := func(c *client) string {
		var out struct{ Items []struct{ Title string } }
		json.Unmarshal(c.mustDo("GET", "/api/v1/libraries/1/series", "", 200).Body.Bytes(), &out)
		var s []string
		for _, it := range out.Items {
			s = append(s, it.Title)
		}
		return strings.Join(s, ",")
	}
	if got := titles(reader); got != "Saga,Unrated,Yotsuba" {
		t.Errorf("without age limit: %s", got)
	}
	admin.mustDo("PUT", "/api/v1/users/2", `{"current_password":"correct horse battery","username":"reader","role":"reader","library_ids":[1],"max_age_rating":12}`, http.StatusOK)
	if got := titles(reader); got != "Yotsuba" {
		t.Errorf("age limit 12: %s", got)
	}
	var sagaID int64
	ts.db.QueryRow(`SELECT id FROM series WHERE title = 'Saga'`).Scan(&sagaID)
	reader.mustDo("GET", "/api/v1/series/"+strconv.FormatInt(sagaID, 10), "", http.StatusNotFound)
	admin.mustDo("PUT", "/api/v1/users/2", `{"current_password":"correct horse battery","username":"reader","role":"reader","library_ids":[1],"max_age_rating":12,"allow_unrated":true}`, http.StatusOK)
	if got := titles(reader); got != "Unrated,Yotsuba" {
		t.Errorf("age limit 12 with unrated: %s", got)
	}

	// Librarians may scan the libraries they can see.
	admin.mustDo("PUT", "/api/v1/users/2", `{"current_password":"correct horse battery","username":"reader","role":"librarian","library_ids":[1]}`, http.StatusOK)
	reader.mustDo("POST", "/api/v1/libraries/1/scan", "", http.StatusAccepted)
	ts.scans.Wait()
}

func TestThemePreference(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	c.mustDo("PATCH", "/api/v1/auth/me", `{"display_name":"Boss"}`, 200)
	rec := c.mustDo("PATCH", "/api/v1/auth/me", `{"theme":"nacht-2"}`, 200)
	var out struct {
		User struct {
			DisplayName *string `json:"display_name"`
			Theme       string  `json:"theme"`
		} `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.User.Theme != "nacht-2" ||
		out.User.DisplayName == nil || *out.User.DisplayName != "Boss" {
		t.Fatalf("theme only: %s", rec.Body)
	}
	for _, bad := range []string{"", "Dark", "1abc", "a b", strings.Repeat("a", 33)} {
		c.mustDo("PATCH", "/api/v1/auth/me", `{"theme":`+strconv.Quote(bad)+`}`, http.StatusBadRequest)
	}
	for _, path := range []string{"/api/v1/auth/me", "/api/v1/auth/status"} {
		if rec := c.mustDo("GET", path, "", 200); !strings.Contains(rec.Body.String(), `"theme":"nacht-2"`) {
			t.Errorf("%s: %s", path, rec.Body)
		}
	}
	// New accounts start with the default theme.
	c.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"kid","password":"kid password long","role":"reader"}`, http.StatusCreated)
	if rec := ts.login("kid", "kid password long").mustDo("GET", "/api/v1/auth/me", "", 200); !strings.Contains(rec.Body.String(), `"theme":"papier"`) {
		t.Errorf("default theme: %s", rec.Body)
	}
}

func TestColorModePreference(t *testing.T) {
	ts := newTestServer(t)
	c := ts.admin()
	if rec := c.mustDo("GET", "/api/v1/auth/me", "", 200); !strings.Contains(rec.Body.String(), `"color_mode":"system"`) {
		t.Errorf("default color mode: %s", rec.Body)
	}
	c.mustDo("PATCH", "/api/v1/auth/me", `{"theme":"tusche"}`, 200)
	for _, mode := range []string{"dark", "light", "system"} {
		rec := c.mustDo("PATCH", "/api/v1/auth/me", `{"color_mode":"`+mode+`"}`, 200)
		if !strings.Contains(rec.Body.String(), `"color_mode":"`+mode+`"`) || !strings.Contains(rec.Body.String(), `"theme":"tusche"`) {
			t.Errorf("patch %s: %s", mode, rec.Body)
		}
	}
	c.mustDo("PATCH", "/api/v1/auth/me", `{"color_mode":"dark"}`, 200)
	for _, bad := range []string{"", "Dark", "auto", "dark "} {
		c.mustDo("PATCH", "/api/v1/auth/me", `{"color_mode":`+strconv.Quote(bad)+`}`, http.StatusBadRequest)
	}
	if rec := c.mustDo("GET", "/api/v1/auth/me", "", 200); !strings.Contains(rec.Body.String(), `"color_mode":"dark"`) {
		t.Errorf("mode after bad patches: %s", rec.Body)
	}
}

func TestBookLists(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	for i, kind := range []string{"manga", "book"} {
		if _, err := ts.db.Exec(`INSERT INTO libraries (name, root_path, kind) VALUES (?, ?, ?)`,
			kind, "/lib/"+kind, kind); err != nil {
			t.Fatal(err)
		}
		_ = i
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := ts.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO series (id, library_id, title) VALUES (1, 1, 'Saga')`)
	book := func(id, lib int, series any, title, created string) {
		exec(`INSERT INTO books (id, series_id, library_id, path, format, title, size_bytes, created_at)
			VALUES (?, ?, ?, ?, 'cbz', ?, 1, ?)`, id, series, lib, "/lib/"+title, title, created)
	}
	book(1, 1, 1, "Saga 1", "2024-01-01 10:00:00")
	book(2, 1, nil, "beta", "2024-01-03 10:00:00")
	book(3, 1, nil, "Alpha", "2024-01-02 10:00:00")
	book(4, 2, nil, "Novel", "2024-01-04 10:00:00")
	exec(`INSERT INTO series_tags VALUES (1, 'genre', 'Fantasy')`)
	exec(`UPDATE books SET age_rating = 'Teen' WHERE id = 1`)

	type list struct {
		Total int `json:"total"`
		Items []struct {
			ID          int64   `json:"id"`
			SeriesTitle *string `json:"series_title"`
			LibraryKind string  `json:"library_kind"`
			Title       string  `json:"title"`
		} `json:"items"`
	}
	var l list
	rec := admin.mustDo("GET", "/api/v1/libraries/1/books?standalone=1", "", 200)
	if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil || l.Total != 2 || len(l.Items) != 2 ||
		l.Items[0].Title != "Alpha" || l.Items[1].Title != "beta" || l.Items[0].SeriesTitle != nil || l.Items[0].LibraryKind != "manga" {
		t.Fatalf("standalone: %s", rec.Body)
	}
	l = list{}
	rec = admin.mustDo("GET", "/api/v1/libraries/1/books?limit=1&offset=1", "", 200)
	if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil || l.Total != 3 || len(l.Items) != 1 || l.Items[0].Title != "beta" {
		t.Fatalf("all books paged: %s", rec.Body)
	}
	if rec := admin.mustDo("GET", "/api/v1/books/1", "", 200); !strings.Contains(rec.Body.String(), `"series_title":"Saga"`) ||
		!strings.Contains(rec.Body.String(), `"library_kind":"manga"`) {
		t.Errorf("book detail: %s", rec.Body)
	} else if !strings.Contains(rec.Body.String(), `"genres":["Fantasy"]`) || !strings.Contains(rec.Body.String(), `"age_rating":"Teen"`) {
		t.Errorf("book detail lacks genres or age rating: %s", rec.Body)
	}

	ids := func(c *client, path string) string {
		var items []struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(c.mustDo("GET", path, "", 200).Body.Bytes(), &items); err != nil {
			t.Fatal(err)
		}
		var s []string
		for _, it := range items {
			s = append(s, strconv.FormatInt(it.ID, 10))
		}
		return strings.Join(s, ",")
	}
	if got := ids(admin, "/api/v1/books/recent"); got != "4,2,3,1" {
		t.Errorf("recent: %s", got)
	}
	if got := ids(admin, "/api/v1/books/recent?limit=2"); got != "4,2" {
		t.Errorf("recent limit: %s", got)
	}

	// A reader sees only books of libraries they may access.
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password","role":"reader","library_ids":[1]}`, http.StatusCreated)
	reader := ts.login("reader", "reader password")
	if got := ids(reader, "/api/v1/books/recent"); got != "2,3,1" {
		t.Errorf("recent for reader: %s", got)
	}
	reader.mustDo("GET", "/api/v1/libraries/2/books", "", http.StatusNotFound)

	// Continue reading: only unfinished books with progress of the current user, visible ones only.
	if got := ids(reader, "/api/v1/books/continue"); got != "" {
		t.Errorf("continue without progress: %q", got)
	}
	exec(`INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at) VALUES
		(2, 1, '3', 0.25, 0, '2024-02-01 10:00:00'),
		(2, 3, '5', 0.5, 0, '2024-02-02 10:00:00'),
		(2, 2, '9', 1, 1, '2024-02-03 10:00:00'),
		(2, 4, '1', 0.1, 0, '2024-02-04 10:00:00'),
		(1, 2, '1', 0.9, 0, '2024-02-05 10:00:00')`)
	if got := ids(reader, "/api/v1/books/continue"); got != "3,1" {
		t.Errorf("continue: %s", got)
	}
	rec = reader.mustDo("GET", "/api/v1/books/continue?limit=1", "", 200)
	if !strings.Contains(rec.Body.String(), `"progress":{"percent":0.5,"updated_at":"2024-02-02 10:00:00"}`) {
		t.Errorf("continue progress: %s", rec.Body)
	}
	if got := ids(admin, "/api/v1/books/continue"); got != "2" {
		t.Errorf("continue for admin: %s", got)
	}
}

func TestSpotlight(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := ts.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO libraries (name, root_path, kind) VALUES ('a', '/lib/a', 'book'), ('b', '/lib/b', 'book')`)
	pick := func(c *client, seed int) (id int64, series int64, code int) {
		t.Helper()
		rec := c.do("GET", "/api/v1/books/spotlight?seed="+strconv.Itoa(seed), "")
		if rec.Code == http.StatusNoContent {
			return 0, 0, rec.Code
		}
		if rec.Code != 200 {
			t.Fatalf("spotlight: %d %s", rec.Code, rec.Body)
		}
		var out struct {
			Book struct {
				ID int64 `json:"id"`
			} `json:"book"`
			Series *struct {
				ID int64 `json:"id"`
			} `json:"series"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.Series != nil {
			series = out.Series.ID
		}
		return out.Book.ID, series, rec.Code
	}
	if _, _, code := pick(admin, 1); code != http.StatusNoContent {
		t.Fatalf("empty: %d", code)
	}
	exec(`INSERT INTO series (id, library_id, title) VALUES (1, 1, 'A'), (2, 1, 'B'), (3, 2, 'Hidden')`)
	book := func(id int, lib int, series any, num any) {
		exec(`INSERT INTO books (id, series_id, library_id, path, format, title, number, size_bytes, summary)
			VALUES (?, ?, ?, ?, 'cbz', ?, ?, 1, 'sum')`, id, series, lib, "/p/"+strconv.Itoa(id), "t"+strconv.Itoa(id), num)
	}
	book(1, 1, 1, 2) // series A, volume 2
	book(2, 1, 1, 1) // series A, first volume
	book(3, 1, 2, 1) // series B first volume
	book(4, 1, nil, nil)
	book(5, 2, 3, 1) // hidden library
	book(6, 2, nil, nil)
	// Candidates for admin, by id: 2 (A), 3 (B), 4, 5 (Hidden), 6.
	want := []int64{2, 3, 4, 5, 6}
	for seed, id := range want {
		got, _, _ := pick(admin, seed)
		again, _, _ := pick(admin, seed)
		if got != id || again != id {
			t.Errorf("seed %d: got %d/%d want %d", seed, got, again, id)
		}
	}
	if got, _, _ := pick(admin, 5+3); got != 5 {
		t.Errorf("wraps: %d", got)
	}
	if got, s, _ := pick(admin, 0); got != 2 || s != 1 {
		t.Errorf("series: %d %d", got, s)
	}
	if rec := admin.mustDo("GET", "/api/v1/books/spotlight?seed=0", "", 200); !strings.Contains(rec.Body.String(), `"summary":"sum"`) {
		t.Errorf("summary missing: %s", rec.Body)
	}

	// Progress on any volume of a series (or on a standalone) removes it.
	exec(`INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at) VALUES
		(1, 1, '1', 0.1, 0, '2024-01-01 10:00:00'), (1, 4, '1', 0.1, 0, '2024-01-01 10:00:00')`)
	want = []int64{3, 5, 6}
	for seed, id := range want {
		if got, _, _ := pick(admin, seed); got != id {
			t.Errorf("progress seed %d: got %d want %d", seed, got, id)
		}
	}

	// A reader of library 1 only sees what is visible to them; others' progress does not count.
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password","role":"reader","library_ids":[1]}`, http.StatusCreated)
	reader := ts.login("reader", "reader password")
	want = []int64{2, 3, 4}
	for seed, id := range want {
		if got, _, _ := pick(reader, seed); got != id {
			t.Errorf("reader seed %d: got %d want %d", seed, got, id)
		}
	}
	exec(`INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at) VALUES
		(2, 2, '1', 1, 1, '2024-01-01'), (2, 3, '1', 1, 1, '2024-01-01'), (2, 4, '1', 1, 1, '2024-01-01')`)
	if _, _, code := pick(reader, 7); code != http.StatusNoContent {
		t.Errorf("reader empty: %d", code)
	}
}

func TestNewVolumes(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := ts.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO libraries (name, root_path, kind) VALUES ('a', '/lib/a', 'book'), ('b', '/lib/b', 'book')`)
	exec(`INSERT INTO series (id, library_id, title) VALUES (1, 1, 'A'), (2, 1, 'B'), (3, 2, 'C')`)
	book := func(id int, lib int, series any, created string) {
		exec(`INSERT INTO books (id, series_id, library_id, path, format, title, size_bytes, created_at)
			VALUES (?, ?, ?, ?, 'cbz', ?, 1, ?)`, id, series, lib, "/p/"+strconv.Itoa(id), "t"+strconv.Itoa(id), created)
	}
	// Initial batches (within an hour) do not count.
	book(1, 1, 1, "2024-01-01 10:00:00")
	book(2, 1, 1, "2024-01-01 10:30:00")
	book(3, 1, 2, "2024-01-01 10:00:00")
	book(4, 1, 2, "2024-01-01 10:10:00")
	book(5, 2, 3, "2024-01-01 10:00:00")
	book(6, 1, nil, "2024-03-01 10:00:00") // standalone never counts
	// Later arrivals.
	book(7, 1, 1, "2024-02-01 10:00:00")
	book(8, 1, 2, "2024-02-02 10:00:00")
	book(9, 2, 3, "2024-02-03 10:00:00")

	ids := func(c *client, path string) string {
		var items []struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(c.mustDo("GET", path, "", 200).Body.Bytes(), &items); err != nil {
			t.Fatal(err)
		}
		var s []string
		for _, it := range items {
			s = append(s, strconv.FormatInt(it.ID, 10))
		}
		return strings.Join(s, ",")
	}
	if got := ids(admin, "/api/v1/books/new-volumes"); got != "9,8,7" {
		t.Errorf("new volumes: %s", got)
	}
	if got := ids(admin, "/api/v1/books/new-volumes?limit=2"); got != "9,8" {
		t.Errorf("limit: %s", got)
	}
	// Reading series A ranks it first.
	exec(`INSERT INTO read_progress (user_id, book_id, locator, percent, completed, updated_at) VALUES (1, 1, '1', 0.1, 0, '2024-01-01')`)
	if got := ids(admin, "/api/v1/books/new-volumes"); got != "7,9,8" {
		t.Errorf("reading first: %s", got)
	}
	if rec := admin.mustDo("GET", "/api/v1/books/new-volumes?limit=1", "", 200); !strings.Contains(rec.Body.String(), `"series_title":"A"`) {
		t.Errorf("series_title: %s", rec.Body)
	}
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password","role":"reader","library_ids":[1]}`, http.StatusCreated)
	reader := ts.login("reader", "reader password")
	if got := ids(reader, "/api/v1/books/new-volumes"); got != "8,7" {
		t.Errorf("reader: %s", got)
	}
}

func exec(t *testing.T, ts *testServer, q string, args ...any) {
	t.Helper()
	if _, err := ts.db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func countRows(t *testing.T, ts *testServer, q string, args ...any) int {
	t.Helper()
	var n int
	if err := ts.db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (ts *testServer) queryString(t *testing.T, q string, args ...any) string {
	t.Helper()
	var s sql.NullString
	if err := ts.db.QueryRow(q, args...).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s.String
}

func metadataFake(id string) metadata.Factory { return metadatatest.New(id).Factory() }

func TestSeriesListVolumeCovers(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	exec(t, ts, `INSERT INTO libraries (name, root_path, kind) VALUES ('m', '/lib/m', 'manga')`)
	exec(t, ts, `INSERT INTO series (id, library_id, title) VALUES (1, 1, 'Long'), (2, 1, 'Short')`)
	// Fourteen volumes inserted in reverse order (covers are sent for all of them); volume 3 has no cover; 2 is fractional.
	for i := 14; i >= 1; i-- {
		n := float64(i)
		if i == 2 {
			n = 1.5
		}
		exec(t, ts, `INSERT INTO books (id, series_id, library_id, path, format, title, number, size_bytes, has_cover)
			VALUES (?, 1, 1, ?, 'cbz', ?, ?, 1, ?)`, 100+i, fmt.Sprintf("/lib/m/%d", i), fmt.Sprintf("Long %d", i), n, i != 3)
	}
	exec(t, ts, `INSERT INTO books (id, series_id, library_id, path, format, title, size_bytes, has_cover) VALUES (200, 2, 1, '/lib/m/s', 'cbz', 'S', 1, 1)`)

	var got struct {
		Items []struct {
			ID           int64    `json:"id"`
			VolumeCovers []string `json:"volume_covers"`
		} `json:"items"`
	}
	if err := json.Unmarshal(admin.mustDo("GET", "/api/v1/libraries/1/series", "", http.StatusOK).Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 {
		t.Fatalf("items %+v", got.Items)
	}
	want := []string{"/api/v1/books/101/cover", "/api/v1/books/102/cover", "", "/api/v1/books/104/cover", "/api/v1/books/105/cover", "/api/v1/books/106/cover"}
	for i := 7; i <= 14; i++ {
		want = append(want, fmt.Sprintf("/api/v1/books/%d/cover", 100+i))
	}
	if len(want) != 14 {
		t.Fatalf("want 14 covers, built %d", len(want))
	}
	if !slices.Equal(unversioned(got.Items[0].VolumeCovers), want) {
		t.Errorf("long series covers %v, want %v", got.Items[0].VolumeCovers, want)
	}
	if !slices.Equal(unversioned(got.Items[1].VolumeCovers), []string{"/api/v1/books/200/cover"}) {
		t.Errorf("short series covers %v", got.Items[1].VolumeCovers)
	}
}

// unversioned strips the "?v=<version>" of cover URLs, after checking that every non-empty one has it.
func unversioned(urls []string) []string {
	out := make([]string, len(urls))
	for i, u := range urls {
		base, v, ok := strings.Cut(u, "?v=")
		if u != "" && (!ok || v == "") {
			base = u + " (unversioned)"
		}
		out[i] = base
	}
	return out
}
