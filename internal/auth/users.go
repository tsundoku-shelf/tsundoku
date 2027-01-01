// Package auth handles users, passwords, sessions and login throttling.
package auth

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/secrets"
)

// Role is a user's role. Each role can do everything the roles below it can.
type Role string

const (
	RoleAdmin     Role = "admin"     // everything, incl. users, settings and libraries
	RoleLibrarian Role = "librarian" // metadata, approving requests, scans and conversions
	RoleReader    Role = "reader"    // reading and filing requests
)

func (r Role) rank() int {
	switch r {
	case RoleAdmin:
		return 3
	case RoleLibrarian:
		return 2
	case RoleReader:
		return 1
	}
	return 0
}

// Valid reports whether r is a known role.
func (r Role) Valid() bool { return r.rank() > 0 }

// AtLeast reports whether r includes the permissions of min.
func (r Role) AtLeast(min Role) bool { return r.rank() >= min.rank() }

// User is an account as the rest of the server sees it.
type User struct {
	ID           int64    `json:"id"`
	Username     string   `json:"username"`
	DisplayName  *string  `json:"display_name"`
	Theme        string   `json:"theme"`          // theme id of the web UI
	ColorMode    string   `json:"color_mode"`     // "system", "light" or "dark"
	Avatar       string   `json:"avatar"`         // "" initials, "m1".."m11" motif, "upload" own image
	AvatarVer    int64    `json:"avatar_version"` // changes with every avatar update (cache busting)
	Role         Role     `json:"role"`
	Disabled     bool     `json:"disabled"`
	AutoApprove  bool     `json:"auto_approve_requests"`
	MaxAgeRating *int     `json:"max_age_rating"`
	AllowUnrated bool     `json:"allow_unrated"`
	LibraryIDs   []int64  `json:"library_ids"` // libraries the user may see; ignored for admins
	CreatedAt    string   `json:"created_at"`
	LastLoginAt  *string  `json:"last_login_at"`
	HomeHidden   []string `json:"home_hidden"`  // ids of the home page sections the user has hidden
	EvenSpines   bool     `json:"even_spines"`  // all volumes of a book series are equally tall on the shelves
	MFAEnabled   bool     `json:"mfa_enabled"`  // has a passkey or TOTP
	HasPassword  bool     `json:"has_password"` // false for accounts created through SSO
	SSO          bool     `json:"sso"`          // linked to a single sign-on account

	passwordHash string
}

// IsAdmin reports whether the user is an admin.
func (u *User) IsAdmin() bool { return u.Role == RoleAdmin }

var (
	ErrUserNotFound    = errors.New("user not found")
	ErrUsernameTaken   = errors.New("username is already taken")
	ErrInvalidUsername = errors.New("username must be 1 to 64 characters without spaces at the ends or control characters")
	ErrLastAdmin       = errors.New("there must be at least one active admin")
)

const userSelect = `
	SELECT id, username, display_name, role, disabled, auto_approve_requests, max_age_rating,
	       allow_unrated, created_at, last_login_at, password_hash, theme, color_mode, avatar, avatar_version,
	       EXISTS (SELECT 1 FROM totp t WHERE t.user_id = users.id AND t.confirmed = 1)
	         OR EXISTS (SELECT 1 FROM passkeys p WHERE p.user_id = users.id),
	       EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = users.id),
	       home_hidden, even_spines
	FROM users`

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	var hidden string
	err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.Disabled, &u.AutoApprove,
		&u.MaxAgeRating, &u.AllowUnrated, &u.CreatedAt, &u.LastLoginAt, &u.passwordHash, &u.Theme, &u.ColorMode, &u.Avatar, &u.AvatarVer, &u.MFAEnabled, &u.SSO, &hidden, &u.EvenSpines)
	u.HomeHidden = strings.Fields(hidden)
	u.HasPassword = u.passwordHash != ""
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	return &u, err
}

// Store reads and writes users and sessions.
type Store struct {
	DB  *sql.DB
	Box *secrets.Box     // encrypts passkey records and TOTP secrets
	Now func() time.Time // for tests; defaults to time.Now
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// HasUsers reports whether any account exists. Without one, the server waits for setup.
func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&n)
	return n == 1, err
}

// User loads one user with their libraries.
func (s *Store) User(ctx context.Context, id int64) (*User, error) {
	u, err := scanUser(s.DB.QueryRowContext(ctx, userSelect+` WHERE id = ?`, id))
	if err != nil {
		return nil, err
	}
	return u, s.loadLibraries(ctx, []*User{u})
}

// UserByName loads a user by username (case-insensitive).
func (s *Store) UserByName(ctx context.Context, name string) (*User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, userSelect+` WHERE username = ?`, strings.TrimSpace(name)))
}

