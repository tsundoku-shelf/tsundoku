package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/logsafe"
)

// Session cookie names. Over HTTPS the __Host- prefix makes the browser insist on Secure, Path=/
// and no Domain, so neither a subdomain nor a plain-HTTP page can set or overwrite the cookie.
const (
	cookieSecure   = "__Host-tsundoku_session"
	cookieInsecure = "tsundoku_session"
)

// authAPI serves login, logout, first-time setup and the signed-in user's own account.
type authAPI struct {
	store      *auth.Store
	guard      *auth.Guard
	setup      *auth.SetupToken
	setupMu    sync.Mutex
	ceremonies *auth.Ceremonies
	publicURL  *url.URL
	dataDir    string   // avatars live in <dataDir>/avatars
	rps        sync.Map // origin -> *webauthn.WebAuthn
	// passwordLogin is false when single sign-on replaces password sign-in.
	passwordLogin bool
	ssoName       string // label of the single sign-on button; empty without SSO
	// ssoSessionTTL caps sessions of SSO sign-ins and of passkey sign-ins of SSO-only accounts,
	// so that revocation at the provider takes effect. Zero without SSO.
	ssoSessionTTL time.Duration
}

func (a *authAPI) publicRoutes(r chi.Router) {
	r.Get("/auth/status", a.status)
	r.Post("/auth/setup", a.doSetup)
	r.Post("/auth/login", a.login)
	r.Post("/auth/logout", a.logout)
	a.mfaPublicRoutes(r)
}

func (a *authAPI) userRoutes(r chi.Router) {
	r.Get("/auth/me", a.me)
	r.Patch("/auth/me", a.updateMe)
	r.Post("/auth/me/avatar", a.uploadAvatar)
	r.Get("/users/{id}/avatar", a.avatar)
	r.Post("/auth/password", a.changePassword)
	r.Get("/auth/sessions", a.listSessions)
	r.Delete("/auth/sessions", a.deleteOtherSessions)
	r.Delete("/auth/sessions/{id}", a.deleteSession)
	a.appPasswordRoutes(r)
	a.mfaUserRoutes(r)
}

// session resolves the session cookie, if any, and puts the user into the request context.
// It never rejects a request; requireUser and requireRole do that.
func (a *authAPI) session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := sessionToken(r)
		if token == "" {
			next.ServeHTTP(w, r)
			return
		}
		sess, u, refreshed, err := a.store.Authenticate(r.Context(), token, remoteIP(r))
		if err != nil {
			if !errors.Is(err, auth.ErrNoSession) {
				serverError(w, err)
				return
			}
			clearSessionCookie(w, r) // stale cookie: drop it so the app shows the login page
			next.ServeHTTP(w, r)
			return
		}
		if refreshed && sess.Persistent {
			setSessionCookie(w, r, token, sess)
		}
		next.ServeHTTP(w, r.WithContext(withUser(r.Context(), u, sess)))
	})
}

func sessionToken(r *http.Request) string {
	for _, name := range []string{cookieSecure, cookieInsecure} {
		if c, err := r.Cookie(name); err == nil && c.Value != "" {
			return c.Value
		}
	}
	return ""
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, s *auth.Session) {
	c := &http.Cookie{
		Name:     cookieInsecure,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	if isHTTPS(r) {
		c.Name, c.Secure = cookieSecure, true
	}
	if s.Persistent {
		c.Expires = s.ExpiresAt
		c.MaxAge = int(math.Ceil(time.Until(s.ExpiresAt).Seconds()))
	}
	http.SetCookie(w, c)
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	for _, name := range []string{cookieSecure, cookieInsecure} {
		if _, err := r.Cookie(name); err != nil {
			continue
		}
		http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
			Secure: name == cookieSecure, SameSite: http.SameSiteLaxMode})
	}
}

type statusJSON struct {
	SetupRequired     bool       `json:"setup_required"`
	User              *auth.User `json:"user"`
	PasswordMinLength int        `json:"password_min_length"`
	PasswordLogin     bool       `json:"password_login"`
	SSO               *ssoJSON   `json:"sso"`
}

type ssoJSON struct {
	Name string `json:"name"`
}

