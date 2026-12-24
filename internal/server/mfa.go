package server

import (
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/logsafe"
)

// Cookies that carry the id of a pending ceremony between two steps. They are only sent to the
// auth endpoints and live for a few minutes.
const (
	mfaCookie      = "tsundoku_mfa"
	webauthnCookie = "tsundoku_webauthn"
	ceremonyPath   = "/api/v1/auth"
)

func (a *authAPI) mfaPublicRoutes(r chi.Router) {
	r.Post("/auth/login/mfa", a.loginMFA)
	r.Post("/auth/login/mfa/passkey/begin", a.loginMFAPasskeyBegin)
	r.Post("/auth/login/mfa/passkey/finish", a.loginMFAPasskeyFinish)
	r.Post("/auth/passkey/begin", a.passkeyLoginBegin)
	r.Post("/auth/passkey/finish", a.passkeyLoginFinish)
}

func (a *authAPI) mfaUserRoutes(r chi.Router) {
	r.Get("/auth/mfa", a.mfaStatus)
	r.Post("/auth/totp", a.totpBegin)
	r.Post("/auth/totp/confirm", a.totpConfirm)
	r.Delete("/auth/totp", a.totpDisable)
	r.Post("/auth/recovery-codes", a.recoveryCodes)
	r.Get("/auth/passkeys", a.listPasskeys)
	r.Post("/auth/passkeys/begin", a.passkeyRegisterBegin)
	r.Post("/auth/passkeys/finish", a.passkeyRegisterFinish)
	r.Patch("/auth/passkeys/{id}", a.renamePasskey)
	r.Delete("/auth/passkeys/{id}", a.deletePasskey)
}

// ---- WebAuthn relying party ----

// relyingParty returns the WebAuthn configuration for the address the browser uses. Passkeys are
// bound to the host name (RP ID); WebAuthn needs HTTPS, except on localhost. Besides the web origin,
// the origins of the Android apps listed in assetlinks.json are accepted.
func (a *authAPI) relyingParty(r *http.Request) (*webauthn.WebAuthn, error) {
	u := a.publicURL
	if u == nil {
		scheme := "http"
		if isHTTPS(r) {
			scheme = "https"
		}
		u = &url.URL{Scheme: scheme, Host: r.Host}
	}
	origin := u.Scheme + "://" + u.Host
	if wa, ok := a.rps.Load(origin); ok {
		return wa.(*webauthn.WebAuthn), nil
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          u.Hostname(),
		RPDisplayName: "Tsundoku",
		RPOrigins:     []string{origin},
		// The Android app's web view reports the app, not the page, as the origin.
		RPOpaqueOrigins: a.androidOrigins,
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Enforce: true, Timeout: auth.CeremonyTTL},
			Registration: webauthn.TimeoutConfig{Enforce: true, Timeout: auth.CeremonyTTL},
		},
	})
	if err != nil {
		return nil, err
	}
	a.rps.Store(origin, wa)
	return wa, nil
}

// waUser adapts a user and their passkeys to the webauthn package.
type waUser struct {
	u      *auth.User
	handle []byte
	creds  []webauthn.Credential
}

func (w *waUser) WebAuthnID() []byte   { return w.handle }
func (w *waUser) WebAuthnName() string { return w.u.Username }
func (w *waUser) WebAuthnDisplayName() string {
	if w.u.DisplayName != nil {
		return *w.u.DisplayName
	}
	return w.u.Username
}
func (w *waUser) WebAuthnCredentials() []webauthn.Credential { return w.creds }

func (a *authAPI) loadWAUser(r *http.Request, u *auth.User) (*waUser, error) {
	handle, err := a.store.WebAuthnHandle(r.Context(), u.ID)
	if err != nil {
		return nil, err
	}
	creds, err := a.store.Credentials(r.Context(), u.ID)
	if err != nil {
		return nil, err
	}
	return &waUser{u: u, handle: handle, creds: creds}, nil
}

// ---- Ceremony cookies ----

