package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/go-webauthn/webauthn/webauthn"
)

var (
	ErrTOTPActive       = errors.New("an authenticator app is already set up")
	ErrNoPendingTOTP    = errors.New("start the authenticator app setup first")
	ErrInvalidCode      = errors.New("invalid code")
	ErrPasskeyNotFound  = errors.New("passkey not found")
	ErrPasskeyDuplicate = errors.New("this passkey is already registered")
	ErrNoMFA            = errors.New("no second factor is set up")
)

// MFAStatus tells which second factors a user has.
type MFAStatus struct {
	TOTP              bool `json:"totp"`
	Passkeys          int  `json:"passkeys"`
	RecoveryCodesLeft int  `json:"recovery_codes_left"`
}

// Enabled reports whether a login with password needs a second factor.
func (m MFAStatus) Enabled() bool { return m.TOTP || m.Passkeys > 0 }

// MFA returns the user's second factors.
func (s *Store) MFA(ctx context.Context, userID int64) (MFAStatus, error) {
	var m MFAStatus
	err := s.DB.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM totp WHERE user_id = ?1 AND confirmed = 1),
		       (SELECT COUNT(*) FROM passkeys WHERE user_id = ?1),
		       (SELECT COUNT(*) FROM recovery_codes WHERE user_id = ?1 AND used_at IS NULL)`, userID,
	).Scan(&m.TOTP, &m.Passkeys, &m.RecoveryCodesLeft)
	return m, err
}

// ---- TOTP ----

func totpContext(userID int64) string { return fmt.Sprintf("totp:%d", userID) }

// BeginTOTP creates a new, unconfirmed TOTP secret and returns the otpauth:// URI and the secret
// in base32 for manual entry. It replaces an earlier unconfirmed secret.
func (s *Store) BeginTOTP(ctx context.Context, u *User) (uri, secret string, err error) {
	var confirmed bool
	err = s.DB.QueryRowContext(ctx, `SELECT confirmed FROM totp WHERE user_id = ?`, u.ID).Scan(&confirmed)
	if err == nil && confirmed {
		return "", "", ErrTOTPActive
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", "", err
	}
	raw := make([]byte, 20) // 160 bits, as RFC 4226 recommends for HMAC-SHA1
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO totp (user_id, secret, confirmed) VALUES (?, ?, 0)
		ON CONFLICT (user_id) DO UPDATE SET secret = excluded.secret, confirmed = 0, last_step = 0,
		                                    created_at = datetime('now')`,
		u.ID, s.Box.Seal(raw, totpContext(u.ID)))
	if err != nil {
		return "", "", err
	}
	return totpURI(raw, u.Username), b32.EncodeToString(raw), nil
}

