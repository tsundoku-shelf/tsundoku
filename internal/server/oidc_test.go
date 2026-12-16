package server

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"

	"github.com/tsundoku-shelf/tsundoku/internal/config"
)

// fakeIdP is a minimal OpenID Connect provider: discovery, JWKS, token and userinfo endpoints.
// The authorize step is skipped; tests read state, nonce and PKCE challenge from the redirect.
type fakeIdP struct {
	t      *testing.T
	srv    *httptest.Server
	key    *rsa.PrivateKey
	codes  map[string]fakeGrant // code -> what the token endpoint answers
	nonce  string               // overrides the nonce in the next ID token
	groups []string             // groups returned by userinfo (not in the ID token)
}

type fakeGrant struct {
	sub, username, name, email string
	nonce, challenge, redirect string
}

func newFakeIdP(t *testing.T) *fakeIdP {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idp := &fakeIdP{t: t, key: key, codes: map[string]fakeGrant{}}
	mux := http.NewServeMux()
	idp.srv = httptest.NewServer(mux)
	t.Cleanup(idp.srv.Close)
	iss := idp.srv.URL
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"issuer": iss, "authorization_endpoint": iss + "/authorize", "token_endpoint": iss + "/token",
			"jwks_uri": iss + "/jwks", "userinfo_endpoint": iss + "/userinfo",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		g, ok := idp.codes[r.PostForm.Get("code")]
		delete(idp.codes, r.PostForm.Get("code"))
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		id, secret, _ := r.BasicAuth()
		switch {
		case !ok, base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge,
			r.PostForm.Get("redirect_uri") != g.redirect, id != "tsundoku", secret != "s3cret":
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		nonce := g.nonce
		if idp.nonce != "" {
			nonce = idp.nonce
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": "at-" + g.sub, "token_type": "Bearer", "expires_in": 300,
			"id_token": idp.sign(map[string]any{
				"iss": iss, "sub": g.sub, "aud": "tsundoku", "nonce": nonce,
				"iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix(),
				"preferred_username": g.username, "name": g.name, "email": g.email,
			}),
		})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		sub := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer at-")
		json.NewEncoder(w).Encode(map[string]any{"sub": sub, "groups": idp.groups})
	})
	return idp
}

func (idp *fakeIdP) sign(claims map[string]any) string {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: idp.key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		idp.t.Fatal(err)
	}
	payload, _ := json.Marshal(claims)
	jws, err := signer.Sign(payload)
	if err != nil {
		idp.t.Fatal(err)
	}
	s, _ := jws.CompactSerialize()
	return s
}

func (idp *fakeIdP) config() *config.OIDC {
	return &config.OIDC{
		Issuer: idp.srv.URL, ClientID: "tsundoku", ClientSecret: "s3cret", Name: "Authelia",
		Scopes: []string{"openid", "profile", "email", "groups"}, GroupsClaim: "groups",
		AutoRegister: true, PasswordLogin: true,
	}
}

// ssoSignIn runs the browser's part: start at Tsundoku, "sign in" at the provider as the given
// account, and come back. It returns where Tsundoku finally redirects to.
func (idp *fakeIdP) ssoSignIn(c *client, start string, g fakeGrant) string {
	idp.t.Helper()
	var rec *httptest.ResponseRecorder
	if strings.HasPrefix(start, "POST ") {
		pw := adminPassword
		if c.password != "" {
			pw = c.password
		}
		rec = c.mustDo("POST", strings.TrimPrefix(start, "POST "), `{"current_password":"`+pw+`"}`, 200)
		var out struct{ URL string }
		json.Unmarshal(rec.Body.Bytes(), &out)
		return idp.callback(c, out.URL, g)
	}
	rec = c.mustDo("GET", start, "", http.StatusSeeOther)
	return idp.callback(c, rec.Header().Get("Location"), g)
}