func setCeremonyCookie(w http.ResponseWriter, r *http.Request, name, id string) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: id, Path: ceremonyPath, MaxAge: int(auth.CeremonyTTL.Seconds()),
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteStrictMode,
	})
}

func clearCeremonyCookie(w http.ResponseWriter, r *http.Request, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: ceremonyPath, MaxAge: -1,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteStrictMode})
}

func ceremonyID(r *http.Request, name string) string {
	if c, err := r.Cookie(name); err == nil {
		return c.Value
	}
	return ""
}

// ---- Login, step 2: second factor ----

type mfaMethods struct {
	TOTP     bool `json:"totp"`
	Passkey  bool `json:"passkey"`
	Recovery bool `json:"recovery"`
}

// startMFA is called after a correct password when the user has a second factor.
func (a *authAPI) startMFA(w http.ResponseWriter, r *http.Request, u *auth.User, m auth.MFAStatus, persistent bool) {
	id := a.ceremonies.Start(&auth.Ceremony{Kind: auth.CeremonyMFA, UserID: u.ID, Persistent: persistent})
	setCeremonyCookie(w, r, mfaCookie, id)
	writeJSON(w, http.StatusOK, map[string]any{
		"mfa_required": true,
		"methods":      mfaMethods{TOTP: m.TOTP, Passkey: m.Passkeys > 0, Recovery: m.RecoveryCodesLeft > 0},
	})
}

// pendingMFA returns the pending login, or answers 401 with code "mfa_expired".
func (a *authAPI) pendingMFA(w http.ResponseWriter, r *http.Request) (string, *auth.Ceremony, *auth.User) {
	id := ceremonyID(r, mfaCookie)
	c := a.ceremonies.Get(id, auth.CeremonyMFA)
	if c == nil {
		writeErrorCode(w, http.StatusUnauthorized, "mfa_expired", "the sign-in expired, please enter your password again")
		return "", nil, nil
	}
	u, err := a.store.User(r.Context(), c.UserID)
	if err != nil || u.Disabled {
		a.ceremonies.End(id)
		writeErrorCode(w, http.StatusUnauthorized, "mfa_expired", "the sign-in expired, please enter your password again")
		return "", nil, nil
	}
	return id, c, u
}

func (a *authAPI) finishMFA(w http.ResponseWriter, r *http.Request, id string, c *auth.Ceremony, u *auth.User) {
	a.ceremonies.End(id)
	a.guard.Succeed(u.Username, remoteIP(r))
	clearCeremonyCookie(w, r, mfaCookie)
	a.startSession(w, r, u, c.Persistent, http.StatusOK)
}

// loginMFA checks a TOTP or recovery code.
func (a *authAPI) loginMFA(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Method string `json:"method"` // "totp" or "recovery"
		Code   string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	id, c, u := a.pendingMFA(w, r)
	if c == nil {
		return
	}
	if wait := a.guard.Check(u.Username, remoteIP(r)); wait > 0 {
		throttled(w, wait)
		return
	}
	// Reserve the attempt before verifying, so parallel requests cannot exceed the limit.
	if !a.ceremonies.Attempt(id, auth.CeremonyMFA) {
		writeErrorCode(w, http.StatusUnauthorized, "mfa_expired", "the sign-in expired, please enter your password again")
		return
	}
	var ok bool
	var err error
	switch in.Method {
	case "totp":
		ok, err = a.store.VerifyTOTP(r.Context(), u.ID, in.Code)
	case "recovery":
		ok, err = a.store.UseRecoveryCode(r.Context(), u.ID, in.Code)
		if ok {
			slog.Info("recovery code used", "user", u.Username)
		}
	default:
		writeError(w, http.StatusBadRequest, "method must be totp or recovery")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		slog.Warn("second factor failed", "user", logsafe.String(u.Username), "method", logsafe.String(in.Method), "ip", remoteIP(r))
		a.guard.Fail(u.Username, remoteIP(r))
		writeErrorCode(w, http.StatusUnauthorized, "invalid_code", "invalid code")
		return
	}
	a.finishMFA(w, r, id, c, u)
}