// ConfirmTOTP activates the pending secret once the user entered a valid code from it. If this is
// the user's first second factor, it returns new recovery codes.
func (s *Store) ConfirmTOTP(ctx context.Context, userID int64, code string) ([]string, error) {
	var sealed []byte
	var confirmed bool
	var last uint64
	err := s.DB.QueryRowContext(ctx, `SELECT secret, confirmed, last_step FROM totp WHERE user_id = ?`, userID).
		Scan(&sealed, &confirmed, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoPendingTOTP
	}
	if err != nil {
		return nil, err
	}
	if confirmed {
		return nil, ErrTOTPActive
	}
	secret, err := s.Box.Open(sealed, totpContext(userID))
	if err != nil {
		return nil, err
	}
	step, ok := totpMatch(secret, code, s.now(), last)
	if !ok {
		return nil, ErrInvalidCode
	}
	return s.addFirstFactor(ctx, userID, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE totp SET confirmed = 1, last_step = ? WHERE user_id = ?`, step, userID)
		return err
	})
}

// VerifyTOTP checks a code during login. Each code is accepted once.
func (s *Store) VerifyTOTP(ctx context.Context, userID int64, code string) (bool, error) {
	var sealed []byte
	var last uint64
	err := s.DB.QueryRowContext(ctx, `SELECT secret, last_step FROM totp WHERE user_id = ? AND confirmed = 1`, userID).
		Scan(&sealed, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	secret, err := s.Box.Open(sealed, totpContext(userID))
	if err != nil {
		return false, err
	}
	step, ok := totpMatch(secret, code, s.now(), last)
	if !ok {
		return false, nil
	}
	// The WHERE clause makes two concurrent logins with the same code race for one success.
	res, err := s.DB.ExecContext(ctx, `UPDATE totp SET last_step = ? WHERE user_id = ? AND last_step < ?`, step, userID, step)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// DisableTOTP removes the authenticator app.
func (s *Store) DisableTOTP(ctx context.Context, userID int64) error {
	return s.removeFactor(ctx, userID, `DELETE FROM totp WHERE user_id = ?`, userID)
}

// ---- Recovery codes ----

const recoveryCodeCount = 10

func normalizeRecoveryCode(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
}

func hashRecoveryCode(code string) []byte {
	h := sha256.Sum256([]byte("tsundoku-recovery:" + normalizeRecoveryCode(code)))
	return h[:]
}

// NewRecoveryCodes replaces all recovery codes of a user. Each code has 80 random bits, so a fast
// hash is enough to store them.
func (s *Store) NewRecoveryCodes(ctx context.Context, userID int64) ([]string, error) {
	m, err := s.MFA(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !m.Enabled() {
		return nil, ErrNoMFA
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	codes, err := replaceRecoveryCodes(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	return codes, tx.Commit()
}

func replaceRecoveryCodes(ctx context.Context, tx *sql.Tx, userID int64) ([]string, error) {
	if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, userID); err != nil {
		return nil, err
	}
	codes := make([]string, recoveryCodeCount)
	for i := range codes {
		codes[i] = strings.Join(splitEvery(rand.Text()[:16], 4), "-")
		if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)`,
			userID, hashRecoveryCode(codes[i])); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

// UseRecoveryCode accepts an unused recovery code once.
func (s *Store) UseRecoveryCode(ctx context.Context, userID int64, code string) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE recovery_codes SET used_at = datetime('now')
		WHERE id = (SELECT id FROM recovery_codes WHERE user_id = ? AND code_hash = ? AND used_at IS NULL LIMIT 1)`,
		userID, hashRecoveryCode(code))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// addFirstFactor runs add in a transaction and, if the user had no second factor before, creates
// recovery codes in the same transaction and returns them.
func (s *Store) addFirstFactor(ctx context.Context, userID int64, add func(*sql.Tx) error) ([]string, error) {
	before, err := s.MFA(ctx, userID)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := add(tx); err != nil {
		return nil, err
	}
	var codes []string
	if !before.Enabled() {
		if codes, err = replaceRecoveryCodes(ctx, tx, userID); err != nil {
			return nil, err
		}
	}
	return codes, tx.Commit()
}

// removeFactor deletes a second factor; once none is left, the recovery codes go too.
func (s *Store) removeFactor(ctx context.Context, userID int64, q string, args ...any) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM recovery_codes WHERE user_id = ?1
		  AND NOT EXISTS (SELECT 1 FROM totp WHERE user_id = ?1 AND confirmed = 1)
		  AND NOT EXISTS (SELECT 1 FROM passkeys WHERE user_id = ?1)`, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// ErrNotFound is returned when a factor to remove does not exist.
var ErrNotFound = errors.New("not found")

// ResetMFA removes all second factors of a user, for an admin helping someone who lost them.
func (s *Store) ResetMFA(ctx context.Context, userID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM totp WHERE user_id = ?`,
		`DELETE FROM passkeys WHERE user_id = ?`,
		`DELETE FROM recovery_codes WHERE user_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, userID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---- Passkeys ----

// Passkey is a registered WebAuthn credential as shown to its owner.
type Passkey struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at"`
	Synced     bool    `json:"synced"` // backed up / synced by a password manager or platform
}

func passkeyContext(userID int64) string { return fmt.Sprintf("passkey:%d", userID) }

// WebAuthnHandle returns the user's random WebAuthn user handle, creating it on first use.
func (s *Store) WebAuthnHandle(ctx context.Context, userID int64) ([]byte, error) {
	var h []byte
	if err := s.DB.QueryRowContext(ctx, `SELECT webauthn_handle FROM users WHERE id = ?`, userID).Scan(&h); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	if len(h) > 0 {
		return h, nil
	}
	h = make([]byte, 64)
	if _, err := rand.Read(h); err != nil {
		return nil, err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE users SET webauthn_handle = ? WHERE id = ? AND webauthn_handle IS NULL`, h, userID); err != nil {
		return nil, err
	}
	return s.WebAuthnHandle(ctx, userID)
}

// UserByWebAuthnHandle finds the user a passkey belongs to.
func (s *Store) UserByWebAuthnHandle(ctx context.Context, handle []byte) (*User, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM users WHERE webauthn_handle = ?`, handle).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.User(ctx, id)
}

// Credentials returns the user's WebAuthn credential records.
func (s *Store) Credentials(ctx context.Context, userID int64) ([]webauthn.Credential, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT record FROM passkeys WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []webauthn.Credential
	for rows.Next() {
		var sealed []byte
		if err := rows.Scan(&sealed); err != nil {
			return nil, err
		}
		c, err := s.openCredential(sealed, userID)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *Store) openCredential(sealed []byte, userID int64) (*webauthn.Credential, error) {
	raw, err := s.Box.Open(sealed, passkeyContext(userID))
	if err != nil {
		return nil, fmt.Errorf("decrypt passkey: %w", err)
	}
	var c webauthn.Credential
	return &c, json.Unmarshal(raw, &c)
}

func (s *Store) sealCredential(c *webauthn.Credential, userID int64) ([]byte, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	return s.Box.Seal(raw, passkeyContext(userID)), nil
}

// Passkeys lists a user's passkeys.
func (s *Store) Passkeys(ctx context.Context, userID int64) ([]Passkey, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, name, created_at, last_used_at, record FROM passkeys WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Passkey{}
	for rows.Next() {
		var p Passkey
		var sealed []byte
		if err := rows.Scan(&p.ID, &p.Name, &p.CreatedAt, &p.LastUsedAt, &sealed); err != nil {
			return nil, err
		}
		if c, err := s.openCredential(sealed, userID); err == nil {
			p.Synced = c.Flags.BackupState
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AddPasskey stores a newly registered credential. If it is the user's first second factor, it
// returns new recovery codes.
func (s *Store) AddPasskey(ctx context.Context, userID int64, name string, c *webauthn.Credential) ([]string, error) {
	sealed, err := s.sealCredential(c, userID)
	if err != nil {
		return nil, err
	}
	codes, err := s.addFirstFactor(ctx, userID, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO passkeys (user_id, credential_id, name, record) VALUES (?, ?, ?, ?)`,
			userID, c.ID, name, sealed)
		return err
	})
	if isUnique(err) {
		return nil, ErrPasskeyDuplicate
	}
	return codes, err
}

// PasskeyUsed writes back the credential after a login (sign counter, backup state) and records
// when it was used.
func (s *Store) PasskeyUsed(ctx context.Context, userID int64, c *webauthn.Credential) error {
	sealed, err := s.sealCredential(c, userID)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `
		UPDATE passkeys SET record = ?, last_used_at = datetime('now') WHERE user_id = ? AND credential_id = ?`,
		sealed, userID, c.ID)
	return err
}

// RenamePasskey changes the name a user gave a passkey.
func (s *Store) RenamePasskey(ctx context.Context, userID, id int64, name string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE passkeys SET name = ? WHERE id = ? AND user_id = ?`, name, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPasskeyNotFound
	}
	return nil
}

// DeletePasskey removes a passkey.
func (s *Store) DeletePasskey(ctx context.Context, userID, id int64) error {
	err := s.removeFactor(ctx, userID, `DELETE FROM passkeys WHERE id = ? AND user_id = ?`, id, userID)
	if errors.Is(err, ErrNotFound) {
		return ErrPasskeyNotFound
	}
	return err
}
