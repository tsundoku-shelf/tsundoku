package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"golang.org/x/oauth2"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
	"github.com/tsundoku-shelf/tsundoku/internal/config"
	"github.com/tsundoku-shelf/tsundoku/internal/logsafe"
)

const (
	oidcCookie   = "tsundoku_oidc"
	oidcPath     = "/api/v1/auth/oidc"
	oidcCallback = oidcPath + "/callback"
	// oidcTTL is how long the user may take at the provider (typing a password, a second factor).
	oidcTTL = 10 * time.Minute
)

// ssoAPI signs users in through an OpenID Connect provider with the authorization code flow,
// PKCE (S256), state and nonce. The provider's ID token is verified (signature, issuer, audience,
// expiry, nonce); the account is identified by issuer and "sub", never by e-mail.
type ssoAPI struct {
	cfg        *config.OIDC
	authn      *authAPI
	httpClient *http.Client // for tests; nil uses the default client

	mu       sync.Mutex
	provider *oidc.Provider
}

func (s *ssoAPI) publicRoutes(r chi.Router) {
	r.Get("/auth/oidc/login", s.login)
	r.Get("/auth/oidc/callback", s.callback)
}

func (s *ssoAPI) userRoutes(r chi.Router) {
	r.Post("/auth/oidc/link", s.link)
	r.Get("/auth/identities", s.identities)
	r.Delete("/auth/identities/{id}", s.unlink)
}

func (s *ssoAPI) ctx(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	if s.httpClient != nil {
		ctx = oidc.ClientContext(ctx, s.httpClient)
	}
	return ctx, cancel
}

// getProvider loads the provider's discovery document on first use, so Tsundoku starts even
// while the provider is down, and retries on the next sign-in if loading failed.
func (s *ssoAPI) getProvider(ctx context.Context) (*oidc.Provider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.provider != nil {
		return s.provider, nil
	}
	p, err := oidc.NewProvider(ctx, s.cfg.Issuer)
	if err != nil {
		return nil, err
	}
	s.provider = p
	return p, nil
}

func (s *ssoAPI) oauth(r *http.Request, p *oidc.Provider) *oauth2.Config {
	base := s.authn.publicURL
	if base == nil {
		scheme := "http"
		if isHTTPS(r) {
			scheme = "https"
		}
		base = &url.URL{Scheme: scheme, Host: r.Host}
	}
	return &oauth2.Config{
		ClientID:     s.cfg.ClientID,
		ClientSecret: s.cfg.ClientSecret,
		Endpoint:     p.Endpoint(),
		RedirectURL:  base.Scheme + "://" + base.Host + oidcCallback,
		Scopes:       s.cfg.Scopes,
	}
}