func (a *authAPI) status(w http.ResponseWriter, r *http.Request) {
	has, err := a.store.HasUsers(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	var sso *ssoJSON
	if a.ssoName != "" {
		sso = &ssoJSON{Name: a.ssoName}
	}
	writeJSON(w, http.StatusOK, statusJSON{
		SetupRequired: !has, User: currentUser(r), PasswordMinLength: auth.MinPasswordLength,
		PasswordLogin: a.passwordLogin || !has, SSO: sso,
	})
}

func (a *authAPI) doSetup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token       string `json:"token"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if wait := a.guard.Allow(remoteIP(r)); wait > 0 {
		throttled(w, wait)
		return
	}
	a.setupMu.Lock()
	defer a.setupMu.Unlock()
	has, err := a.store.HasUsers(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if has {
		writeError(w, http.StatusConflict, "setup is already done")
		return
	}
	if !a.setup.Check(in.Token) {
		writeError(w, http.StatusForbidden, "wrong setup token; it is printed in the server log")
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if err := auth.CheckPassword(in.Password, in.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u, err := a.store.CreateUser(r.Context(), auth.NewUser{
		Username: in.Username, DisplayName: optString(in.DisplayName), Password: in.Password, Role: auth.RoleAdmin,
	})
	if err != nil {
		userError(w, err)
		return
	}
	a.setup.Clear()
	slog.Info("first admin account created", "user", u.Username)
	a.startSession(w, r, u, true, http.StatusCreated)
}

func (a *authAPI) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Remember *bool  `json:"remember"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !a.passwordLogin {
		writeErrorCode(w, http.StatusForbidden, "password_disabled", "sign-in with a password is turned off; use single sign-on")
		return
	}
	u, err := a.store.Login(r.Context(), a.guard, in.Username, in.Password, remoteIP(r))
	var te *auth.ThrottledError
	switch {
	case errors.As(err, &te):
		slog.Warn("login throttled", "user", logsafe.String(in.Username), "ip", remoteIP(r))
		throttled(w, te.RetryAfter)
		return
	case errors.Is(err, auth.ErrInvalidCredentials):
		slog.Warn("login failed", "user", logsafe.String(in.Username), "ip", remoteIP(r))
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	case err != nil:
		serverError(w, err)
		return
	}
	persistent := in.Remember == nil || *in.Remember
	m, err := a.store.MFA(r.Context(), u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if m.Enabled() {
		a.startMFA(w, r, u, m, persistent)
		return
	}
	// Password-only login is complete; with a second factor the counter is reset in finishMFA.
	a.guard.Succeed(u.Username, remoteIP(r))
	a.startSession(w, r, u, persistent, http.StatusOK)
}

// startSession signs the user in. Any session the browser had before is ended, so a token planted
// before login (session fixation) is useless.
func (a *authAPI) startSession(w http.ResponseWriter, r *http.Request, u *auth.User, persistent bool, status int) {
	if err := a.newSession(w, r, u, persistent, a.sessionCap(r, u)); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, status, map[string]any{"user": u})
}

// sessionCap returns the lifetime cap for a password or second-factor sign-in: none, except for
// SSO-only accounts (no local password), whose passkeys must not outlive revocation at the provider.
func (a *authAPI) sessionCap(r *http.Request, u *auth.User) time.Duration {
	if a.ssoSessionTTL <= 0 {
		return 0
	}
	only, err := a.store.IsSSOOnly(r.Context(), u)
	if err != nil {
		return a.ssoSessionTTL // fail closed
	}
	if only {
		return a.ssoSessionTTL
	}
	return 0
}

// newSession ends the browser's previous session, if any, and sets the cookie for a new one.
// maxLifetime > 0 caps the session's total lifetime (see Store.CreateSessionMax).
func (a *authAPI) newSession(w http.ResponseWriter, r *http.Request, u *auth.User, persistent bool, maxLifetime time.Duration) error {
	if s := currentSession(r); s != nil {
		_, _ = a.store.DeleteSession(r.Context(), s.UserID, s.ID)
	}
	token, sess, err := a.store.CreateSessionMax(r.Context(), u.ID, persistent, r.UserAgent(), remoteIP(r), maxLifetime)
	if err != nil {
		return err
	}
	setSessionCookie(w, r, token, sess)
	return nil
}

func (a *authAPI) logout(w http.ResponseWriter, r *http.Request) {
	if s := currentSession(r); s != nil {
		if _, err := a.store.DeleteSession(r.Context(), s.UserID, s.ID); err != nil {
			serverError(w, err)
			return
		}
	}
	clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (a *authAPI) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"user": currentUser(r)})
}

// themePattern is the shape of a theme id; the server does not know which themes exist.
var themePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// sectionPattern is the shape of a home page section id; the server does not know which exist.
var sectionPattern = regexp.MustCompile(`^[a-z][a-z-]{0,31}$`)

const maxHiddenSections = 32

