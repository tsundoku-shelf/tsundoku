package auth

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrInvalidCredentials is the only answer to a failed login, whether the user exists or not.
	ErrInvalidCredentials = errors.New("invalid username or password")
	// ErrThrottled is returned while an account or address has to wait after failed logins.
	ErrThrottled = errors.New("too many failed attempts, please try again later")
)

// ThrottledError tells how long to wait before the next attempt.
type ThrottledError struct{ RetryAfter time.Duration }

func (e *ThrottledError) Error() string { return ErrThrottled.Error() }
func (e *ThrottledError) Unwrap() error { return ErrThrottled }

// Login checks a username and password. Failed attempts are throttled per username and client
// address (also for usernames that do not exist, so the throttle does not reveal which accounts
// exist), per username across all unknown addresses, and per client address. A correct password does not clear the failures; see Guard.Succeed. A hash is
// computed on every attempt, so timing does not reveal it either.
func (s *Store) Login(ctx context.Context, g *Guard, username, password, ip string) (*User, error) {
	if wait := g.Check(username, ip); wait > 0 {
		return nil, &ThrottledError{RetryAfter: wait}
	}
	u, err := s.UserByName(ctx, username)
	if errors.Is(err, ErrUserNotFound) {
		burnHash(password)
		g.Fail(username, ip)
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	ok, rehash := VerifyPassword(password, u.passwordHash)
	if !ok || u.Disabled {
		g.Fail(username, ip)
		return nil, ErrInvalidCredentials
	}
	// The failure counter is not reset here: a user who still has to pass a second factor would
	// otherwise get a fresh counter by entering the password. The caller calls Guard.Succeed once the
	// login is complete.
	if rehash {
		if h, err := HashPassword(password); err == nil {
			_, _ = s.DB.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, h, u.ID)
		}
	}
	return s.User(ctx, u.ID)
}

// CheckCurrentPassword verifies a signed-in user's password before sensitive changes.
func (s *Store) CheckCurrentPassword(ctx context.Context, g *Guard, userID int64, password, ip string) error {
	u, err := s.User(ctx, userID)
	if err != nil {
		return err
	}
	if wait := g.Check(u.Username, ip); wait > 0 {
		return &ThrottledError{RetryAfter: wait}
	}
	if ok, _ := VerifyPassword(password, u.passwordHash); !ok {
		g.Fail(u.Username, ip)
		return ErrInvalidCredentials
	}
	return nil
}