// begin creates the ceremony, sets its cookie and returns the provider URL to send the browser to.
func (s *ssoAPI) begin(w http.ResponseWriter, r *http.Request, c *auth.Ceremony) (string, error) {
	ctx, cancel := s.ctx(r.Context())
	defer cancel()
	p, err := s.getProvider(ctx)
	if err != nil {
		return "", err
	}
	c.Kind, c.TTL = auth.CeremonyOIDC, oidcTTL
	c.State, c.Nonce, c.Verifier = rand.Text(), rand.Text(), oauth2.GenerateVerifier()
	id := s.authn.ceremonies.Start(c)
	// SameSite=Lax: the provider sends the browser back with a top-level GET, which Lax allows.
	http.SetCookie(w, &http.Cookie{
		Name: oidcCookie, Value: id, Path: oidcPath, MaxAge: int(oidcTTL.Seconds()),
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
	return s.oauth(r, p).AuthCodeURL(c.State, oidc.Nonce(c.Nonce), oauth2.S256ChallengeOption(c.Verifier)), nil
}

// login sends the browser to the provider. It is a plain link, so it works without JavaScript.
func (s *ssoAPI) login(w http.ResponseWriter, r *http.Request) {
	to, err := s.begin(w, r, &auth.Ceremony{Persistent: r.URL.Query().Get("remember") != "0"})
	if err != nil {
		slog.Error("single sign-on provider unavailable", "issuer", s.cfg.Issuer, "err", err)
		http.Redirect(w, r, "/?sso_error=unavailable", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// link starts linking the signed-in user to an account at the provider. It needs the current
// password, so a stolen session cannot be turned into a permanent way in.
func (s *ssoAPI) link(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"current_password"`
	}
	if !decode(w, r, &in) || !s.authn.requirePassword(w, r, in.Password) {
		return
	}
	to, err := s.begin(w, r, &auth.Ceremony{UserID: currentUser(r).ID})
	if err != nil {
		slog.Error("single sign-on provider unavailable", "issuer", s.cfg.Issuer, "err", err)
		writeErrorCode(w, http.StatusBadGateway, "sso_unavailable", "the sign-on provider cannot be reached")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": to})
}

type oidcClaims struct {
	Subject           string `json:"sub"`
	Email             string `json:"email"`
	PreferredUsername string `json:"preferred_username"`
	Name              string `json:"name"`
	Nonce             string `json:"nonce"`
}

// callback is where the provider sends the browser back. Every outcome ends in a redirect to the
// app, with ?sso_error=<code> on failure.
func (s *ssoAPI) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	c := s.authn.ceremonies.Take(ceremonyID(r, oidcCookie), auth.CeremonyOIDC)
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: "", Path: oidcPath, MaxAge: -1,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode})
	back := "/"
	if c != nil && c.UserID != 0 {
		back = "/account"
	}
	fail := func(code string, err error) {
		var reason string
		if err != nil {
			reason = err.Error()
		}
		slog.Warn("single sign-on failed", "reason", logsafe.String(code), "err", logsafe.String(reason), "ip", remoteIP(r))
		http.Redirect(w, r, back+"?sso_error="+code, http.StatusSeeOther)
	}
	switch {
	case c == nil:
		fail("expired", nil)
		return
	case subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(c.State)) != 1:
		fail("state", nil)
		return
	case q.Get("error") != "":
		fail("denied", fmt.Errorf("%s: %s", q.Get("error"), q.Get("error_description")))
		return
	}

	ctx, cancel := s.ctx(r.Context())
	defer cancel()
	p, err := s.getProvider(ctx)
	if err != nil {
		fail("unavailable", err)
		return
	}
	token, err := s.oauth(r, p).Exchange(ctx, q.Get("code"), oauth2.VerifierOption(c.Verifier))
	if err != nil {
		fail("exchange", err)
		return
	}
	rawID, _ := token.Extra("id_token").(string)
	idToken, err := p.Verifier(&oidc.Config{ClientID: s.cfg.ClientID}).Verify(ctx, rawID)
	if err != nil {
		fail("token", err)
		return
	}
	var claims oidcClaims
	all := map[string]any{}
	if err := idToken.Claims(&claims); err != nil {
		fail("token", err)
		return
	}
	_ = idToken.Claims(&all)
	if subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(c.Nonce)) != 1 {
		fail("token", errors.New("nonce mismatch"))
		return
	}
	// Some providers (e.g. Authelia by default) only put profile and group claims into userinfo.
	if info, err := p.UserInfo(ctx, oauth2.StaticTokenSource(token)); err == nil && info.Subject == claims.Subject {
		extra := map[string]any{}
		if info.Claims(&extra) == nil {
			for k, v := range extra {
				if _, ok := all[k]; !ok {
					all[k] = v
				}
			}
		}
	}
	str := func(k string) string { v, _ := all[k].(string); return v }
	if claims.Email == "" {
		claims.Email = str("email")
	}
	if claims.PreferredUsername == "" {
		claims.PreferredUsername = str("preferred_username")
	}
	if claims.Name == "" {
		claims.Name = str("name")
	}
	issuer := idToken.Issuer
	role, managed := s.roleFromGroups(all[s.cfg.GroupsClaim])

	store := s.authn.store
	if c.UserID != 0 { // linking a signed-in user
		switch err := store.LinkIdentity(r.Context(), c.UserID, issuer, claims.Subject, claims.Email); {
		case errors.Is(err, auth.ErrIdentityTaken):
			fail("taken", err)
		case err != nil:
			fail("server", err)
		default:
			slog.Info("single sign-on account linked", "user_id", c.UserID, "issuer", issuer)
			http.Redirect(w, r, "/account?sso=linked", http.StatusSeeOther)
		}
		return
	}

	// Before first-time setup, the admin account has to come from the setup token.
	if has, err := store.HasUsers(r.Context()); err != nil || !has {
		fail("setup", err)
		return
	}
	u, err := store.UserByIdentity(r.Context(), issuer, claims.Subject)
	if errors.Is(err, auth.ErrUserNotFound) {
		if !s.cfg.AutoRegister {
			fail("no_account", fmt.Errorf("no user linked to %s", claims.Subject))
			return
		}
		if !managed {
			role = auth.RoleReader
		}
		name := claims.PreferredUsername
		if name == "" {
			name = claims.Email
		}
		if name == "" {
			name = claims.Name
		}
		u, err = store.CreateSSOUser(r.Context(), name, claims.Name, role, issuer, claims.Subject, claims.Email)
		if err == nil {
			slog.Info("account created through single sign-on", "user", u.Username, "role", u.Role)
		}
	}
	if err != nil {
		fail("server", err)
		return
	}
	if u.Disabled {
		fail("disabled", nil)
		return
	}
	// With groups configured, the provider decides the role on every sign-in.
	if managed && u.Role != role {
		switch err := store.SetRole(r.Context(), u.ID, role); {
		case errors.Is(err, auth.ErrLastAdmin):
			slog.Warn("not demoting the last admin from single sign-on groups", "user", u.Username)
		case err != nil:
			fail("server", err)
			return
		default:
			slog.Info("role updated from single sign-on groups", "user", u.Username, "role", role)
			u.Role = role
		}
	}
	// Deliberately no check of a locally configured second factor (TOTP/passkey) here: the identity
	// provider is responsible for MFA of SSO sign-ins (owner decision, see docs/authentication.md).
	// In exchange the session is short-lived: after SessionLifetime the user has to sign in at the
	// provider again, which re-checks the disabled state and the group-based role. "Remember me"
	// cannot extend this.
	if err := s.authn.newSession(w, r, u, c.Persistent, s.cfg.SessionLifetime); err != nil {
		fail("server", err)
		return
	}
	slog.Info("signed in through single sign-on", "user", u.Username, "ip", remoteIP(r))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// roleFromGroups maps the groups claim to a role. managed is false when no groups are configured,
// so roles are then left to Tsundoku's admins.
func (s *ssoAPI) roleFromGroups(claim any) (role auth.Role, managed bool) {
	if s.cfg.AdminGroup == "" && s.cfg.LibrarianGroup == "" {
		return "", false
	}
	var groups []string
	switch v := claim.(type) {
	case []any:
		for _, g := range v {
			if s, ok := g.(string); ok {
				groups = append(groups, s)
			}
		}
	case string:
		groups = []string{v}
	}
	has := func(want string) bool {
		for _, g := range groups {
			if want != "" && g == want {
				return true
			}
		}
		return false
	}
	switch {
	case has(s.cfg.AdminGroup):
		return auth.RoleAdmin, true
	case has(s.cfg.LibrarianGroup):
		return auth.RoleLibrarian, true
	}
	return auth.RoleReader, true
}

func (s *ssoAPI) identities(w http.ResponseWriter, r *http.Request) {
	list, err := s.authn.store.Identities(r.Context(), currentUser(r).ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *ssoAPI) unlink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Password string `json:"current_password"`
	}
	if !decode(w, r, &in) || !s.authn.requirePassword(w, r, in.Password) {
		return
	}
	switch err := s.authn.store.UnlinkIdentity(r.Context(), currentUser(r).ID, id); {
	case errors.Is(err, auth.ErrIdentityNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, auth.ErrLastSignInMethod):
		writeErrorCode(w, http.StatusConflict, "last_method", err.Error())
	case err != nil:
		serverError(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
