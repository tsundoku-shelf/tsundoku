package auth

import (
	"crypto/rand"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

// CeremonyKind tells what a pending ceremony is for.
type CeremonyKind int

const (
	// CeremonyMFA: the password was right; the login waits for a second factor.
	CeremonyMFA CeremonyKind = iota + 1
	// CeremonyPasskeyLogin: a passkey sign-in without username or password.
	CeremonyPasskeyLogin
	// CeremonyPasskeyRegister: a signed-in user adds a passkey.
	CeremonyPasskeyRegister
	// CeremonyOIDC: the browser was sent to the single sign-on provider and will come back.
	CeremonyOIDC
)

// CeremonyTTL is how long a pending step may take.
const CeremonyTTL = 5 * time.Minute

// maxCeremonyAttempts is how many wrong codes a pending MFA login allows before it must restart.
const maxCeremonyAttempts = 5

// Ceremony is state kept on the server between two requests of a multi-step login or passkey
// registration. The browser only holds its random id, in an HttpOnly cookie.
type Ceremony struct {
	Kind       CeremonyKind
	UserID     int64 // 0 for a passkey login, where the user is not known yet
	Persistent bool  // "stay signed in", carried from the first step
	WebAuthn   *webauthn.SessionData
	Name       string // name for a passkey being registered
	// OIDC: state and nonce sent to the provider, and the PKCE code verifier.
	State, Nonce, Verifier string
	// TTL overrides CeremonyTTL.
	TTL      time.Duration
	expires  time.Time
	attempts int
}

// Ceremonies holds pending ceremonies in memory; a restart just means starting over.
type Ceremonies struct {
	mu  sync.Mutex
	m   map[string]*Ceremony
	Now func() time.Time
}

func (cs *Ceremonies) now() time.Time {
	if cs.Now != nil {
		return cs.Now()
	}
	return time.Now()
}

// Start stores c and returns its id.
func (cs *Ceremonies) Start(c *Ceremony) string {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	now := cs.now()
	if cs.m == nil {
		cs.m = map[string]*Ceremony{}
	}
	for id, old := range cs.m {
		if now.After(old.expires) {
			delete(cs.m, id)
		}
	}
	id := rand.Text()
	ttl := CeremonyTTL
	if c.TTL > 0 {
		ttl = c.TTL
	}
	c.expires = now.Add(ttl)
	cs.m[id] = c
	return id
}

// Get returns the ceremony with id if it exists, has the kind and has not expired.
func (cs *Ceremonies) Get(id string, kind CeremonyKind) *Ceremony {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.m[id]
	if c == nil || c.Kind != kind || cs.now().After(c.expires) {
		return nil
	}
	return c
}

// Attempt reserves one answer for a pending ceremony before it is verified, so concurrent
// requests cannot exceed maxCeremonyAttempts. It returns false (and ends the ceremony) once the
// attempts are used up, or if the ceremony is gone. A correct answer should End the ceremony.
func (cs *Ceremonies) Attempt(id string, kind CeremonyKind) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.m[id]
	if c == nil || c.Kind != kind || cs.now().After(c.expires) {
		return false
	}
	if c.attempts >= maxCeremonyAttempts {
		delete(cs.m, id)
		return false
	}
	c.attempts++
	return true
}

// End removes a ceremony; each one completes at most once.
func (cs *Ceremonies) End(id string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	delete(cs.m, id)
}

// Take returns and removes the ceremony, so that it completes at most once even when two requests
// race for it.
func (cs *Ceremonies) Take(id string, kind CeremonyKind) *Ceremony {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.m[id]
	if c == nil || c.Kind != kind {
		return nil
	}
	delete(cs.m, id)
	if cs.now().After(c.expires) {
		return nil
	}
	return c
}

// SetWebAuthn attaches WebAuthn session data to a pending ceremony.
func (cs *Ceremonies) SetWebAuthn(id string, s *webauthn.SessionData) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c := cs.m[id]; c != nil {
		c.WebAuthn = s
	}
}

// TakeWebAuthn returns and clears the WebAuthn session data of a ceremony, so that each challenge
// is answered at most once.
func (cs *Ceremonies) TakeWebAuthn(id string) *webauthn.SessionData {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c := cs.m[id]
	if c == nil {
		return nil
	}
	s := c.WebAuthn
	c.WebAuthn = nil
	return s
}
