package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
)

func TestTOTPLogin(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()

	admin.mustDo("POST", "/api/v1/auth/totp", `{"current_password":"wrong password"}`, http.StatusForbidden)
	var setup struct{ URI, Secret, QR string }
	json.Unmarshal(admin.mustDo("POST", "/api/v1/auth/totp", `{"current_password":"`+adminPassword+`"}`, 200).Body.Bytes(), &setup)
	if !strings.HasPrefix(setup.QR, "data:image/png;base64,") {
		t.Fatalf("setup: %+v", setup)
	}
	if u, _ := url.Parse(setup.URI); u.Query().Get("secret") != setup.Secret {
		t.Errorf("uri and secret differ: %s", setup.URI)
	}
	code := func() string {
		c, err := auth.TOTPCode(setup.Secret, ts.now)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	admin.mustDo("POST", "/api/v1/auth/totp/confirm", `{"code":"000000"}`, http.StatusBadRequest)
	var confirmed struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	json.Unmarshal(admin.mustDo("POST", "/api/v1/auth/totp/confirm", `{"code":"`+code()+`"}`, 200).Body.Bytes(), &confirmed)
	if len(confirmed.RecoveryCodes) != 10 {
		t.Fatalf("recovery codes: %v", confirmed.RecoveryCodes)
	}
	// The secret is stored encrypted.
	var sealed []byte
	ts.db.QueryRow(`SELECT secret FROM totp`).Scan(&sealed)
	if strings.Contains(string(sealed), setup.Secret) || len(sealed) < 30 {
		t.Error("TOTP secret not encrypted")
	}

	// Password alone is no longer enough.
	c := ts.client()
	rec := c.mustDo("POST", "/api/v1/auth/login", `{"username":"admin","password":"`+adminPassword+`"}`, 200)
	if !strings.Contains(rec.Body.String(), `"mfa_required":true`) || !strings.Contains(rec.Body.String(), `"totp":true`) {
		t.Fatalf("login: %s", rec.Body)
	}
	c.mustDo("GET", "/api/v1/auth/me", "", http.StatusUnauthorized)
	c.mustDo("POST", "/api/v1/auth/login/mfa", `{"method":"totp","code":"000000"}`, http.StatusUnauthorized)

	ts.now = ts.now.Add(30 * time.Second) // the code used for confirming cannot be used again
	c.mustDo("POST", "/api/v1/auth/login/mfa", `{"method":"totp","code":"`+code()+`"}`, http.StatusOK)
	c.mustDo("GET", "/api/v1/auth/me", "", http.StatusOK)

	// The same code does not work twice.
	c2 := ts.client()
	c2.mustDo("POST", "/api/v1/auth/login", `{"username":"admin","password":"`+adminPassword+`"}`, 200)
	c2.mustDo("POST", "/api/v1/auth/login/mfa", `{"method":"totp","code":"`+code()+`"}`, http.StatusUnauthorized)

	// A recovery code works once, in any spelling.
	rc := strings.ToLower(strings.ReplaceAll(confirmed.RecoveryCodes[3], "-", " "))
	c2.mustDo("POST", "/api/v1/auth/login/mfa", `{"method":"recovery","code":"`+rc+`"}`, http.StatusOK)
	c3 := ts.client()
	c3.mustDo("POST", "/api/v1/auth/login", `{"username":"admin","password":"`+adminPassword+`"}`, 200)
	c3.mustDo("POST", "/api/v1/auth/login/mfa", `{"method":"recovery","code":"`+rc+`"}`, http.StatusUnauthorized)

	var st auth.MFAStatus
	json.Unmarshal(c.mustDo("GET", "/api/v1/auth/mfa", "", 200).Body.Bytes(), &st)
	if !st.TOTP || st.RecoveryCodesLeft != 9 {
		t.Errorf("status: %+v", st)
	}

	// Without the pending-login cookie, codes are not accepted at all.
	ts.client().mustDo("POST", "/api/v1/auth/login/mfa", `{"method":"totp","code":"`+code()+`"}`, http.StatusUnauthorized)

	// Turning the app off needs the password and removes the recovery codes.
	c.mustDo("DELETE", "/api/v1/auth/totp", `{"current_password":"`+adminPassword+`"}`, http.StatusNoContent)
	json.Unmarshal(c.mustDo("GET", "/api/v1/auth/mfa", "", 200).Body.Bytes(), &st)
	if st.TOTP || st.RecoveryCodesLeft != 0 {
		t.Errorf("after disabling: %+v", st)
	}
	rec = ts.client().mustDo("POST", "/api/v1/auth/login", `{"username":"admin","password":"`+adminPassword+`"}`, 200)
	if strings.Contains(rec.Body.String(), "mfa_required") {
		t.Error("second factor still asked for")
	}
}

func TestMFAWrongCodesEndLogin(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	var setup struct{ Secret string }
	json.Unmarshal(admin.mustDo("POST", "/api/v1/auth/totp", `{"current_password":"`+adminPassword+`"}`, 200).Body.Bytes(), &setup)
	code, _ := auth.TOTPCode(setup.Secret, ts.now)
	admin.mustDo("POST", "/api/v1/auth/totp/confirm", `{"code":"`+code+`"}`, 200)
	ts.now = ts.now.Add(time.Minute)

	c := ts.client()
	c.mustDo("POST", "/api/v1/auth/login", `{"username":"admin","password":"`+adminPassword+`"}`, 200)
	for range 5 {
		c.mustDo("POST", "/api/v1/auth/login/mfa", `{"method":"totp","code":"123456"}`, http.StatusUnauthorized)
	}
	// After 5 wrong codes the pending login is gone; the password has to be entered again.
	code, _ = auth.TOTPCode(setup.Secret, ts.now)
	rec := c.do("POST", "/api/v1/auth/login/mfa", `{"method":"totp","code":"`+code+`"}`)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "mfa_expired") {
		t.Errorf("after 5 wrong codes: %d %s", rec.Code, rec.Body)
	}
}