// updateMe changes the fields of the signed-in user's profile that are present in the body.
func (a *authAPI) updateMe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DisplayName *string   `json:"display_name"`
		Theme       *string   `json:"theme"`
		ColorMode   *string   `json:"color_mode"`  // "system", "light" or "dark"
		Avatar      *string   `json:"avatar"`      // "" or a built-in motif; uploads go to POST /auth/me/avatar
		HomeHidden  *[]string `json:"home_hidden"` // replaces the hidden home page sections
	}
	if !decode(w, r, &in) {
		return
	}
	if in.DisplayName != nil && len(*in.DisplayName) > 128 {
		writeError(w, http.StatusBadRequest, "display name is too long")
		return
	}
	if in.Theme != nil && !themePattern.MatchString(*in.Theme) {
		writeError(w, http.StatusBadRequest, "invalid theme")
		return
	}
	if in.ColorMode != nil && !slices.Contains(auth.ColorModes, *in.ColorMode) {
		writeError(w, http.StatusBadRequest, "invalid color mode")
		return
	}
	if in.Avatar != nil && *in.Avatar != "" && !motifPattern.MatchString(*in.Avatar) {
		writeError(w, http.StatusBadRequest, "invalid avatar")
		return
	}
	var hidden []string
	if in.HomeHidden != nil {
		valid := len(*in.HomeHidden) <= maxHiddenSections
		for _, id := range *in.HomeHidden {
			valid = valid && sectionPattern.MatchString(id)
			if !slices.Contains(hidden, id) {
				hidden = append(hidden, id)
			}
		}
		if !valid {
			writeError(w, http.StatusBadRequest, "invalid home_hidden")
			return
		}
	}
	u := currentUser(r)
	if in.HomeHidden != nil {
		if err := a.store.SetHomeHidden(r.Context(), u.ID, hidden); err != nil {
			serverError(w, err)
			return
		}
	}
	if in.Avatar != nil {
		if err := a.store.SetAvatar(r.Context(), u.ID, *in.Avatar); err != nil {
			serverError(w, err)
			return
		}
		removeAvatarFile(a.dataDir, u.ID)
	}
	if in.DisplayName != nil {
		if err := a.store.SetDisplayName(r.Context(), u.ID, optString(*in.DisplayName)); err != nil {
			serverError(w, err)
			return
		}
	}
	if in.Theme != nil {
		if err := a.store.SetTheme(r.Context(), u.ID, *in.Theme); err != nil {
			serverError(w, err)
			return
		}
	}
	if in.ColorMode != nil {
		if err := a.store.SetColorMode(r.Context(), u.ID, *in.ColorMode); err != nil {
			serverError(w, err)
			return
		}
	}
	u, err := a.store.User(r.Context(), u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

// changePassword needs the current password, and ends all other sessions of the user. App
// passwords are revoked too unless revoke_app_passwords is false.
func (a *authAPI) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
		// RevokeAppPasswords deletes the app passwords (OPDS, Kobo); true when omitted.
		RevokeAppPasswords *bool `json:"revoke_app_passwords"`
	}
	if !decode(w, r, &in) {
		return
	}
	u := currentUser(r)
	if !a.requirePassword(w, r, in.Current) {
		return
	}
	if err := auth.CheckPassword(in.New, u.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.store.SetPassword(r.Context(), u.ID, in.New, currentSession(r).ID, in.RevokeAppPasswords == nil || *in.RevokeAppPasswords); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *authAPI) listSessions(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.Sessions(r.Context(), currentUser(r).ID)
	if err != nil {
		serverError(w, err)
		return
	}
	cur := currentSession(r)
	for _, s := range list {
		s.Current = s.ID == cur.ID
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *authAPI) deleteSession(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	found, err := a.store.DeleteSession(r.Context(), currentUser(r).ID, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	if id == currentSession(r).ID {
		clearSessionCookie(w, r)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *authAPI) deleteOtherSessions(w http.ResponseWriter, r *http.Request) {
	if err := a.store.DeleteSessions(r.Context(), currentUser(r).ID, currentSession(r).ID); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// decode reads a JSON body of at most 64 KiB into v, answering 400 on errors.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return false
	}
	return true
}

func throttled(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
	writeError(w, http.StatusTooManyRequests, auth.ErrThrottled.Error())
}

func optString(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// userError maps validation errors from the auth package to 4xx answers.
func userError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrUserNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, auth.ErrUsernameTaken), errors.Is(err, auth.ErrLastAdmin):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, auth.ErrInvalidUsername), errors.Is(err, auth.ErrInvalidAppPassword):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		serverError(w, err)
	}
}
