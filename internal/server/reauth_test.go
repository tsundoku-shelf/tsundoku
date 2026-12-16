package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/config"
)

const confirm = `"current_password":"` + adminPassword + `"`

func TestSensitiveAdminActionsNeedPassword(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()

	create := func(extra string) string {
		return `{` + extra + `"username":"kid","password":"kid password 123","role":"reader"}`
	}
	// Create a user.
	admin.mustDo("POST", "/api/v1/users", create(""), http.StatusForbidden)
	admin.mustDo("POST", "/api/v1/users", create(`"current_password":"nope",`), http.StatusForbidden)
	admin.mustDo("POST", "/api/v1/users", create(confirm+","), http.StatusCreated)

	ts.guard.Succeed("admin", "192.0.2.1") // wrong attempts count; start each group clean
	// Role change (also demotion) needs it; other edits do not.
	edit := func(role, extra string) string {
		return `{` + extra + `"username":"kid","role":"` + role + `"}`
	}
	admin.mustDo("PUT", "/api/v1/users/2", edit("admin", ""), http.StatusForbidden)
	admin.mustDo("PUT", "/api/v1/users/2", edit("admin", `"current_password":"nope",`), http.StatusForbidden)
	admin.mustDo("PUT", "/api/v1/users/2", edit("reader", ""), http.StatusOK)
	admin.mustDo("PUT", "/api/v1/users/2", edit("admin", confirm+","), http.StatusOK)
	admin.mustDo("PUT", "/api/v1/users/2", edit("reader", confirm+","), http.StatusOK)
	rec := admin.mustDo("PUT", "/api/v1/users/2", edit("librarian", ""), http.StatusForbidden)
	if !strings.Contains(rec.Body.String(), "wrong_password") {
		t.Errorf("body: %s", rec.Body)
	}

	ts.guard.Succeed("admin", "192.0.2.1") // wrong attempts count; start each group clean
	// Password reset.
	admin.mustDo("POST", "/api/v1/users/2/password", `{"password":"reset by the admin"}`, http.StatusForbidden)
	admin.mustDo("POST", "/api/v1/users/2/password", `{"current_password":"nope","password":"reset by the admin"}`, http.StatusForbidden)
	admin.mustDo("POST", "/api/v1/users/2/password", `{`+confirm+`,"password":"reset by the admin"}`, http.StatusNoContent)

	ts.guard.Succeed("admin", "192.0.2.1") // wrong attempts count; start each group clean
	// Second factor reset.
	admin.mustDo("DELETE", "/api/v1/users/2/mfa", `{}`, http.StatusForbidden)
	admin.mustDo("DELETE", "/api/v1/users/2/mfa", `{"current_password":"nope"}`, http.StatusForbidden)
	admin.mustDo("DELETE", "/api/v1/users/2/mfa", `{`+confirm+`}`, http.StatusNoContent)

	ts.guard.Succeed("admin", "192.0.2.1") // wrong attempts count; start each group clean
	// App password.
	admin.mustDo("POST", "/api/v1/auth/app-passwords", `{"kind":"opds","name":"x"}`, http.StatusForbidden)
	admin.mustDo("POST", "/api/v1/auth/app-passwords", `{"current_password":"nope","kind":"opds","name":"x"}`, http.StatusForbidden)
	admin.mustDo("POST", "/api/v1/auth/app-passwords", `{`+confirm+`,"kind":"opds","name":"x"}`, http.StatusCreated)
}

func TestWrongPasswordIsThrottled(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	got429 := false
	for i := 0; i < 30 && !got429; i++ {
		rec := admin.do("POST", "/api/v1/users/1/password", `{"current_password":"nope","password":"whatever long enough"}`)
		got429 = rec.Code == http.StatusTooManyRequests
	}
	if !got429 {
		t.Error("repeated wrong passwords were never throttled")
	}
}

