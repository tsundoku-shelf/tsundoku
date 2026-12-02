package auth

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TOTP after RFC 6238 with the parameters every authenticator app supports: HMAC-SHA1, 6 digits,
// 30-second steps. One step of clock drift is accepted either way.
const (
	totpPeriod = 30
	totpDigits = 6
	totpSkew   = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func totpCode(secret []byte, step uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], step)
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, v%1_000_000)
}

// totpMatch returns the time step a code belongs to, if it is valid at t and newer than lastStep.
func totpMatch(secret []byte, code string, t time.Time, lastStep uint64) (uint64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != totpDigits {
		return 0, false
	}
	now := uint64(t.Unix()) / totpPeriod
	var found uint64
	ok := 0
	for d := -totpSkew; d <= totpSkew; d++ {
		step := uint64(int64(now) + int64(d))
		if step <= lastStep {
			continue // replay of an already used code
		}
		if subtle.ConstantTimeCompare([]byte(totpCode(secret, step)), []byte(code)) == 1 {
			found, ok = step, 1
		}
	}
	return found, ok == 1
}

// totpURI is what authenticator apps read from the QR code.
func totpURI(secret []byte, username string) string {
	label := url.PathEscape("Tsundoku:" + username)
	q := url.Values{}
	q.Set("secret", b32.EncodeToString(secret))
	q.Set("issuer", "Tsundoku")
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// TOTPCode returns the code for a base32 secret at time t, as an authenticator app shows it.
// The server never needs it; it is for tests and tools.
func TOTPCode(secretBase32 string, t time.Time) (string, error) {
	secret, err := b32.DecodeString(strings.ToUpper(secretBase32))
	if err != nil {
		return "", err
	}
	return totpCode(secret, uint64(t.Unix())/totpPeriod), nil
}
