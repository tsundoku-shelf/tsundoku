package secrets

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestBox(t *testing.T) {
	dir := t.TempDir()
	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Join(dir, KeyFile)); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", st, err)
	}
	sealed := b.Seal([]byte("hello"), "totp:1")
	b2, err := Load(dir) // same key on the next start
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b2.Open(sealed, "totp:1"); err != nil || !bytes.Equal(got, []byte("hello")) {
		t.Fatalf("open: %q %v", got, err)
	}
	if _, err := b2.Open(sealed, "totp:2"); err == nil {
		t.Error("opened with another context")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := b2.Open(sealed, "totp:1"); err == nil {
		t.Error("opened a modified value")
	}
}