func TestAdminResetsMFA(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	admin.mustDo("POST", "/api/v1/users", `{"current_password":"correct horse battery","username":"reader","password":"reader password","role":"reader"}`, http.StatusCreated)
	reader := ts.login("reader", "reader password")
	var setup struct{ Secret string }
	json.Unmarshal(reader.mustDo("POST", "/api/v1/auth/totp", `{"current_password":"reader password"}`, 200).Body.Bytes(), &setup)
	code, _ := auth.TOTPCode(setup.Secret, ts.now)
	reader.mustDo("POST", "/api/v1/auth/totp/confirm", `{"code":"`+code+`"}`, 200)

	if rec := admin.mustDo("GET", "/api/v1/users/2", "", 200); !strings.Contains(rec.Body.String(), `"mfa_enabled":true`) {
		t.Errorf("user: %s", rec.Body)
	}
	reader.mustDo("DELETE", "/api/v1/users/2/mfa", "", http.StatusForbidden)
	admin.mustDo("DELETE", "/api/v1/users/2/mfa", `{"current_password":"correct horse battery"}`, http.StatusNoContent)
	ts.login("reader", "reader password") // no second factor asked any more
}

func TestPasskeyEndpointsNeedCeremony(t *testing.T) {
	ts := newTestServer(t)
	admin := ts.admin()
	admin.mustDo("POST", "/api/v1/auth/passkeys/begin", `{"current_password":"nope nope nope"}`, http.StatusForbidden)
	rec := admin.mustDo("POST", "/api/v1/auth/passkeys/begin", `{"current_password":"`+adminPassword+`","name":"Laptop"}`, 200)
	var opts struct {
		Challenge string
		RP        struct{ ID string } `json:"rp"`
		User      struct{ ID string }
	}
	json.Unmarshal(rec.Body.Bytes(), &opts)
	if opts.Challenge == "" || opts.RP.ID != "example.com" || opts.User.ID == "" {
		t.Errorf("creation options: %s", rec.Body)
	}
	// Finishing without the ceremony cookie, or with garbage, fails cleanly.
	ts.client().mustDo("POST", "/api/v1/auth/passkey/finish", `{}`, http.StatusUnauthorized)
	admin.mustDo("POST", "/api/v1/auth/passkeys/finish", `{"id":"x"}`, http.StatusBadRequest)
	admin.mustDo("POST", "/api/v1/auth/passkeys/finish", `{"id":"x"}`, http.StatusBadRequest) // ceremony used up

	rec = ts.client().mustDo("POST", "/api/v1/auth/passkey/begin", `{}`, 200)
	if !strings.Contains(rec.Body.String(), `"userVerification":"required"`) {
		t.Errorf("login options: %s", rec.Body)
	}
}

