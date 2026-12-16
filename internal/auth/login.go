package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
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

// Login checks a username and password. Failed attempts are throttled per username (also for
// usernames that do not exist, so the throttle does not reveal which accounts exist) and per
// client address. A correct password does not clear the failures; see Guard.Succeed. A hash is
// computed on every attempt, so timing does not reveal it either.
func (s *Store) Login(ctx context.Context, g *Guard, username, password, ip string) (*User, error) {
	key := userKey(username)
	if wait := g.check(key, ip); wait > 0 {
		return nil, &ThrottledError{RetryAfter: wait}
	}
	u, err := s.UserByName(ctx, username)
	if errors.Is(err, ErrUserNotFound) {
		burnHash(password)
		g.fail(key)
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	ok, rehash := VerifyPassword(password, u.passwordHash)
	if !ok || u.Disabled {
		g.fail(key)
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
	key := userKey(u.Username)
	if wait := g.check(key, ip); wait > 0 {
		return &ThrottledError{RetryAfter: wait}
	}
	if ok, _ := VerifyPassword(password, u.passwordHash); !ok {
		g.fail(key)
		return ErrInvalidCredentials
	}
	return nil
}

// Guard throttles password attempts.
//
//   - Per address: a token bucket allows short bursts and then a few attempts per minute.
//   - Per username: after FreeFailures failures in a row, each further failure doubles a waiting
//     time, up to MaxLockout. A successful login resets it.
//
// A lockout delays attempts instead of disabling the account, so an attacker cannot lock a
// user out for good. State is kept in memory; a restart clears it.
type Guard struct {
	FreeFailures int
	MaxLockout   time.Duration
	PerIP        rate.Limit
	IPBurst      int
	Now          func() time.Time

	mu    sync.Mutex
	users map[string]*failures
	ips   map[string]*ipLimit
}

type failures struct {
	count int
	until time.Time
	last  time.Time
}

type ipLimit struct {
	lim  *rate.Limiter
	last time.Time
}

// NewGuard returns a Guard with defaults: 5 free failures per username, then 30s doubling up to
// 15 minutes; 10 attempts in a burst and 1 every 6 seconds per address.
func NewGuard() *Guard {
	return &Guard{
		FreeFailures: 5,
		MaxLockout:   15 * time.Minute,
		PerIP:        rate.Every(6 * time.Second),
		IPBurst:      10,
		users:        map[string]*failures{},
		ips:          map[string]*ipLimit{},
	}
}

func (g *Guard) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// Check returns how long a user must wait before the next attempt (0 if none), and takes one
// attempt from the address' bucket.
func (g *Guard) Check(username, ip string) time.Duration { return g.check(userKey(username), ip) }

// Locked returns how long a key is locked out by earlier failures (0 if not), without taking an
// attempt from any address' bucket. For credentials that are checked on every request, where only
// failures should be charged.
func (g *Guard) Locked(key string) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	if f := g.users[userKey(key)]; f != nil {
		if now := g.now(); now.Before(f.until) {
			return f.until.Sub(now)
		}
	}
	return 0
}

// Fail counts a failed attempt for a user, e.g. a wrong second factor.
func (g *Guard) Fail(username string) { g.fail(userKey(username)) }

// Succeed clears a user's failures.
func (g *Guard) Succeed(username string) { g.succeed(userKey(username)) }

func userKey(username string) string { return strings.ToLower(strings.TrimSpace(username)) }

// Allow takes one attempt from the address' bucket, for endpoints that are not tied to a username
// (such as first-time setup). It returns how long to wait if the bucket is empty.
func (g *Guard) Allow(ip string) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.takeIP(ip, g.now())
}

func (g *Guard) takeIP(ip string, now time.Time) time.Duration {
	l := g.ips[ip]
	if l == nil {
		l = &ipLimit{lim: rate.NewLimiter(g.PerIP, g.IPBurst)}
		g.ips[ip] = l
	}
	l.last = now
	g.gc(now)
	r := l.lim.ReserveN(now, 1)
	if d := r.DelayFrom(now); d > 0 {
		r.CancelAt(now)
		return d
	}
	return 0
}

func (g *Guard) check(user, ip string) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if f := g.users[user]; f != nil && now.Before(f.until) {
		return f.until.Sub(now)
	}
	return g.takeIP(ip, now)
}

func (g *Guard) fail(user string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	f := g.users[user]
	if f == nil {
		f = &failures{}
		g.users[user] = f
	}
	f.count++
	f.last = now
	g.gc(now)
	if over := f.count - g.FreeFailures; over > 0 {
		wait := 30 * time.Second << min(over-1, 10)
		f.until = now.Add(min(wait, g.MaxLockout))
	}
}

func (g *Guard) succeed(user string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.users, user)
}

// gc drops entries nobody used for a while, so the maps do not grow without bound.
func (g *Guard) gc(now time.Time) {
	if len(g.users)+len(g.ips) < 10000 {
		return
	}
	for k, f := range g.users {
		if now.Sub(f.last) > time.Hour && now.After(f.until) {
			delete(g.users, k)
		}
	}
	for k, l := range g.ips {
		if now.Sub(l.last) > time.Hour {
			delete(g.ips, k)
		}
	}
}