func (a *authAPI) loginMFAPasskeyBegin(w http.ResponseWriter, r *http.Request) {
	_, c, u := a.pendingMFA(w, r)
	if c == nil {
		return
	}
	wa, wu, ok := a.rpAndUser(w, r, u)
	if !ok {
		return
	}
	if len(wu.creds) == 0 {
		writeError(w, http.StatusBadRequest, "no passkey registered")
		return
	}
	opts, session, err := wa.BeginLogin(wu, webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		serverError(w, err)
		return
	}
	a.ceremonies.SetWebAuthn(ceremonyID(r, mfaCookie), session)
	writeJSON(w, http.StatusOK, opts.Response)
}

func (a *authAPI) loginMFAPasskeyFinish(w http.ResponseWriter, r *http.Request) {
	id, c, u := a.pendingMFA(w, r)
	if c == nil {
		return
	}
	if wait := a.guard.Check(u.Username, remoteIP(r)); wait > 0 {
		throttled(w, wait)
		return
	}
	session := a.ceremonies.TakeWebAuthn(id) // one answer per challenge
	if session == nil {
		writeError(w, http.StatusBadRequest, "start the passkey step first")
		return
	}
	if !a.ceremonies.Attempt(id, auth.CeremonyMFA) {
		writeErrorCode(w, http.StatusUnauthorized, "mfa_expired", "the sign-in expired, please enter your password again")
		return
	}
	wa, wu, ok := a.rpAndUser(w, r, u)
	if !ok {
		return
	}
	cred, err := wa.FinishLogin(wu, *session, limitBody(w, r))
	if err == nil && cred.Authenticator.CloneWarning {
		err = errors.New("sign counter went backwards, the authenticator may be cloned")
	}
	if err != nil {
		slog.Warn("passkey as second factor failed", "user", u.Username, "ip", remoteIP(r), "err", err)
		a.guard.Fail(u.Username, remoteIP(r))
		writeErrorCode(w, http.StatusUnauthorized, "invalid_passkey", "the passkey could not be verified")
		return
	}
	if err := a.store.PasskeyUsed(r.Context(), u.ID, cred); err != nil {
		serverError(w, err)
		return
	}
	a.finishMFA(w, r, id, c, u)
}

func (a *authAPI) rpAndUser(w http.ResponseWriter, r *http.Request, u *auth.User) (*webauthn.WebAuthn, *waUser, bool) {
	wa, err := a.relyingParty(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "passkeys are not available at this address: "+err.Error())
		return nil, nil, false
	}
	wu, err := a.loadWAUser(r, u)
	if err != nil {
		serverError(w, err)
		return nil, nil, false
	}
	return wa, wu, true
}

// ---- Login with a passkey alone ----

// passkeyLoginBegin starts a sign-in with a discoverable passkey: the browser offers the user's
// passkeys for this site, with no username typed. A passkey with user verification (PIN,
// fingerprint, face) counts as two factors, so no further step follows.
func (a *authAPI) passkeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Remember *bool `json:"remember"`
	}
	if !decode(w, r, &in) {
		return
	}
	wa, err := a.relyingParty(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "passkeys are not available at this address: "+err.Error())
		return
	}
	opts, session, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		serverError(w, err)
		return
	}
	id := a.ceremonies.Start(&auth.Ceremony{
		Kind: auth.CeremonyPasskeyLogin, Persistent: in.Remember == nil || *in.Remember, WebAuthn: session,
	})
	setCeremonyCookie(w, r, webauthnCookie, id)
	writeJSON(w, http.StatusOK, opts.Response)
}