func (idp *fakeIdP) callback(c *client, authorizeURL string, g fakeGrant) string {
	u, err := url.Parse(authorizeURL)
	if err != nil || !strings.HasPrefix(authorizeURL, idp.srv.URL+"/authorize") {
		idp.t.Fatalf("not sent to the provider: %q", authorizeURL)
	}
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("state") == "" {
		idp.t.Fatalf("authorize request lacks PKCE, nonce or state: %s", authorizeURL)
	}
	g.nonce, g.challenge, g.redirect = q.Get("nonce"), q.Get("code_challenge"), q.Get("redirect_uri")
	code := "code-" + g.sub + "-" + q.Get("state")[:6]
	idp.codes[code] = g
	cb, _ := url.Parse(g.redirect)
	rec := c.mustDo("GET", cb.Path+"?code="+code+"&state="+q.Get("state"), "", http.StatusSeeOther)
	return rec.Header().Get("Location")
}

func newSSOServer(t *testing.T, mutate func(*config.OIDC)) (*testServer, *fakeIdP) {
	idp := newFakeIdP(t)
	cfg := idp.config()
	if mutate != nil {
		mutate(cfg)
	}
	ts := newTestServer(t)
	// Same database and helpers; only the handler is rebuilt with single sign-on.
	ts.h = New(Deps{
		DB: ts.db, Dist: ts.dist(), Scans: ts.scans, DataDir: ts.data, Setup: ts.setup, Box: ts.box,
		OIDC: cfg, Guard: ts.guard, Now: func() time.Time { return ts.now },
	})
	return ts, idp
}

func TestSSOAutoRegisterAndRoles(t *testing.T) {
	ts, idp := newSSOServer(t, func(c *config.OIDC) { c.LibrarianGroup = "books"; c.AdminGroup = "admins" })

	// Before setup, single sign-on must not create the first account.
	if to := idp.ssoSignIn(ts.client(), "/api/v1/auth/oidc/login", fakeGrant{sub: "u-1", username: "alice"}); to != "/?sso_error=setup" {
		t.Fatalf("before setup: %s", to)
	}
	ts.admin()

	var st statusJSON
	json.Unmarshal(ts.client().mustDo("GET", "/api/v1/auth/status", "", 200).Body.Bytes(), &st)
	if st.SSO == nil || st.SSO.Name != "Authelia" || !st.PasswordLogin {
		t.Fatalf("status: %+v", st)
	}

	alice := ts.client()
	idp.groups = []string{"books"}
	if to := idp.ssoSignIn(alice, "/api/v1/auth/oidc/login", fakeGrant{sub: "u-1", username: "admin", name: "Alice", email: "alice@example.com"}); to != "/" {
		t.Fatalf("sign-in: %s", to)
	}
	var me struct {
		User struct {
			ID          int64
			Username    string
			Role        string
			HasPassword bool `json:"has_password"`
			SSO         bool
		}
	}
	json.Unmarshal(alice.mustDo("GET", "/api/v1/auth/me", "", 200).Body.Bytes(), &me)
	// "admin" is taken by the local admin, so the new account gets another name.
	if me.User.Username != "admin-2" || me.User.Role != "librarian" || me.User.HasPassword || !me.User.SSO {
		t.Fatalf("new account: %+v", me.User)
	}
	// No password, so password sign-in cannot reach this account.
	ts.client().mustDo("POST", "/api/v1/auth/login", `{"username":"admin-2","password":""}`, http.StatusUnauthorized)

	// The same provider account comes back to the same user; groups decide the role each time.
	idp.groups = nil
	again := ts.client()
	idp.ssoSignIn(again, "/api/v1/auth/oidc/login?remember=0", fakeGrant{sub: "u-1", username: "whatever"})
	json.Unmarshal(again.mustDo("GET", "/api/v1/auth/me", "", 200).Body.Bytes(), &me)
	if me.User.Username != "admin-2" || me.User.Role != "reader" {
		t.Fatalf("second sign-in: %+v", me.User)
	}

	// An SSO account can add a passkey or set a password right after signing in (recent sign-in
	// instead of the password), but cannot unlink its only way to sign in.
	var ids []struct{ ID int64 }
	json.Unmarshal(again.mustDo("GET", "/api/v1/auth/identities", "", 200).Body.Bytes(), &ids)
	again.mustDo("DELETE", "/api/v1/auth/identities/"+itoa(ids[0].ID), `{}`, http.StatusConflict)
	again.mustDo("POST", "/api/v1/auth/password", `{"new_password":"now with a password"}`, http.StatusNoContent)
	again.mustDo("DELETE", "/api/v1/auth/identities/"+itoa(ids[0].ID), `{"current_password":"now with a password"}`, http.StatusNoContent)
}

