// Package secrets encrypts small values at rest (passkey records, TOTP secrets, later credentials
// for download clients) with a key kept outside the database, in the data folder. A copy of the
// database alone, e.g. from a backup, then reveals none of them.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// KeyFile is the name of the key file in the data folder.
const KeyFile = "secret.key"

// Box seals and opens values with AES-256-GCM.
type Box struct {
	aead cipher.AEAD
	mac  []byte // derived from the key; signs values that are not secret but must not be forged
}

// Load reads the key from dataDir, creating it on first use.
func Load(dataDir string) (*Box, error) {
	p := filepath.Join(dataDir, KeyFile)
	key, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		// O_EXCL: if another process created the key meanwhile, use theirs.
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			return Load(dataDir)
		}
		if err != nil {
			return nil, err
		}
		if _, err := f.Write(key); err != nil {
			f.Close()
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("%s: want 32 bytes, got %d", p, len(key))
	}
	return New(key)
}

// New returns a Box for a 32-byte key.
func New(key []byte) (*Box, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	h := hmac.New(sha256.New, key)
	h.Write([]byte("tsundoku/signature"))
	return &Box{aead: aead, mac: h.Sum(nil)}, nil
}

// Seal encrypts plaintext. context is authenticated but not stored; Open needs the same value, so
// a sealed value cannot be moved to another row (e.g. pass "totp:<user id>").
func (b *Box) Seal(plaintext []byte, context string) []byte {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return b.aead.Seal(nonce, nonce, plaintext, []byte(context))
}

// Open decrypts a value made by Seal with the same context.
func (b *Box) Open(sealed []byte, context string) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("sealed value too short")
	}
	return b.aead.Open(nil, sealed[:n], sealed[n:], []byte(context))
}

// Sign returns a signature over parts, bound to context (e.g. "request-cover"). It is derived from
// the same key as Seal, so it cannot be made without the data folder's secret.
func (b *Box) Sign(context string, parts ...string) string {
	h := hmac.New(sha256.New, b.mac)
	h.Write([]byte(context))
	for _, p := range parts {
		h.Write([]byte{0})
		h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Verify reports whether sig is the signature Sign returns for context and parts.
func (b *Box) Verify(sig, context string, parts ...string) bool {
	return hmac.Equal([]byte(sig), []byte(b.Sign(context, parts...)))
}