// enableTOTP turns on TOTP for the admin and returns the secret. The clock is moved on so that the
// code used for confirming is not accepted again.
func enableTOTP(t *testing.T, ts *testServer) string {
	t.Helper()
	var setup struct{ Secret string }
	admin := ts.admin()
	json.Unmarshal(admin.mustDo("POST", "/api/v1/auth/totp", `{"current_password":"`+adminPassword+`"}`, 200).Body.Bytes(), &setup)
	code, _ := auth.TOTPCode(setup.Secret, ts.now)
	admin.mustDo("POST", "/api/v1/auth/totp/confirm", `{"code":"`+code+`"}`, 200)
	ts.now = ts.now.Add(time.Minute)
	return setup.Secret
}

const adminLoginBody = `{"username":"admin","password":"` + adminPassword + `"}`

func TestMFAFailuresSurvivePasswordLogin(t *testing.T) {
	ts := newTestServer(t)
	enableTOTP(t, ts)

	// Guessing codes, then entering the password again for a fresh ceremony, must not reset the
	// failure counter: the account gets throttled in the end.
	throttledAt := 0
	for i := range 4 {
		c := ts.client()
		rec := c.do("POST", "/api/v1/auth/login", adminLoginBody)
		if rec.Code == http.StatusTooManyRequests {
			throttledAt = i
			break
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("login %d: %d %s", i, rec.Code, rec.Body)
		}
		for range 5 {
			rec := c.do("POST", "/api/v1/auth/login/mfa", `{"method":"totp","code":"123456"}`)
			if rec.Code == http.StatusTooManyRequests {
				throttledAt = i + 1
				break
			}
		}
		if throttledAt > 0 {
			break
		}
	}
	if throttledAt == 0 {
		t.Fatal("repeated password logins and wrong codes were never throttled")
	}
	// Even the right password is refused while the lock lasts.
	ts.client().mustDo("POST", "/api/v1/auth/login", adminLoginBody, http.StatusTooManyRequests)
}

func TestMFASuccessResetsFailures(t *testing.T) {
	ts := newTestServer(t)
	secret := enableTOTP(t, ts)

	c := ts.client()
	c.mustDo("POST", "/api/v1/auth/login", adminLoginBody, 200)
	for range 4 {
		c.mustDo("POST", "/api/v1/auth/login/mfa", `{"method":"totp","code":"123456"}`, http.StatusUnauthorized)
	}
	code, _ := auth.TOTPCode(secret, ts.now)
	c.mustDo("POST", "/api/v1/auth/login/mfa", `{"method":"totp","code":"`+code+`"}`, http.StatusOK)

	// With the counter reset, five more wrong codes are all answered with 401, not 429.
	c2 := ts.client()
	c2.mustDo("POST", "/api/v1/auth/login", adminLoginBody, 200)
	for range 5 {
		c2.mustDo("POST", "/api/v1/auth/login/mfa", `{"method":"totp","code":"123456"}`, http.StatusUnauthorized)
	}
}

func TestPasswordLoginResetsFailures(t *testing.T) {
	ts := newTestServer(t)
	ts.admin()
	for range 4 {
		ts.client().mustDo("POST", "/api/v1/auth/login", `{"username":"admin","password":"wrong"}`, http.StatusUnauthorized)
	}
	ts.client().mustDo("POST", "/api/v1/auth/login", adminLoginBody, 200)
	for range 5 {
		ts.client().mustDo("POST", "/api/v1/auth/login", `{"username":"admin","password":"wrong"}`, http.StatusUnauthorized)
	}
}

func TestLoginLockoutDoesNotAffectOtherAddresses(t *testing.T) {
	ts := newTestServer(t)
	ts.admin()
	post := func(addr, body string) int {
		req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(body))
		req.RemoteAddr = addr
		rec := httptest.NewRecorder()
		ts.h.ServeHTTP(rec, req)
		return rec.Code
	}
	for range 10 {
		post("203.0.113.9:1000", `{"username":"admin","password":"wrong"}`)
	}
	if got := post("203.0.113.9:1000", adminLoginBody); got != http.StatusTooManyRequests {
		t.Errorf("attacker address: got %d", got)
	}
	if got := post("198.51.100.7:1000", adminLoginBody); got != http.StatusOK {
		t.Errorf("real user from another address: got %d", got)
	}
}
