package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

var b64 = base64.RawURLEncoding

// testPasskey is a minimal software authenticator with one ES256 credential ("none" attestation).
type testPasskey struct {
	key    *ecdsa.PrivateKey
	id     []byte
	handle string // user handle, base64url
}

func newTestPasskey(t *testing.T) *testPasskey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &testPasskey{key: key, id: []byte("test-credential-0123456789")}
}

// authData returns the authenticator data for the test server's RP ID with user present and verified.
func authData(flags byte) []byte {
	rp := sha256.Sum256([]byte("example.com"))
	return append(rp[:], flags|0x05, 0, 0, 0, 0)
}

func clientData(t *testing.T, typ, challenge, origin string) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]string{"type": typ, "challenge": challenge, "origin": origin})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (p *testPasskey) response(t *testing.T, response map[string]string) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"id": b64.EncodeToString(p.id), "rawId": b64.EncodeToString(p.id), "type": "public-key", "response": response,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// register adds the passkey to the signed-in client's account and returns the answer's status.
func (p *testPasskey) register(t *testing.T, c *client, origin string) int {
	t.Helper()
	var opts struct {
		Challenge string
		User      struct{ ID string }
	}
	json.Unmarshal(c.mustDo("POST", "/api/v1/auth/passkeys/begin", `{"current_password":"`+adminPassword+`","name":"Phone"}`, 200).Body.Bytes(), &opts)
	p.handle = opts.User.ID
	point, err := p.key.PublicKey.Bytes() // 0x04, X, Y
	if err != nil {
		t.Fatal(err)
	}
	cose, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: point[1:33], -3: point[33:]})
	if err != nil {
		t.Fatal(err)
	}
	ad := append(authData(0x40), make([]byte, 16)...) // attested credential data, zero AAGUID
	ad = binary.BigEndian.AppendUint16(ad, uint16(len(p.id)))
	ad = append(append(ad, p.id...), cose...)
	att, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": ad})
	if err != nil {
		t.Fatal(err)
	}
	return c.do("POST", "/api/v1/auth/passkeys/finish", p.response(t, map[string]string{
		"clientDataJSON":    b64.EncodeToString(clientData(t, "webauthn.create", opts.Challenge, origin)),
		"attestationObject": b64.EncodeToString(att),
	})).Code
}

// signIn signs in with the passkey alone and returns the answer's status.
func (p *testPasskey) signIn(t *testing.T, ts *testServer, origin string) int {
	t.Helper()
	c := ts.client()
	var opts struct{ Challenge string }
	json.Unmarshal(c.mustDo("POST", "/api/v1/auth/passkey/begin", `{}`, 200).Body.Bytes(), &opts)
	cd := clientData(t, "webauthn.get", opts.Challenge, origin)
	ad := authData(0)
	hash := sha256.Sum256(cd)
	digest := sha256.Sum256(append(slices.Clone(ad), hash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, p.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return c.do("POST", "/api/v1/auth/passkey/finish", p.response(t, map[string]string{
		"clientDataJSON": b64.EncodeToString(cd), "authenticatorData": b64.EncodeToString(ad),
		"signature": b64.EncodeToString(sig), "userHandle": p.handle,
	})).Code
}

func TestAndroidOrigins(t *testing.T) {
	// The bytes 0xFB and 0xFF show the URL-safe alphabet; no padding.
	got := androidOrigins([]string{"FB:FF:" + strings.Repeat("00:", 29) + "01", "not a fingerprint", "AA:BB"})
	want := []string{"android:apk-key-hash:-_8" + strings.Repeat("A", 39) + "E"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPasskeyFromAndroidApp(t *testing.T) {
	withoutOfficialFingerprints(t)
	fp := strings.Repeat("AA:", 31) + "BB"
	ts := newTestServer(t)
	ts.h = New(Deps{
		DB: ts.db, Dist: ts.dist(), DataDir: ts.data, Setup: ts.setup, Box: ts.box, Guard: ts.guard,
		AndroidCertFingerprints: []string{fp},
	})
	admin := ts.admin()
	app := androidOrigins([]string{fp})[0]
	unknown := androidOrigins([]string{strings.Repeat("CC:", 31) + "DD"})[0]

	p := newTestPasskey(t)
	if code := p.register(t, admin, unknown); code != http.StatusBadRequest {
		t.Fatalf("registration from an unknown app: %d", code)
	}
	if code := p.register(t, admin, app); code != http.StatusCreated {
		t.Fatalf("registration from the app: %d", code)
	}
	for origin, want := range map[string]int{
		app:                        http.StatusOK,
		"http://example.com":       http.StatusOK,
		unknown:                    http.StatusUnauthorized,
		"http://other.example.com": http.StatusUnauthorized,
	} {
		if code := p.signIn(t, ts, origin); code != want {
			t.Errorf("sign-in from %s: %d, want %d", origin, code, want)
		}
	}
}
