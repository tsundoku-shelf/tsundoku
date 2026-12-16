package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/tsundoku-shelf/tsundoku/internal/auth"
)

// usersAPI lets admins manage accounts.
type usersAPI struct {
	store   *auth.Store
	authn   *authAPI // its throttled password check confirms sensitive actions
	dataDir string
}

func (a *usersAPI) routes(r chi.Router) {
	r.Get("/users", a.list)
	r.Post("/users", a.create)
	r.Get("/users/{id}", a.get)
	r.Put("/users/{id}", a.update)
	r.Delete("/users/{id}", a.delete)
	r.Post("/users/{id}/password", a.resetPassword)
	r.Delete("/users/{id}/mfa", a.resetMFA)
}

// resetMFA removes all passkeys, the authenticator app and recovery codes of a user who lost them.
func (a *usersAPI) resetMFA(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	// The password travels in a JSON body, like for every other confirmed action.
	var in struct {
		Current string `json:"current_password"`
	}
	if !decode(w, r, &in) || !a.authn.requirePassword(w, r, in.Current) {
		return
	}
	u, err := a.store.User(r.Context(), id)
	if err != nil {
		userError(w, err)
		return
	}
	if err := a.store.ResetMFA(r.Context(), id); err != nil {
		serverError(w, err)
		return
	}
	slog.Warn("second factors reset by admin", "user", u.Username, "admin", currentUser(r).Username)
	w.WriteHeader(http.StatusNoContent)
}

type userInput struct {
	Username     string  `json:"username"`
	DisplayName  string  `json:"display_name"`
	Password     string  `json:"password"`
	Current      string  `json:"current_password"` // the acting admin's own password
	Role         string  `json:"role"`
	Disabled     bool    `json:"disabled"`
	AutoApprove  bool    `json:"auto_approve_requests"`
	MaxAgeRating *int    `json:"max_age_rating"`
	AllowUnrated bool    `json:"allow_unrated"`
	LibraryIDs   []int64 `json:"library_ids"`
}

func (in userInput) toNewUser() (auth.NewUser, error) {
	n := auth.NewUser{
		Username:     strings.TrimSpace(in.Username),
		DisplayName:  optString(in.DisplayName),
		Password:     in.Password,
		Role:         auth.Role(in.Role),
		Disabled:     in.Disabled,
		AutoApprove:  in.AutoApprove,
		MaxAgeRating: in.MaxAgeRating,
		AllowUnrated: in.AllowUnrated,
		LibraryIDs:   in.LibraryIDs,
	}
	if !n.Role.Valid() {
		return n, errors.New("role must be admin, librarian or reader")
	}
	if n.MaxAgeRating != nil && (*n.MaxAgeRating < 0 || *n.MaxAgeRating > 21) {
		return n, errors.New("max_age_rating must be between 0 and 21")
	}
	if len(in.DisplayName) > 128 {
		return n, errors.New("display name is too long")
	}
	return n, auth.ValidUsername(n.Username)
}

func (a *usersAPI) list(w http.ResponseWriter, r *http.Request) {
	users, err := a.store.Users(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (a *usersAPI) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	u, err := a.store.User(r.Context(), id)
	if err != nil {
		userError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (a *usersAPI) create(w http.ResponseWriter, r *http.Request) {
	var in userInput
	if !decode(w, r, &in) {
		return
	}
	n, err := in.toNewUser()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := auth.CheckPassword(n.Password, n.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !a.authn.requirePassword(w, r, in.Current) {
		return
	}
	u, err := a.store.CreateUser(r.Context(), n)
	if err != nil {
		userError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (a *usersAPI) update(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in userInput
	if !decode(w, r, &in) {
		return
	}
	if in.Password != "" {
		writeError(w, http.StatusBadRequest, "use POST /users/{id}/password to set a password")
		return
	}
	n, err := in.toNewUser()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if id == currentUser(r).ID && n.Disabled {
		writeError(w, http.StatusBadRequest, "you cannot disable your own account")
		return
	}
	old, err := a.store.User(r.Context(), id)
	if err != nil {
		userError(w, err)
		return
	}
	// Roles decide who may do all of this, so changing one needs the admin's password.
	if n.Role != old.Role && !a.authn.requirePassword(w, r, in.Current) {
		return
	}
	u, err := a.store.UpdateUser(r.Context(), id, n)
	if err != nil {
		userError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (a *usersAPI) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if id == currentUser(r).ID {
		writeError(w, http.StatusBadRequest, "you cannot delete your own account")
		return
	}
	if err := a.store.DeleteUser(r.Context(), id); err != nil {
		userError(w, err)
		return
	}
	removeAvatarFile(a.dataDir, id)
	w.WriteHeader(http.StatusNoContent)
}

// resetPassword sets a new password for a user, signs them out everywhere and revokes their app
// passwords. The acting admin confirms with their own password.
func (a *usersAPI) resetPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Password string `json:"password"`
		Current  string `json:"current_password"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, err := a.store.User(r.Context(), id)
	if err != nil {
		userError(w, err)
		return
	}
	if err := auth.CheckPassword(in.Password, u.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !a.authn.requirePassword(w, r, in.Current) {
		return
	}
	var keep int64
	if id == currentUser(r).ID {
		keep = currentSession(r).ID
	}
	// App passwords go too: they may be in the hands of whoever made the reset necessary.
	if err := a.store.SetPassword(r.Context(), id, in.Password, keep, true); err != nil {
		userError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
