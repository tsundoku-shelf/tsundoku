package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
)

// App passwords are per-device secrets for clients that cannot sign in the normal way (OPDS
// readers, Kobo devices). They are bound to their owner's rights; see docs/authentication.md.

const appPasswordKey ctxKey = sessionKey + 1

// currentAppPassword returns the app password the request authenticated with, or nil (for
// example for cookie sessions).
func currentAppPassword(r *http.Request) *auth.AppPassword {
	ap, _ := r.Context().Value(appPasswordKey).(*auth.AppPassword)
	return ap
}

func withAppPassword(ctx context.Context, ap *auth.AppPassword) context.Context {
	return context.WithValue(ctx, appPasswordKey, ap)
}

func (a *authAPI) appPasswordRoutes(r chi.Router) {
	r.Get("/auth/app-passwords", a.listAppPasswords)
	r.Post("/auth/app-passwords", a.createAppPassword)
	r.Delete("/auth/app-passwords/{id}", a.deleteAppPassword)
}

func (a *authAPI) listAppPasswords(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.ListAppPasswords(r.Context(), currentUser(r).ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *authAPI) createAppPassword(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var in struct {
		Kind      string  `json:"kind"`
		Name      string  `json:"name"`
		Libraries []int64 `json:"libraries"`
		Current   string  `json:"current_password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !a.requirePassword(w, r, in.Current) {
		return
	}
	if len(in.Libraries) > 0 {
		if in.Kind != auth.AppKindKobo {
			writeError(w, http.StatusBadRequest, "only Kobo devices can be limited to libraries")
			return
		}
		cond, args := libraryVisible(u, "id")
		for _, id := range in.Libraries {
			var ok bool
			err := a.store.DB.QueryRowContext(r.Context(),
				`SELECT EXISTS (SELECT 1 FROM libraries WHERE id = ? AND `+cond+`)`, append([]any{id}, args...)...).Scan(&ok)
			if err != nil {
				serverError(w, err)
				return
			}
			if !ok {
				writeError(w, http.StatusBadRequest, "unknown library")
				return
			}
		}
	}
	secret, ap, err := a.store.CreateAppPassword(r.Context(), u.ID, in.Kind, in.Name, in.Libraries)
	if err != nil {
		userError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"app_password": ap, "secret": secret})
}

func (a *authAPI) deleteAppPassword(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "app password not found")
		return
	}
	if err := a.store.DeleteAppPassword(r.Context(), currentUser(r).ID, id); err != nil {
		if errors.Is(err, auth.ErrNoAppPassword) {
			writeError(w, http.StatusNotFound, "app password not found")
			return
		}
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// unauthorizedBasic answers a failed Basic login.
func unauthorizedBasic(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="Tsundoku", charset="UTF-8"`)
	http.Error(w, "authentication required", http.StatusUnauthorized)
}

func throttledText(w http.ResponseWriter, wait int) {
	w.Header().Set("Retry-After", strconv.Itoa(wait))
	http.Error(w, "too many failed attempts, try again later", http.StatusTooManyRequests)
}

// opdsAuth lets a request through with either the session cookie or HTTP Basic auth with the
// user name and an OPDS app password. The account password is never accepted here, so a leaked
// reader configuration does not expose the account. Failures are throttled per user name and
// address; successful requests do not use up attempts.
func (a *authAPI) opdsAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token := sessionToken(r); token != "" {
			if sess, u, _, err := a.store.Authenticate(r.Context(), token, remoteIP(r)); err == nil {
				next.ServeHTTP(w, r.WithContext(withUser(r.Context(), u, sess)))
				return
			} else if !errors.Is(err, auth.ErrNoSession) {
				serverError(w, err)
				return
			}
		}
		name, secret, ok := r.BasicAuth()
		if !ok {
			unauthorizedBasic(w)
			return
		}
		key := "opds:" + name
		if wait := a.guard.Locked(key); wait > 0 {
			throttledText(w, int(wait.Seconds())+1)
			return
		}
		u, ap, err := a.store.AuthenticateAppPasswordFor(r.Context(), auth.AppKindOPDS, name, secret, remoteIP(r))
		if err != nil {
			if !errors.Is(err, auth.ErrNoAppPassword) {
				serverError(w, err)
				return
			}
			if wait := a.guard.Check(key, remoteIP(r)); wait > 0 {
				throttledText(w, int(wait.Seconds())+1)
				return
			}
			a.guard.Fail(key)
			unauthorizedBasic(w)
			return
		}
		a.guard.Succeed(key)
		ctx := withAppPassword(withUser(r.Context(), u, nil), ap)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// koboAuth authenticates a Kobo device by the app password in the URL path ({token}). Failures
// are throttled per address. The app password is available through currentAppPassword.
func (a *authAPI) koboAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := remoteIP(r)
		key := "kobo:" + ip
		if wait := a.guard.Locked(key); wait > 0 {
			throttledText(w, int(wait.Seconds())+1)
			return
		}
		u, ap, err := a.store.AuthenticateAppPassword(r.Context(), auth.AppKindKobo, chi.URLParam(r, "token"), ip)
		if err != nil {
			if !errors.Is(err, auth.ErrNoAppPassword) {
				serverError(w, err)
				return
			}
			if wait := a.guard.Check(key, ip); wait > 0 {
				throttledText(w, int(wait.Seconds())+1)
				return
			}
			a.guard.Fail(key)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		ctx := withAppPassword(withUser(r.Context(), u, nil), ap)
		next.ServeHTTP(w, r.WithContext(withKoboDevice(ctx, koboDevice{ID: ap.ID, Libraries: ap.Libraries})))
	})
}