func appCount(t *testing.T, ts *testServer, userID int64) int {
	t.Helper()
	var n int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM app_passwords WHERE user_id = ?`, userID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPasswordChangeRevokesAppPasswords(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	admin.mustDo("POST", "/api/v1/users", `{`+confirm+`,"username":"reader","password":"reader password","role":"reader"}`, http.StatusCreated)
	reader := ts.login("reader", "reader password")
	pw := "reader password"
	mk := func() { createApp(t, reader, pw, `{"kind":"opds","name":"Boox"}`) }

	// Admin reset always revokes.
	mk()
	if appCount(t, ts, 2) != 1 {
		t.Fatal("setup")
	}
	admin.mustDo("POST", "/api/v1/users/2/password", `{`+confirm+`,"password":"another password 1"}`, http.StatusNoContent)
	if n := appCount(t, ts, 2); n != 0 {
		t.Errorf("after admin reset: %d app passwords", n)
	}

	// Self-service: revoke by default.
	reader, pw = ts.login("reader", "another password 1"), "another password 1"
	mk()
	reader.mustDo("POST", "/api/v1/auth/password", `{"current_password":"another password 1","new_password":"third password 123"}`, http.StatusNoContent)
	if n := appCount(t, ts, 2); n != 0 {
		t.Errorf("after self change: %d", n)
	}

	pw = "third password 123"
	// Opt out keeps them; explicit true revokes.
	mk()
	reader.mustDo("POST", "/api/v1/auth/password", `{"current_password":"third password 123","new_password":"fourth password 12","revoke_app_passwords":false}`, http.StatusNoContent)
	if n := appCount(t, ts, 2); n != 1 {
		t.Errorf("with revoke_app_passwords=false: %d", n)
	}
	pw = "fourth password 12"
	reader.mustDo("POST", "/api/v1/auth/password", `{"current_password":"fourth password 12","new_password":"fifth password 123","revoke_app_passwords":true}`, http.StatusNoContent)
	if n := appCount(t, ts, 2); n != 0 {
		t.Errorf("with revoke_app_passwords=true: %d", n)
	}
}

func TestSSOUserReauthWindow(t *testing.T) {
	ts, idp := newSSOServer(t, func(c *config.OIDC) { c.AdminGroup = "admins" })
	ts.admin()
	idp.groups = []string{"admins"}
	sso := ts.client()
	if to := idp.ssoSignIn(sso, "/api/v1/auth/oidc/login", fakeGrant{sub: "u-1", username: "boss"}); to != "/" {
		t.Fatalf("sign-in: %s", to)
	}
	var me struct {
		User struct {
			ID          int64
			Role        string
			HasPassword bool `json:"has_password"`
		}
	}
	json.Unmarshal(sso.mustDo("GET", "/api/v1/auth/me", "", 200).Body.Bytes(), &me)
	if me.User.Role != "admin" || me.User.HasPassword {
		t.Fatalf("account: %+v", me.User)
	}

	// Fresh sign-in: no password needed.
	sso.mustDo("POST", "/api/v1/users", `{"username":"kid","password":"kid password 123","role":"reader"}`, http.StatusCreated)
	sso.mustDo("POST", "/api/v1/auth/app-passwords", `{"kind":"opds","name":"x"}`, http.StatusCreated)

	// Old sign-in: asked to sign in again.
	if _, err := ts.db.Exec(`UPDATE sessions SET created_at = strftime('%Y-%m-%d %H:%M:%S', 'now', '-11 minutes')`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/v1/users", `{"username":"kid2","password":"kid password 123","role":"reader"}`},
		{"PUT", "/api/v1/users/3", `{"username":"kid","role":"librarian"}`},
		{"POST", "/api/v1/users/3/password", `{"password":"reset by the admin"}`},
		{"DELETE", "/api/v1/users/3/mfa", `{}`},
		{"POST", "/api/v1/auth/app-passwords", `{"kind":"opds","name":"y"}`},
	} {
		rec := sso.mustDo(c.method, c.path, c.body, http.StatusForbidden)
		if !strings.Contains(rec.Body.String(), `"reauth_required"`) {
			t.Errorf("%s %s: %s", c.method, c.path, rec.Body)
		}
	}
}