// Users lists all users.
func (s *Store) Users(ctx context.Context) ([]*User, error) {
	rows, err := s.DB.QueryContext(ctx, userSelect+` ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, s.loadLibraries(ctx, out)
}

func (s *Store) loadLibraries(ctx context.Context, users []*User) error {
	idx := map[int64]*User{}
	for _, u := range users {
		u.LibraryIDs = []int64{}
		idx[u.ID] = u
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id, library_id FROM user_libraries ORDER BY library_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var uid, lid int64
		if err := rows.Scan(&uid, &lid); err != nil {
			return err
		}
		if u := idx[uid]; u != nil {
			u.LibraryIDs = append(u.LibraryIDs, lid)
		}
	}
	return rows.Err()
}

// NewUser holds the fields for creating or updating an account.
type NewUser struct {
	Username     string
	DisplayName  *string
	Password     string // only for Create
	Role         Role
	Disabled     bool
	AutoApprove  bool
	MaxAgeRating *int
	AllowUnrated bool
	LibraryIDs   []int64
}

// ValidUsername checks a username: 1–64 characters, no control characters, no surrounding spaces.
func ValidUsername(name string) error {
	if name == "" || len(name) > 64 || strings.TrimSpace(name) != name {
		return ErrInvalidUsername
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return ErrInvalidUsername
		}
	}
	return nil
}

// CreateUser creates an account. The password must already have passed CheckPassword.
func (s *Store) CreateUser(ctx context.Context, n NewUser) (*User, error) {
	if err := ValidUsername(n.Username); err != nil {
		return nil, err
	}
	if !n.Role.Valid() {
		return nil, errors.New("invalid role")
	}
	hash, err := HashPassword(n.Password)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO users (username, display_name, password_hash, role, disabled, auto_approve_requests,
		                   max_age_rating, allow_unrated, password_changed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, datetime('now')) RETURNING id`,
		n.Username, n.DisplayName, hash, n.Role, n.Disabled, n.AutoApprove, n.MaxAgeRating, n.AllowUnrated,
	).Scan(&id)
	if isUnique(err) {
		return nil, ErrUsernameTaken
	}
	if err != nil {
		return nil, err
	}
	if err := setLibraries(ctx, tx, id, n.LibraryIDs); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.User(ctx, id)
}

// UpdateUser changes an account's settings (not its password). Disabling a user ends their sessions.
func (s *Store) UpdateUser(ctx context.Context, id int64, n NewUser) (*User, error) {
	if err := ValidUsername(n.Username); err != nil {
		return nil, err
	}
	if !n.Role.Valid() {
		return nil, errors.New("invalid role")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `
		UPDATE users SET username = ?, display_name = ?, role = ?, disabled = ?, auto_approve_requests = ?,
		       max_age_rating = ?, allow_unrated = ?
		WHERE id = ?`,
		n.Username, n.DisplayName, n.Role, n.Disabled, n.AutoApprove, n.MaxAgeRating, n.AllowUnrated, id)
	if isUnique(err) {
		return nil, ErrUsernameTaken
	}
	if err != nil {
		return nil, err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return nil, ErrUserNotFound
	}
	if err := ensureAdmin(ctx, tx); err != nil {
		return nil, err
	}
	if err := setLibraries(ctx, tx, id, n.LibraryIDs); err != nil {
		return nil, err
	}
	if n.Disabled {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.User(ctx, id)
}

// SetDisplayName lets users change their own display name.
func (s *Store) SetDisplayName(ctx context.Context, id int64, name *string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET display_name = ? WHERE id = ?`, name, id)
	return err
}

// ColorModes lists the accepted values of the colour mode preference.
var ColorModes = []string{"system", "light", "dark"}

// SetColorMode stores the light/dark preference of the web UI.
func (s *Store) SetColorMode(ctx context.Context, id int64, mode string) error {
	if !slices.Contains(ColorModes, mode) {
		return errors.New("invalid color mode")
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET color_mode = ? WHERE id = ?`, mode, id)
	return err
}

// SetTheme lets users choose the theme of the web UI. The id is not checked against a list.
func (s *Store) SetTheme(ctx context.Context, id int64, theme string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET theme = ? WHERE id = ?`, theme, id)
	return err
}

// SetHomeHidden stores the hidden sections of the home page. The ids are not checked against a list;
// they must not contain spaces.
func (s *Store) SetHomeHidden(ctx context.Context, id int64, sections []string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET home_hidden = ? WHERE id = ?`, strings.Join(sections, " "), id)
	return err
}

// SetEvenSpines stores whether the shelves show all volumes of a book series equally tall.
func (s *Store) SetEvenSpines(ctx context.Context, id int64, on bool) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET even_spines = ? WHERE id = ?`, on, id)
	return err
}

// SetAvatar sets the avatar to initials ("") or a built-in motif and bumps the version.
// The caller validates the id and removes an uploaded file.
func (s *Store) SetAvatar(ctx context.Context, id int64, avatar string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET avatar = ?, avatar_version = avatar_version + 1 WHERE id = ?`, avatar, id)
	return err
}

// SetUploadedAvatar marks the user's avatar as the stored image and bumps the version.
func (s *Store) SetUploadedAvatar(ctx context.Context, id int64) error {
	return s.SetAvatar(ctx, id, "upload")
}

// DeleteUser removes an account with its sessions, progress and settings.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return ErrUserNotFound
	}
	if err := ensureAdmin(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// SetPassword replaces a password and ends the user's sessions, except keepSession (0 for none).
// With revokeAppPasswords, the user's app passwords (OPDS, Kobo) are deleted in the same
// transaction, so a leaked device secret does not outlive the password change.
// The password must already have passed CheckPassword.
func (s *Store) SetPassword(ctx context.Context, id int64, password string, keepSession int64, revokeAppPasswords bool) error {
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, password_changed_at = datetime('now') WHERE id = ?`, hash, id)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return ErrUserNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id != ?`, id, keepSession); err != nil {
		return err
	}
	if revokeAppPasswords {
		if _, err := tx.ExecContext(ctx, `DELETE FROM app_passwords WHERE user_id = ?`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ensureAdmin fails if a change left no enabled admin, so nobody can lock everyone out.
func ensureAdmin(ctx context.Context, tx *sql.Tx) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrLastAdmin
	}
	return nil
}

func setLibraries(ctx context.Context, tx *sql.Tx, userID int64, ids []int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_libraries WHERE user_id = ?`, userID); err != nil {
		return err
	}
	for _, lid := range ids {
		// Unknown library ids are skipped rather than failing the whole update.
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO user_libraries (user_id, library_id)
			SELECT ?, id FROM libraries WHERE id = ?`, userID, lid); err != nil {
			return err
		}
	}
	return nil
}

func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
