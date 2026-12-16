package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

var (
	ErrIdentityTaken    = errors.New("this single sign-on account is already linked to another user")
	ErrIdentityNotFound = errors.New("linked account not found")
	ErrLastSignInMethod = errors.New("this is your only way to sign in; set a password or add a passkey first")
	ErrNoPassword       = errors.New("this account has no password")
)

// Identity is a single sign-on account linked to a user.
type Identity struct {
	ID          int64   `json:"id"`
	Issuer      string  `json:"issuer"`
	Email       *string `json:"email"`
	CreatedAt   string  `json:"created_at"`
	LastLoginAt *string `json:"last_login_at"`
}

// UserByIdentity finds the user linked to an SSO account and records the sign-in.
func (s *Store) UserByIdentity(ctx context.Context, issuer, subject string) (*User, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `
		UPDATE user_identities SET last_login_at = datetime('now')
		WHERE issuer = ? AND subject = ? RETURNING user_id`, issuer, subject).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.User(ctx, id)
}

// LinkIdentity links an SSO account to a user.
func (s *Store) LinkIdentity(ctx context.Context, userID int64, issuer, subject, email string) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO user_identities (user_id, issuer, subject, email, last_login_at)
		VALUES (?, ?, ?, ?, datetime('now'))`, userID, issuer, subject, nullIfEmpty(email))
	if isUnique(err) {
		return ErrIdentityTaken
	}
	return err
}

// Identities lists the SSO accounts linked to a user.
func (s *Store) Identities(ctx context.Context, userID int64) ([]Identity, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, issuer, email, created_at, last_login_at FROM user_identities WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Identity{}
	for rows.Next() {
		var i Identity
		if err := rows.Scan(&i.ID, &i.Issuer, &i.Email, &i.CreatedAt, &i.LastLoginAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// UnlinkIdentity removes a linked SSO account, unless the user could then no longer sign in.
func (s *Store) UnlinkIdentity(ctx context.Context, userID, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM user_identities WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrIdentityNotFound
	}
	var ok bool
	if err := tx.QueryRowContext(ctx, `
		SELECT (SELECT password_hash FROM users WHERE id = ?1) != ''
		    OR EXISTS (SELECT 1 FROM passkeys WHERE user_id = ?1)
		    OR EXISTS (SELECT 1 FROM user_identities WHERE user_id = ?1)`, userID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrLastSignInMethod
	}
	return tx.Commit()
}

// IsSSOOnly reports whether the account is controlled by a single sign-on provider alone: it has
// a linked identity and no local password.
func (s *Store) IsSSOOnly(ctx context.Context, u *User) (bool, error) {
	if u.HasPassword {
		return false, nil
	}
	ids, err := s.Identities(ctx, u.ID)
	return len(ids) > 0, err
}

// CreateSSOUser creates an account without a password for an SSO account, linked to it. The
// username is derived from preferred, made unique if taken.
func (s *Store) CreateSSOUser(ctx context.Context, preferred, displayName string, role Role, issuer, subject, email string) (*User, error) {
	base := cleanUsername(preferred)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id int64
	for n := 1; ; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		err = tx.QueryRowContext(ctx, `
			INSERT INTO users (username, display_name, password_hash, role) VALUES (?, ?, '', ?) RETURNING id`,
			name, nullIfEmpty(displayName), role).Scan(&id)
		if !isUnique(err) || n > 100 {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO user_identities (user_id, issuer, subject, email, last_login_at) VALUES (?, ?, ?, ?, datetime('now'))`,
		id, issuer, subject, nullIfEmpty(email)); err != nil {
		if isUnique(err) {
			return nil, ErrIdentityTaken
		}
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.User(ctx, id)
}

// SetRole changes a user's role, keeping at least one admin.
func (s *Store) SetRole(ctx context.Context, userID int64, role Role) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE users SET role = ? WHERE id = ?`, role, userID); err != nil {
		return err
	}
	if err := ensureAdmin(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// cleanUsername turns a claim like "Jens Müller" or "jens@example.com" into a valid username.
func cleanUsername(s string) string {
	s = strings.TrimSpace(s)
	if at := strings.IndexByte(s, '@'); at > 0 {
		s = s[:at]
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "user"
	}
	return s
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