func (a *authAPI) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	if wait := a.guard.Allow(remoteIP(r)); wait > 0 {
		throttled(w, wait)
		return
	}
	c := a.ceremonies.Take(ceremonyID(r, webauthnCookie), auth.CeremonyPasskeyLogin)
	clearCeremonyCookie(w, r, webauthnCookie)
	if c == nil {
		writeErrorCode(w, http.StatusUnauthorized, "passkey_expired", "the passkey sign-in expired, please try again")
		return
	}
	wa, err := a.relyingParty(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var found *auth.User
	handler := func(_, userHandle []byte) (webauthn.User, error) {
		u, err := a.store.UserByWebAuthnHandle(r.Context(), userHandle)
		if err != nil {
			return nil, err
		}
		if u.Disabled {
			return nil, errors.New("account disabled")
		}
		wu, err := a.loadWAUser(r, u)
		if err != nil {
			return nil, err
		}
		found = u
		return wu, nil
	}
	_, cred, err := wa.FinishPasskeyLogin(handler, *c.WebAuthn, limitBody(w, r))
	if err == nil && cred.Authenticator.CloneWarning {
		err = errors.New("sign counter went backwards, the authenticator may be cloned")
	}
	if err != nil || found == nil {
		slog.Warn("passkey sign-in failed", "ip", remoteIP(r), "err", err)
		writeErrorCode(w, http.StatusUnauthorized, "invalid_passkey", "this passkey is not registered here")
		return
	}
	if err := a.store.PasskeyUsed(r.Context(), found.ID, cred); err != nil {
		serverError(w, err)
		return
	}
	slog.Info("signed in with passkey", "user", found.Username, "ip", remoteIP(r))
	a.startSession(w, r, found, c.Persistent, http.StatusOK)
}

// ---- Managing second factors (signed in) ----

// reauthWindow is how recent a sign-in must be to stand in for the password of an SSO account.
const reauthWindow = 10 * time.Minute

// requirePassword checks the current password before changes to sign-in methods, so that someone
// who only got hold of a session (an unlocked device, a stolen cookie) cannot add their own
// passkey or switch off the user's.
//
// Accounts created through single sign-on have no password. For them, the sign-in itself must be
// recent instead: within reauthWindow, else they are asked to sign in again (code
// "reauth_required").
func (a *authAPI) requirePassword(w http.ResponseWriter, r *http.Request, password string) bool {
	if u := currentUser(r); !u.HasPassword {
		if time.Since(currentSession(r).CreatedAt) < reauthWindow {
			return true
		}
		writeErrorCode(w, http.StatusForbidden, "reauth_required", "please sign in again to confirm it's you")
		return false
	}
	err := a.store.CheckCurrentPassword(r.Context(), a.guard, currentUser(r).ID, password, remoteIP(r))
	var te *auth.ThrottledError
	switch {
	case errors.As(err, &te):
		throttled(w, te.RetryAfter)
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeErrorCode(w, http.StatusForbidden, "wrong_password", "current password is wrong")
	case err != nil:
		serverError(w, err)
	default:
		return true
	}
	return false
}

