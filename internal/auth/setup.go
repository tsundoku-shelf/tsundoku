package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"strings"
	"sync"
)

// SetupToken guards first-time setup. While no account exists, anyone who can reach the server
// could otherwise claim the admin account; the token is only printed to the server log, so only
// whoever runs the server can finish setup.
type SetupToken struct {
	mu    sync.Mutex
	token string
}

// Generate creates a new token and returns it formatted for display (XXXXX-XXXXX-...).
func (t *SetupToken) Generate() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.token = rand.Text()[:20] // 100 bits
	return strings.Join(splitEvery(t.token, 5), "-")
}

// Check compares a token as typed by the user, ignoring case, dashes and spaces.
func (t *SetupToken) Check(input string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.token == "" {
		return false
	}
	norm := strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(input))
	return subtle.ConstantTimeCompare([]byte(norm), []byte(t.token)) == 1
}

// Clear invalidates the token once setup is done.
func (t *SetupToken) Clear() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.token = ""
}
