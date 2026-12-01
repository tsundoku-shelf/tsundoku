package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters, following the second recommended option of RFC 9106 (64 MiB, 3 passes).
// Hashes made with older parameters are upgraded on the next successful login.
var defaultParams = argonParams{Memory: 64 * 1024, Time: 3, Threads: 4, KeyLen: 32}

type argonParams struct {
	Memory  uint32 // KiB
	Time    uint32
	Threads uint8
	KeyLen  uint32
}

// Each hash takes 64 MiB, so only a few run at once. More concurrent logins wait.
var hashSlots = make(chan struct{}, max(2, min(runtime.NumCPU(), 4)))

// Password policy (NIST SP 800-63B): a minimum length and no composition rules.
const (
	MinPasswordLength = 12
	MaxPasswordBytes  = 1024
)

var (
	ErrPasswordTooShort = fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	ErrPasswordTooLong  = fmt.Errorf("password must be at most %d bytes", MaxPasswordBytes)
	ErrPasswordWeak     = errors.New("password is too easy to guess")
)

// CheckPassword applies the password policy for a new password of the given user.
func CheckPassword(password, username string) error {
	switch {
	case utf8.RuneCountInString(password) < MinPasswordLength:
		return ErrPasswordTooShort
	case len(password) > MaxPasswordBytes:
		return ErrPasswordTooLong
	case strings.EqualFold(password, username), strings.Contains(strings.ToLower(password), "tsundoku"),
		distinctRunes(password) < 4:
		return ErrPasswordWeak
	}
	return nil
}

func distinctRunes(s string) int {
	seen := map[rune]struct{}{}
	for _, r := range s {
		seen[r] = struct{}{}
	}
	return len(seen)
}

// HashPassword returns an Argon2id hash in the PHC string format:
// $argon2id$v=19$m=65536,t=3,p=4$<salt>$<hash>
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	p := defaultParams
	key := derive(password, salt, p)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.Memory, p.Time, p.Threads,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// VerifyPassword reports whether password matches the PHC hash, and whether the hash should be
// replaced because it was made with weaker parameters.
func VerifyPassword(password, encoded string) (ok, rehash bool) {
	p, salt, want, err := parseHash(encoded)
	if err != nil {
		// Still spend the time of a real check, so a broken or empty hash is not observable.
		derive(password, dummySalt, defaultParams)
		return false, false
	}
	got := derive(password, salt, p)
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return false, false
	}
	return true, p != defaultParams
}

// burnHash runs one hash so that a login for an unknown user takes as long as for a known one.
func burnHash(password string) { derive(password, dummySalt, defaultParams) }

var dummySalt = []byte("tsundoku-dummy-salt")

var b64 = base64.RawStdEncoding

func derive(password string, salt []byte, p argonParams) []byte {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Threads, p.KeyLen)
}

func parseHash(s string) (p argonParams, salt, key []byte, err error) {
	parts := strings.Split(s, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return p, nil, nil, errors.New("not an argon2id hash")
	}
	var v int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return p, nil, nil, errors.New("unsupported argon2 version")
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &p.Threads); err != nil {
		return p, nil, nil, err
	}
	if p.Memory < 8*1024 || p.Memory > 1024*1024 || p.Time < 1 || p.Time > 16 || p.Threads < 1 {
		return p, nil, nil, errors.New("argon2 parameters out of range")
	}
	if salt, err = b64.DecodeString(parts[4]); err != nil {
		return p, nil, nil, err
	}
	if key, err = b64.DecodeString(parts[5]); err != nil {
		return p, nil, nil, err
	}
	p.KeyLen = uint32(len(key))
	return p, salt, key, nil
}

// RandomPassword returns a random password for resets from the command line.
func RandomPassword() string {
	return strings.Join(splitEvery(rand.Text(), 5), "-") // 26 base32 chars, 130 bits
}

func splitEvery(s string, n int) []string {
	var out []string
	for len(s) > n {
		out = append(out, s[:n])
		s = s[n:]
	}
	return append(out, s)
}
