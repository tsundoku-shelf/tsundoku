package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// App password kinds.
const (
	AppKindOPDS = "opds"
	AppKindKobo = "kobo"
)

const (
	maxAppPasswordsPerUser = 50
	maxAppNameRunes        = 64
	opdsSecretChars        = 24
	koboSecretBytes        = 32
	// Lowercase letters and digits without the look-alikes l, o, 0 and 1: 32 symbols, 5 bits each.
	opdsAlphabet = "abcdefghijkmnpqrstuvwxyz23456789"
)

var (
	// ErrNoAppPassword is returned for unknown, revoked or unusable app passwords.
	ErrNoAppPassword = errors.New("no valid app password")
	// ErrInvalidAppPassword marks input errors when creating an app password (a 400 for the API).
	ErrInvalidAppPassword = errors.New("invalid app password")
)

// AppPassword is a per-device secret of one user. Only its hash is stored.
type AppPassword struct {
	ID         int64      `json:"id"`
	UserID     int64      `json:"-"`
	Kind       string     `json:"kind"`
	Name       string     `json:"name"`
	Hint       string     `json:"hint"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	LastIP     string     `json:"last_ip"`
	// Libraries restricts the password to these libraries; empty means all the user may see.
	Libraries []int64 `json:"libraries"`
}

func validAppKind(kind string) bool { return kind == AppKindOPDS || kind == AppKindKobo }

func newAppSecret(kind string) (string, error) {
	if kind == AppKindKobo {
		buf := make([]byte, koboSecretBytes)
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		return base64.RawURLEncoding.EncodeToString(buf), nil
	}
	buf := make([]byte, opdsSecretChars)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	var b strings.Builder
	for i, c := range buf {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(opdsAlphabet[c&31])
	}
	return b.String(), nil
}

// normaliseAppSecret canonicalises what a user typed. OPDS secrets are case-insensitive and may
// be entered with spaces or without dashes; Kobo secrets are used as they are.
func normaliseAppSecret(kind, secret string) string {
	if kind != AppKindOPDS {
		return secret
	}
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, strings.ToLower(secret))
}

// CreateAppPassword makes a new app password and returns its secret, which is not recoverable later.
// libraries restricts it (Kobo only); the caller checks that the user may see them.
func (s *Store) CreateAppPassword(ctx context.Context, userID int64, kind, name string, libraries []int64) (string, *AppPassword, error) {
	if !validAppKind(kind) {
		return "", nil, fmt.Errorf("%w: kind must be %q or %q", ErrInvalidAppPassword, AppKindOPDS, AppKindKobo)
	}
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > maxAppNameRunes {
		return "", nil, fmt.Errorf("%w: name must be 1 to %d characters", ErrInvalidAppPassword, maxAppNameRunes)
	}
	if kind != AppKindKobo && len(libraries) > 0 {
		return "", nil, fmt.Errorf("%w: only Kobo devices can be limited to libraries", ErrInvalidAppPassword)
	}
	var count int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_passwords WHERE user_id = ?`, userID).Scan(&count); err != nil {
		return "", nil, err
	}
	if count >= maxAppPasswordsPerUser {
		return "", nil, fmt.Errorf("%w: at most %d app passwords per user", ErrInvalidAppPassword, maxAppPasswordsPerUser)
	}
	secret, err := newAppSecret(kind)
	if err != nil {
		return "", nil, err
	}
	norm := normaliseAppSecret(kind, secret)
	now := s.now()
	ap := &AppPassword{UserID: userID, Kind: kind, Name: name, Hint: norm[len(norm)-4:], CreatedAt: now, Libraries: []int64{}}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `
		INSERT INTO app_passwords (user_id, kind, name, token_hash, hint, created_at)
		VALUES (?, ?, ?, ?, ?, ?) RETURNING id`,
		userID, kind, name, hashToken(norm), ap.Hint, fmtTime(now)).Scan(&ap.ID)
	if err != nil {
		return "", nil, err
	}
	for _, id := range libraries {
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO app_password_libraries (app_password_id, library_id) VALUES (?, ?)`, ap.ID, id)
		if err != nil {
			return "", nil, fmt.Errorf("%w: unknown library", ErrInvalidAppPassword)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			ap.Libraries = append(ap.Libraries, id)
		}
	}
	if err := tx.Commit(); err != nil {
		return "", nil, err
	}
	return secret, ap, nil
}

// ListAppPasswords lists a user's app passwords, newest first.
func (s *Store) ListAppPasswords(ctx context.Context, userID int64) ([]AppPassword, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, kind, name, hint, created_at, last_used_at, last_ip
		FROM app_passwords WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AppPassword{}
	for rows.Next() {
		ap := AppPassword{UserID: userID, Libraries: []int64{}}
		var created string
		var used sql.NullString
		if err := rows.Scan(&ap.ID, &ap.Kind, &ap.Name, &ap.Hint, &created, &used, &ap.LastIP); err != nil {
			return nil, err
		}
		ap.CreatedAt = parseTime(created)
		if used.Valid {
			t := parseTime(used.String)
			ap.LastUsedAt = &t
		}
		out = append(out, ap)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	byID := map[int64]*AppPassword{}
	for i := range out {
		byID[out[i].ID] = &out[i]
	}
	lrows, err := s.DB.QueryContext(ctx, `
		SELECT l.app_password_id, l.library_id FROM app_password_libraries l
		JOIN app_passwords a ON a.id = l.app_password_id WHERE a.user_id = ? ORDER BY l.library_id`, userID)
	if err != nil {
		return nil, err
	}
	defer lrows.Close()
	for lrows.Next() {
		var apID, libID int64
		if err := lrows.Scan(&apID, &libID); err != nil {
			return nil, err
		}
		if ap := byID[apID]; ap != nil {
			ap.Libraries = append(ap.Libraries, libID)
		}
	}
	return out, lrows.Err()
}

// DeleteAppPassword revokes one of the user's app passwords.
func (s *Store) DeleteAppPassword(ctx context.Context, userID, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM app_passwords WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoAppPassword
	}
	return nil
}

// AuthenticateAppPassword resolves a secret of the given kind to its owner. Disabled users and
// unknown secrets give ErrNoAppPassword. last_used_at and last_ip are refreshed at most every
// five minutes. Use AuthenticateAppPasswordFor for OPDS, where the user name is part of the login.
func (s *Store) AuthenticateAppPassword(ctx context.Context, kind, secret, ip string) (*User, *AppPassword, error) {
	return s.authenticateAppPassword(ctx, kind, "", secret, ip)
}

// AuthenticateAppPasswordFor is AuthenticateAppPassword that also requires username (compared
// case-insensitively) to be the owner of the secret. OPDS clients send it as the Basic-auth user.
func (s *Store) AuthenticateAppPasswordFor(ctx context.Context, kind, username, secret, ip string) (*User, *AppPassword, error) {
	if username == "" {
		return nil, nil, ErrNoAppPassword
	}
	return s.authenticateAppPassword(ctx, kind, username, secret, ip)
}

func (s *Store) authenticateAppPassword(ctx context.Context, kind, username, secret, ip string) (*User, *AppPassword, error) {
	if !validAppKind(kind) || secret == "" || len(secret) > 128 {
		return nil, nil, ErrNoAppPassword
	}
	ap := &AppPassword{Kind: kind, Libraries: []int64{}}
	var created string
	var used sql.NullString
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, user_id, name, hint, created_at, last_used_at, last_ip
		FROM app_passwords WHERE token_hash = ? AND kind = ?`, hashToken(normaliseAppSecret(kind, secret)), kind,
	).Scan(&ap.ID, &ap.UserID, &ap.Name, &ap.Hint, &created, &used, &ap.LastIP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNoAppPassword
	}
	if err != nil {
		return nil, nil, err
	}
	ap.CreatedAt = parseTime(created)
	var lastUsed time.Time
	if used.Valid {
		lastUsed = parseTime(used.String)
		ap.LastUsedAt = &lastUsed
	}
	u, err := s.User(ctx, ap.UserID)
	if errors.Is(err, ErrUserNotFound) || (err == nil && u.Disabled) {
		return nil, nil, ErrNoAppPassword
	}
	if err != nil {
		return nil, nil, err
	}
	if username != "" && !strings.EqualFold(u.Username, strings.TrimSpace(username)) {
		return nil, nil, ErrNoAppPassword
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT library_id FROM app_password_libraries WHERE app_password_id = ? ORDER BY library_id`, ap.ID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, nil, err
		}
		ap.Libraries = append(ap.Libraries, id)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	now := s.now()
	if !used.Valid || now.Sub(lastUsed) >= touchInterval {
		if _, err := s.DB.ExecContext(ctx, `UPDATE app_passwords SET last_used_at = ?, last_ip = ? WHERE id = ?`, fmtTime(now), ip, ap.ID); err == nil {
			ap.LastUsedAt, ap.LastIP = &now, ip
		}
	}
	return u, ap, nil
}
