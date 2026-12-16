package auth

import (
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	// maxNameLen is the length (in bytes) that usernames are truncated to before they are used as
	// keys, so long names cannot bloat the maps.
	maxNameLen = 128
	// failureDecay is how long a failure counter stays when nothing else happens; after that the
	// next failure starts from zero again.
	failureDecay = time.Hour
	// knownAddrTTL is how long a successful sign-in keeps an address "known" for a user.
	knownAddrTTL = 30 * 24 * time.Hour
	// maxKnownAddrs is how many known addresses are remembered per user.
	maxKnownAddrs = 8
)

// Guard throttles password attempts.
//
//   - Per address: a token bucket allows short bursts and then a few attempts per minute. IPv4
//     addresses count individually, IPv6 addresses by their /64 prefix.
//   - Per username and address: after FreeFailures failures in a row, each further failure from
//     that address doubles a waiting time, up to MaxLockout. So somebody at another address can
//     not lock a user out. A successful sign-in from the address resets it.
//   - Per username across addresses (web sign-in only): a much higher threshold
//     (AccountFreeFailures) with the same backoff, against guessing spread over many addresses.
//     Addresses where the user signed in successfully within the last 30 days (the last 8 are
//     remembered) are not held back by it.
//
// A lockout delays attempts instead of disabling the account. State is kept in memory, bounded
// to MaxEntries per table; a restart clears it.
//
// For random secrets (app passwords) use the Key variants: the credential is verified first and
// only failures are charged, so valid credentials are never blocked.
type Guard struct {
	FreeFailures        int
	AccountFreeFailures int
	MaxLockout          time.Duration
	PerIP               rate.Limit
	IPBurst             int
	// MaxEntries caps every table; when it is reached, idle and then arbitrary entries are dropped.
	MaxEntries int
	Now        func() time.Time

	mu       sync.Mutex
	pairs    map[string]*failures // kind, name and address prefix
	accounts map[string]*account  // normalised username
	ips      map[string]*ipLimit  // address prefix
	lastGC   time.Time
}

type failures struct {
	count int
	until time.Time
	last  time.Time
}

type account struct {
	failures
	known map[string]time.Time // address prefix -> last successful sign-in
}

type ipLimit struct {
	lim  *rate.Limiter
	last time.Time
}

// NewGuard returns a Guard with defaults: 5 free failures per username and address, then 30s
// doubling up to 15 minutes; 20 free failures per username over all addresses; 10 attempts in a
// burst and 1 every 6 seconds per address.
func NewGuard() *Guard {
	return &Guard{
		FreeFailures:        5,
		AccountFreeFailures: 20,
		MaxLockout:          15 * time.Minute,
		PerIP:               rate.Every(6 * time.Second),
		IPBurst:             10,
		MaxEntries:          50000,
		pairs:               map[string]*failures{},
		accounts:            map[string]*account{},
		ips:                 map[string]*ipLimit{},
	}
}

func (g *Guard) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// userKey normalises a username for use as a key.
func userKey(username string) string {
	k := strings.ToLower(strings.TrimSpace(username))
	if len(k) > maxNameLen {
		k = k[:maxNameLen]
		// do not leave half a character at the end
		k = strings.ToValidUTF8(k, "")
	}
	return k
}

// addrKey is the bucket of a client address: IPv4 as is, IPv6 (also IPv4-mapped) by its /64.
func addrKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		if ap, err2 := netip.ParseAddrPort(ip); err2 == nil {
			a = ap.Addr()
		} else {
			if len(ip) > 64 {
				ip = ip[:64]
			}
			return ip
		}
	}
	a = a.WithZone("").Unmap()
	if a.Is4() {
		return a.String()
	}
	p, _ := a.Prefix(64)
	return p.String()
}

func pairKey(kind, name, addr string) string { return kind + "\x00" + name + "\x00" + addr }

// Check returns how long a login attempt for a user from an address must wait (0 if none), and
// takes one attempt from the address' bucket.
func (g *Guard) Check(username, ip string) time.Duration {
	name, addr := userKey(username), addrKey(ip)
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if f := g.pairs[pairKey("u", name, addr)]; f != nil && now.Before(f.until) {
		return f.until.Sub(now)
	}
	if a := g.accounts[name]; a != nil && now.Before(a.until) && !a.knows(addr, now) {
		return a.until.Sub(now)
	}
	return g.takeIP(addr, now)
}

// Fail counts a failed attempt for a user from an address, e.g. a wrong password or second factor.
func (g *Guard) Fail(username, ip string) {
	name, addr := userKey(username), addrKey(ip)
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.countFailure(g.pair(pairKey("u", name, addr), now), g.FreeFailures, now)
	g.countFailure(&g.account(name, now).failures, g.AccountFreeFailures, now)
}

// Succeed clears a user's failures, to be called once the sign-in is complete (after the second
// factor, if there is one), and remembers the address as known for the user.
func (g *Guard) Succeed(username, ip string) {
	name, addr := userKey(username), addrKey(ip)
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	delete(g.pairs, pairKey("u", name, addr))
	a := g.account(name, now)
	a.failures = failures{last: now}
	if _, ok := a.known[addr]; !ok && len(a.known) >= maxKnownAddrs {
		oldest, first := "", true
		var ot time.Time
		for k, t := range a.known {
			if first || t.Before(ot) {
				oldest, ot, first = k, t, false
			}
		}
		delete(a.known, oldest)
	}
	a.known[addr] = now
}

