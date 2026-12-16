package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
)

type appCreated struct {
	AppPassword auth.AppPassword `json:"app_password"`
	Secret      string           `json:"secret"`
}

func createApp(t *testing.T, c *client, password, body string) appCreated {
	t.Helper()
	var out appCreated
	if err := json.Unmarshal(c.mustDo("POST", "/api/v1/auth/app-passwords", withPassword(body, password), http.StatusCreated).Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAppPasswordAPI(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	ts.db.Exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'a', '/a', 'book'), (2, 'b', '/b', 'book')`)
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password","role":"reader","library_ids":[1]}`, http.StatusCreated)
	reader := ts.login("reader", "reader password")

	if rec := ts.client().do("GET", "/api/v1/auth/app-passwords", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", rec.Code)
	}
	k := createApp(t, reader, "reader password", `{"kind":"kobo","name":"Clara","libraries":[1]}`)
	if k.Secret == "" || len(k.AppPassword.Libraries) != 1 {
		t.Errorf("created: %+v", k)
	}
	reader.mustDo("POST", "/api/v1/auth/app-passwords", `{"current_password":"reader password","kind":"kobo","name":"x","libraries":[2]}`, http.StatusBadRequest)
	reader.mustDo("POST", "/api/v1/auth/app-passwords", `{"current_password":"reader password","kind":"opds","name":"x","libraries":[1]}`, http.StatusBadRequest)
	reader.mustDo("POST", "/api/v1/auth/app-passwords", `{"current_password":"reader password","kind":"opds","name":""}`, http.StatusBadRequest)
	reader.mustDo("POST", "/api/v1/auth/app-passwords", `{"current_password":"reader password","kind":"mail","name":"x"}`, http.StatusBadRequest)
	createApp(t, admin, adminPassword, `{"kind":"kobo","name":"admin","libraries":[2]}`)

	var list []map[string]any
	json.Unmarshal(reader.mustDo("GET", "/api/v1/auth/app-passwords", "", http.StatusOK).Body.Bytes(), &list)
	if len(list) != 1 || list[0]["secret"] != nil || list[0]["token_hash"] != nil {
		t.Errorf("list: %v", list)
	}
	id := strconv.FormatInt(k.AppPassword.ID, 10)
	admin.mustDo("DELETE", "/api/v1/auth/app-passwords/"+id, "", http.StatusNotFound)
	reader.mustDo("DELETE", "/api/v1/auth/app-passwords/"+id, "", http.StatusNoContent)
	reader.mustDo("DELETE", "/api/v1/auth/app-passwords/"+id, "", http.StatusNotFound)
}

// authHarness serves both middlewares behind a handler that reports who got in.
func authHarness(ts *testServer) http.Handler {
	a := &authAPI{store: &auth.Store{DB: ts.db, Box: ts.box}, guard: auth.NewGuard()}
	a.guard.IPBurst = 1000
	r := chi.NewRouter()
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(currentUser(r).Username))
		if ap := currentAppPassword(r); ap != nil {
			w.Write([]byte(" via " + ap.Kind))
		}
	})
	r.With(a.opdsAuth).Get("/opds", ok)
	r.With(a.koboAuth).Get("/kobo/{token}/v1", ok)
	return r
}