func (a *authAPI) mfaStatus(w http.ResponseWriter, r *http.Request) {
	m, err := a.store.MFA(r.Context(), currentUser(r).ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (a *authAPI) totpBegin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"current_password"`
	}
	if !decode(w, r, &in) || !a.requirePassword(w, r, in.Password) {
		return
	}
	uri, secret, err := a.store.BeginTOTP(r.Context(), currentUser(r))
	if errors.Is(err, auth.ErrTOTPActive) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	png, err := qrcode.Encode(uri, qrcode.Medium, 256)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"uri":    uri,
		"secret": secret,
		"qr":     "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
	})
}

func (a *authAPI) totpConfirm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	codes, err := a.store.ConfirmTOTP(r.Context(), currentUser(r).ID, in.Code)
	switch {
	case errors.Is(err, auth.ErrInvalidCode):
		writeErrorCode(w, http.StatusBadRequest, "invalid_code", err.Error())
	case errors.Is(err, auth.ErrNoPendingTOTP), errors.Is(err, auth.ErrTOTPActive):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		serverError(w, err)
	default:
		slog.Info("authenticator app enabled", "user", currentUser(r).Username)
		writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
	}
}

func (a *authAPI) totpDisable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"current_password"`
	}
	if !decode(w, r, &in) || !a.requirePassword(w, r, in.Password) {
		return
	}
	switch err := a.store.DisableTOTP(r.Context(), currentUser(r).ID); {
	case errors.Is(err, auth.ErrNotFound):
		writeError(w, http.StatusNotFound, "no authenticator app is set up")
	case err != nil:
		serverError(w, err)
	default:
		slog.Info("authenticator app disabled", "user", currentUser(r).Username)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *authAPI) recoveryCodes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"current_password"`
	}
	if !decode(w, r, &in) || !a.requirePassword(w, r, in.Password) {
		return
	}
	codes, err := a.store.NewRecoveryCodes(r.Context(), currentUser(r).ID)
	if errors.Is(err, auth.ErrNoMFA) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

func (a *authAPI) listPasskeys(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.Passkeys(r.Context(), currentUser(r).ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func passkeyName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "Passkey"
	}
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

func (a *authAPI) passkeyRegisterBegin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"current_password"`
		Name     string `json:"name"`
	}
	if !decode(w, r, &in) || !a.requirePassword(w, r, in.Password) {
		return
	}
	u := currentUser(r)
	wa, wu, ok := a.rpAndUser(w, r, u)
	if !ok {
		return
	}
	exclude := make([]protocol.CredentialDescriptor, len(wu.creds))
	for i := range wu.creds {
		exclude[i] = wu.creds[i].Descriptor()
	}
	opts, session, err := wa.BeginRegistration(wu,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationPreferred,
		}),
		webauthn.WithExclusions(exclude),
		webauthn.WithExtensions(webauthn.WithExtensionCredProps()),
	)
	if err != nil {
		serverError(w, err)
		return
	}
	id := a.ceremonies.Start(&auth.Ceremony{
		Kind: auth.CeremonyPasskeyRegister, UserID: u.ID, Name: passkeyName(in.Name), WebAuthn: session,
	})
	setCeremonyCookie(w, r, webauthnCookie, id)
	writeJSON(w, http.StatusOK, opts.Response)
}

func (a *authAPI) passkeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	c := a.ceremonies.Take(ceremonyID(r, webauthnCookie), auth.CeremonyPasskeyRegister)
	clearCeremonyCookie(w, r, webauthnCookie)
	if c == nil || c.UserID != u.ID {
		writeErrorCode(w, http.StatusBadRequest, "passkey_expired", "the passkey registration expired, please try again")
		return
	}
	wa, wu, ok := a.rpAndUser(w, r, u)
	if !ok {
		return
	}
	cred, err := wa.FinishRegistration(wu, *c.WebAuthn, limitBody(w, r))
	if err != nil {
		slog.Warn("passkey registration failed", "user", u.Username, "err", err)
		writeErrorCode(w, http.StatusBadRequest, "invalid_passkey", "the passkey could not be registered")
		return
	}
	codes, err := a.store.AddPasskey(r.Context(), u.ID, c.Name, cred)
	if errors.Is(err, auth.ErrPasskeyDuplicate) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	slog.Info("passkey added", "user", u.Username, "name", c.Name)
	writeJSON(w, http.StatusCreated, map[string]any{"recovery_codes": codes})
}

func (a *authAPI) renamePasskey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch err := a.store.RenamePasskey(r.Context(), currentUser(r).ID, id, passkeyName(in.Name)); {
	case errors.Is(err, auth.ErrPasskeyNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil:
		serverError(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *authAPI) deletePasskey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Password string `json:"current_password"`
	}
	if !decode(w, r, &in) || !a.requirePassword(w, r, in.Password) {
		return
	}
	switch err := a.store.DeletePasskey(r.Context(), currentUser(r).ID, id); {
	case errors.Is(err, auth.ErrPasskeyNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil:
		serverError(w, err)
	default:
		slog.Info("passkey removed", "user", currentUser(r).Username)
		w.WriteHeader(http.StatusNoContent)
	}
}

// limitBody caps a WebAuthn response body; real ones are a few KiB.
func limitBody(w http.ResponseWriter, r *http.Request) *http.Request {
	r2 := r.Clone(r.Context())
	r2.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	return r2
}