func TestSSORejectsTampering(t *testing.T) {
	ts, idp := newSSOServer(t, nil)
	ts.admin()
	c := ts.client()

	// Callback without the cookie of the browser that started the sign-in.
	rec := c.mustDo("GET", "/api/v1/auth/oidc/login", "", http.StatusSeeOther)
	u, _ := url.Parse(rec.Header().Get("Location"))
	state := u.Query().Get("state")
	if to := ts.client().mustDo("GET", "/api/v1/auth/oidc/callback?code=x&state="+state, "", http.StatusSeeOther).Header().Get("Location"); to != "/?sso_error=expired" {
		t.Errorf("foreign browser: %s", to)
	}
	// Wrong state.
	if to := c.mustDo("GET", "/api/v1/auth/oidc/callback?code=x&state=forged", "", http.StatusSeeOther).Header().Get("Location"); to != "/?sso_error=state" {
		t.Errorf("wrong state: %s", to)
	}
	// ID token with another nonce (replayed token).
	idp.nonce = "old-nonce"
	if to := idp.ssoSignIn(c, "/api/v1/auth/oidc/login", fakeGrant{sub: "u-9", username: "mallory"}); to != "/?sso_error=token" {
		t.Errorf("wrong nonce: %s", to)
	}
	idp.nonce = ""
	// The provider refused.
	rec = c.mustDo("GET", "/api/v1/auth/oidc/login", "", http.StatusSeeOther)
	u, _ = url.Parse(rec.Header().Get("Location"))
	if to := c.mustDo("GET", "/api/v1/auth/oidc/callback?error=access_denied&state="+u.Query().Get("state"), "", http.StatusSeeOther).Header().Get("Location"); to != "/?sso_error=denied" {
		t.Errorf("denied: %s", to)
	}
	c.mustDo("GET", "/api/v1/auth/me", "", http.StatusUnauthorized)
}

func TestSSOLinkExistingAccount(t *testing.T) {
	ts, idp := newSSOServer(t, func(c *config.OIDC) { c.AutoRegister = false })
	admin := ts.admin()

	if to := idp.ssoSignIn(ts.client(), "/api/v1/auth/oidc/login", fakeGrant{sub: "boss"}); to != "/?sso_error=no_account" {
		t.Fatalf("unknown account without auto-register: %s", to)
	}
	admin.mustDo("POST", "/api/v1/auth/oidc/link", `{"current_password":"wrong password"}`, http.StatusForbidden)
	if to := idp.ssoSignIn(admin, "POST /api/v1/auth/oidc/link", fakeGrant{sub: "boss"}); to != "/account?sso=linked" {
		t.Fatalf("link: %s", to)
	}
	c := ts.client()
	idp.ssoSignIn(c, "/api/v1/auth/oidc/login", fakeGrant{sub: "boss"})
	if rec := c.mustDo("GET", "/api/v1/auth/me", "", 200); !strings.Contains(rec.Body.String(), `"username":"admin"`) {
		t.Errorf("linked sign-in: %s", rec.Body)
	}

	// A provider account links to one user only.
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"bob","password":"bob password 1","role":"reader"}`, http.StatusCreated)
	bob := ts.login("bob", "bob password 1")
	if to := idp.ssoSignIn(bob, "POST /api/v1/auth/oidc/link", fakeGrant{sub: "boss"}); to != "/account?sso_error=taken" {
		t.Errorf("link taken: %s", to)
	}
}

func TestPasswordLoginCanBeDisabled(t *testing.T) {
	ts, _ := newSSOServer(t, func(c *config.OIDC) { c.PasswordLogin = false })
	// Setup still uses a password; afterwards only single sign-on and passkeys are offered.
	ts.admin()
	var st statusJSON
	json.Unmarshal(ts.client().mustDo("GET", "/api/v1/auth/status", "", 200).Body.Bytes(), &st)
	if st.PasswordLogin {
		t.Error("status still offers password sign-in")
	}
	rec := ts.client().do("POST", "/api/v1/auth/login", `{"username":"admin","password":"`+adminPassword+`"}`)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "password_disabled") {
		t.Errorf("password login: %d %s", rec.Code, rec.Body)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