func serve(h http.Handler, path string, mod func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	if mod != nil {
		mod(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func basic(user, pass string) func(*http.Request) {
	return func(r *http.Request) { r.SetBasicAuth(user, pass) }
}

func TestOPDSAuth(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password","role":"reader"}`, http.StatusCreated)
	reader := ts.login("reader", "reader password")
	opds := createApp(t, reader, "reader password", `{"kind":"opds","name":"Boox"}`)
	kobo := createApp(t, reader, "reader password", `{"kind":"kobo","name":"Clara"}`)
	h := authHarness(ts)

	if rec := serve(h, "/opds", basic("Reader", opds.Secret)); rec.Code != 200 || rec.Body.String() != "reader via opds" {
		t.Errorf("basic: %d %s", rec.Code, rec.Body)
	}
	if rec := serve(h, "/opds", func(r *http.Request) {
		for _, c := range reader.cookies {
			r.AddCookie(c)
		}
	}); rec.Code != 200 || rec.Body.String() != "reader" {
		t.Errorf("cookie: %d %s", rec.Code, rec.Body)
	}
	for name, mod := range map[string]func(*http.Request){
		"none":          nil,
		"real password": basic("reader", "reader password"),
		"kobo kind":     basic("reader", kobo.Secret),
		"wrong user":    basic("admin", opds.Secret),
	} {
		rec := serve(h, "/opds", mod)
		if rec.Code != 401 || rec.Header().Get("WWW-Authenticate") != `Basic realm="Tsundoku", charset="UTF-8"` {
			t.Errorf("%s: %d %v", name, rec.Code, rec.Header())
		}
	}
	ts.db.Exec(`UPDATE users SET disabled = 1 WHERE username = 'reader'`)
	if rec := serve(h, "/opds", basic("reader", opds.Secret)); rec.Code != 401 {
		t.Errorf("disabled: %d", rec.Code)
	}
	ts.db.Exec(`UPDATE users SET disabled = 0`)
	reader.mustDo("DELETE", "/api/v1/auth/app-passwords/"+strconv.FormatInt(opds.AppPassword.ID, 10), "", http.StatusNoContent)
	if rec := serve(h, "/opds", basic("reader", opds.Secret)); rec.Code != 401 {
		t.Errorf("revoked: %d", rec.Code)
	}
}

func TestOPDSAuthThrottle(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	opds := createApp(t, admin, adminPassword, `{"kind":"opds","name":"Boox"}`)
	h := authHarness(ts)
	// Successful requests never use up attempts.
	for range 50 {
		if rec := serve(h, "/opds", basic("admin", opds.Secret)); rec.Code != 200 {
			t.Fatalf("success throttled: %d", rec.Code)
		}
	}
	for i := range 6 {
		if rec := serve(h, "/opds", basic("admin", "wrong")); rec.Code != 401 {
			t.Fatalf("attempt %d: %d", i, rec.Code)
		}
	}
	// The address is locked for wrong passwords now ...
	rec := serve(h, "/opds", basic("admin", "wrong"))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("not throttled: %d %v", rec.Code, rec.Header())
	}
	// ... but the valid app password still works, from there and from everywhere else.
	if rec := serve(h, "/opds", basic("admin", opds.Secret)); rec.Code != 200 {
		t.Errorf("valid credentials blocked by lockout: %d", rec.Code)
	}
	// The valid request cleared the failures of this address.
	if rec := serve(h, "/opds", basic("admin", "wrong")); rec.Code != 401 {
		t.Errorf("failures not cleared: %d", rec.Code)
	}
}

func fromAddr(addr string, mod func(*http.Request)) func(*http.Request) {
	return func(r *http.Request) {
		r.RemoteAddr = addr
		if mod != nil {
			mod(r)
		}
	}
}

func TestOPDSAuthOtherAddressCannotLockOut(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	opds := createApp(t, admin, adminPassword, `{"kind":"opds","name":"Boox"}`)
	h := authHarness(ts)
	for range 20 {
		serve(h, "/opds", fromAddr("203.0.113.9", basic("admin", "wrong")))
	}
	if rec := serve(h, "/opds", fromAddr("203.0.113.9", basic("admin", "wrong"))); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("attacker not throttled: %d", rec.Code)
	}
	if rec := serve(h, "/opds", fromAddr("198.51.100.7", basic("admin", "wrong"))); rec.Code != 401 {
		t.Errorf("other address throttled: %d", rec.Code)
	}
	if rec := serve(h, "/opds", fromAddr("198.51.100.7", basic("admin", opds.Secret))); rec.Code != 200 {
		t.Errorf("real user locked out: %d", rec.Code)
	}
	if rec := serve(h, "/opds", fromAddr("203.0.113.9", basic("admin", opds.Secret))); rec.Code != 200 {
		t.Errorf("valid credentials blocked: %d", rec.Code)
	}
}

func TestKoboAuth(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	kobo := createApp(t, admin, adminPassword, `{"kind":"kobo","name":"Clara"}`)
	opds := createApp(t, admin, adminPassword, `{"kind":"opds","name":"Boox"}`)
	h := authHarness(ts)
	if rec := serve(h, "/kobo/"+kobo.Secret+"/v1", nil); rec.Code != 200 || rec.Body.String() != "admin via kobo" {
		t.Errorf("kobo: %d %s", rec.Code, rec.Body)
	}
	for _, tok := range []string{opds.Secret, "nope"} {
		if rec := serve(h, "/kobo/"+tok+"/v1", nil); rec.Code != 401 {
			t.Errorf("%s: %d", tok, rec.Code)
		}
	}
	ts.db.Exec(`UPDATE users SET disabled = 1`)
	if rec := serve(h, "/kobo/"+kobo.Secret+"/v1", nil); rec.Code != 401 {
		t.Errorf("disabled: %d", rec.Code)
	}
	ts.db.Exec(`UPDATE users SET disabled = 0`)
	for range 10 {
		serve(h, "/kobo/bad/v1", nil)
	}
	rec := serve(h, "/kobo/bad/v1", nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("throttle: %d", rec.Code)
	}
	// Another address is not affected, and the valid token passes even from the locked one.
	if rec := serve(h, "/kobo/bad/v1", fromAddr("198.51.100.7", nil)); rec.Code != 401 {
		t.Errorf("other address: %d", rec.Code)
	}
	if rec := serve(h, "/kobo/"+kobo.Secret+"/v1", nil); rec.Code != 200 {
		t.Errorf("valid token blocked: %d", rec.Code)
	}
	// A success resets the failures.
	if rec := serve(h, "/kobo/bad/v1", nil); rec.Code != 401 {
		t.Errorf("failures not reset: %d", rec.Code)
	}
}

// withPassword adds current_password to a JSON object body.
func withPassword(body, password string) string {
	return `{"current_password":` + strconv.Quote(password) + `,` + body[1:]
}
