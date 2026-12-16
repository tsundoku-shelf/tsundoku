package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"
)

// Session lifetimes. A session ends after IdleTimeout without use, and in any case after
// AbsoluteTimeout. "Remember me" sessions survive closing the browser; others use a browser
// session cookie and a shorter idle timeout.
const (
	IdleTimeout        = 30 * 24 * time.Hour
	ShortIdleTimeout   = 12 * time.Hour
	AbsoluteTimeout    = 180 * 24 * time.Hour
	touchInterval      = 5 * time.Minute // how often last_seen_at/expires_at are written back
	timeLayout         = "2006-01-02 15:04:05"
	sessionTokenBytes  = 32
	maxUserAgentLength = 256
)

// ErrNoSession is returned for missing, unknown or expired session tokens.
var ErrNoSession = errors.New("no valid session")

// Session is a login of one user on one device.
type Session struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"-"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	Persistent bool      `json:"persistent"`
	UserAgent  string    `json:"user_agent"`
	IP         string    `json:"ip"`
	Current    bool      `json:"current"`
}

func (s *Session) idle() time.Duration {
	if s.Persistent {
		return IdleTimeout
	}
	return ShortIdleTimeout
}

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// CreateSession starts a session for a user and returns the token for the cookie.
func (s *Store) CreateSession(ctx context.Context, userID int64, persistent bool, userAgent, ip string) (string, *Session, error) {
	return s.CreateSessionMax(ctx, userID, persistent, userAgent, ip, 0)
}

// CreateSessionMax is CreateSession with an upper bound on the session's total lifetime
// (maxLifetime > 0, and shorter than AbsoluteTimeout), also for "remember me" sessions. It is used
// for sessions whose access is controlled by an external identity provider (SSO), so that
// revocation there takes effect within maxLifetime.
func (s *Store) CreateSessionMax(ctx context.Context, userID int64, persistent bool, userAgent, ip string, maxLifetime time.Duration) (string, *Session, error) {
	buf := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	if len(userAgent) > maxUserAgentLength {
		userAgent = userAgent[:maxUserAgentLength]
	}
	now := s.now()
	sess := &Session{UserID: userID, CreatedAt: now, LastSeenAt: now, Persistent: persistent, UserAgent: userAgent, IP: ip}
	absolute := now.Add(AbsoluteTimeout)
	if maxLifetime > 0 && maxLifetime < AbsoluteTimeout {
		absolute = now.Add(maxLifetime)
	}
	sess.ExpiresAt = now.Add(sess.idle())
	if sess.ExpiresAt.After(absolute) {
		sess.ExpiresAt = absolute
	}
	err := s.DB.QueryRowContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at, absolute_expires_at,
		                      persistent, user_agent, ip)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		hashToken(token), userID, fmtTime(now), fmtTime(now), fmtTime(sess.ExpiresAt),
		fmtTime(absolute), persistent, userAgent, ip,
	).Scan(&sess.ID)
	if err != nil {
		return "", nil, err
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, fmtTime(now), userID)
	return token, sess, nil
}

// Authenticate resolves a session token to its session and user. Disabled users have no sessions.
// refreshed is true when the expiry moved forward and a persistent cookie should be renewed.
func (s *Store) Authenticate(ctx context.Context, token, ip string) (sess *Session, u *User, refreshed bool, err error) {
	if token == "" || len(token) > 128 {
		return nil, nil, false, ErrNoSession
	}
	now := s.now()
	var created, seen, expires, absolute string
	sess = &Session{}
	err = s.DB.QueryRowContext(ctx, `
		SELECT id, user_id, created_at, last_seen_at, expires_at, absolute_expires_at, persistent,
		       COALESCE(user_agent, ''), COALESCE(ip, '')
		FROM sessions WHERE token_hash = ?`, hashToken(token),
	).Scan(&sess.ID, &sess.UserID, &created, &seen, &expires, &absolute, &sess.Persistent, &sess.UserAgent, &sess.IP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, false, ErrNoSession
	}
	if err != nil {
		return nil, nil, false, err
	}
	sess.CreatedAt, sess.LastSeenAt, sess.ExpiresAt = parseTime(created), parseTime(seen), parseTime(expires)
	abs := parseTime(absolute)
	if !now.Before(sess.ExpiresAt) || !now.Before(abs) {
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, sess.ID)
		return nil, nil, false, ErrNoSession
	}
	u, err = s.User(ctx, sess.UserID)
	if errors.Is(err, ErrUserNotFound) || (err == nil && u.Disabled) {
		return nil, nil, false, ErrNoSession
	}
	if err != nil {
		return nil, nil, false, err
	}
	if now.Sub(sess.LastSeenAt) >= touchInterval {
		sess.LastSeenAt = now
		sess.ExpiresAt = now.Add(sess.idle())
		if sess.ExpiresAt.After(abs) {
			sess.ExpiresAt = abs
		}
		sess.IP = ip
		_, err = s.DB.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ?, expires_at = ?, ip = ? WHERE id = ?`,
			fmtTime(now), fmtTime(sess.ExpiresAt), ip, sess.ID)
		refreshed = err == nil
	}
	return sess, u, refreshed, nil
}

// Sessions lists a user's active sessions, newest use first.
func (s *Store) Sessions(ctx context.Context, userID int64) ([]*Session, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, created_at, last_seen_at, expires_at, persistent, COALESCE(user_agent, ''), COALESCE(ip, '')
		FROM sessions WHERE user_id = ? AND expires_at > ? AND absolute_expires_at > ?
		ORDER BY last_seen_at DESC`, userID, fmtTime(s.now()), fmtTime(s.now()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Session{}
	for rows.Next() {
		var created, seen, expires string
		sess := &Session{UserID: userID}
		if err := rows.Scan(&sess.ID, &created, &seen, &expires, &sess.Persistent, &sess.UserAgent, &sess.IP); err != nil {
			return nil, err
		}
		sess.CreatedAt, sess.LastSeenAt, sess.ExpiresAt = parseTime(created), parseTime(seen), parseTime(expires)
		out = append(out, sess)
	}
	return out, rows.Err()
}

// DeleteSession ends one session of a user. It reports whether a session was deleted.
func (s *Store) DeleteSession(ctx context.Context, userID, sessionID int64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE id = ? AND user_id = ?`, sessionID, userID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteSessions ends all sessions of a user except keep (0 ends all).
func (s *Store) DeleteSessions(ctx context.Context, userID, keep int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id != ?`, userID, keep)
	return err
}

// PurgeExpiredSessions removes sessions that can no longer be used.
func (s *Store) PurgeExpiredSessions(ctx context.Context) error {
	now := fmtTime(s.now())
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ? OR absolute_expires_at <= ?`, now, now)
	return err
}

func fmtTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(s string) time.Time {
	t, _ := time.Parse(timeLayout, s)
	return t
}