// CheckKey is Check for a credential that is verified on every request: key is a name for the
// kind of credential, e.g. "opds:alice". Call it only after the credential was found invalid. It
// returns how long the address must wait, and takes one attempt from the address' bucket.
func (g *Guard) CheckKey(key, ip string) time.Duration {
	name, addr := userKey(key), addrKey(ip)
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if f := g.pairs[pairKey("k", name, addr)]; f != nil && now.Before(f.until) {
		return f.until.Sub(now)
	}
	return g.takeIP(addr, now)
}

// FailKey counts a failed attempt for key from an address.
func (g *Guard) FailKey(key, ip string) {
	name, addr := userKey(key), addrKey(ip)
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.countFailure(g.pair(pairKey("k", name, addr), now), g.FreeFailures, now)
}

// SucceedKey clears the failures of key from an address.
func (g *Guard) SucceedKey(key, ip string) {
	name, addr := userKey(key), addrKey(ip)
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.pairs, pairKey("k", name, addr))
}

// Allow takes one attempt from the address' bucket, for endpoints that are not tied to a username
// (such as first-time setup). It returns how long to wait if the bucket is empty.
func (g *Guard) Allow(ip string) time.Duration {
	addr := addrKey(ip)
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.takeIP(addr, g.now())
}

func (a *account) knows(addr string, now time.Time) bool {
	t, ok := a.known[addr]
	return ok && now.Sub(t) < knownAddrTTL
}

// countFailure adds a failure and sets the waiting time. The caller holds the lock.
func (g *Guard) countFailure(f *failures, free int, now time.Time) {
	if now.Sub(f.last) > failureDecay && !now.Before(f.until) {
		f.count = 0
	}
	f.count++
	f.last = now
	if over := f.count - free; over > 0 {
		wait := 30 * time.Second << min(over-1, 10)
		f.until = now.Add(min(wait, g.MaxLockout))
	}
}

func (g *Guard) pair(key string, now time.Time) *failures {
	f := g.pairs[key]
	if f == nil {
		g.collect(now)
		makeRoom(g.pairs, g.max(), func(f *failures) bool { return f.idle(now) })
		f = &failures{}
		g.pairs[key] = f
	}
	return f
}

func (g *Guard) account(name string, now time.Time) *account {
	a := g.accounts[name]
	if a == nil {
		g.collect(now)
		makeRoom(g.accounts, g.max(), func(a *account) bool { return a.idle(now) })
		a = &account{known: map[string]time.Time{}}
		g.accounts[name] = a
	}
	return a
}

func (g *Guard) takeIP(addr string, now time.Time) time.Duration {
	l := g.ips[addr]
	if l == nil {
		g.collect(now)
		makeRoom(g.ips, g.max(), func(l *ipLimit) bool { return now.Sub(l.last) > failureDecay })
		l = &ipLimit{lim: rate.NewLimiter(g.PerIP, g.IPBurst)}
		g.ips[addr] = l
	}
	l.last = now
	r := l.lim.ReserveN(now, 1)
	if d := r.DelayFrom(now); d > 0 {
		r.CancelAt(now)
		return d
	}
	return 0
}

func (g *Guard) max() int {
	if g.MaxEntries > 0 {
		return g.MaxEntries
	}
	return 50000
}

func (f *failures) idle(now time.Time) bool {
	return now.Sub(f.last) > failureDecay && !now.Before(f.until)
}

// idle reports whether an account can be forgotten: no recent failures and no known address.
func (a *account) idle(now time.Time) bool {
	if !a.failures.idle(now) {
		return false
	}
	for k, t := range a.known {
		if now.Sub(t) >= knownAddrTTL {
			delete(a.known, k)
		}
	}
	return len(a.known) == 0
}

// collect drops idle entries, at most once a minute and only when the tables have grown beyond a
// fifth of their cap, so normal load does not pay for it.
func (g *Guard) collect(now time.Time) {
	if len(g.pairs)+len(g.accounts)+len(g.ips) < g.max()/5 || now.Sub(g.lastGC) < time.Minute {
		return
	}
	g.lastGC = now
	for k, f := range g.pairs {
		if f.idle(now) {
			delete(g.pairs, k)
		}
	}
	for k, a := range g.accounts {
		if a.idle(now) {
			delete(g.accounts, k)
		}
	}
	for k, l := range g.ips {
		if now.Sub(l.last) > failureDecay {
			delete(g.ips, k)
		}
	}
}

// makeRoom keeps m below limit before an entry is added: it drops idle entries first and, if that
// does not help, a tenth of the entries (arbitrary ones), so the cost is paid once per many inserts.
func makeRoom[V any](m map[string]V, limit int, idle func(V) bool) {
	if len(m) < limit {
		return
	}
	for k, v := range m {
		if idle(v) {
			delete(m, k)
		}
	}
	n := len(m) - limit*9/10
	for k := range m {
		if n <= 0 {
			break
		}
		delete(m, k)
		n--
	}
}
