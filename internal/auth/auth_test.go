package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

func TestPasswordHash(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Errorf("hash format: %s", h)
	}
	if ok, rehash := VerifyPassword("correct horse battery", h); !ok || rehash {
		t.Errorf("verify: ok=%v rehash=%v", ok, rehash)
	}
	if ok, _ := VerifyPassword("correct horse batterY", h); ok {
		t.Error("wrong password accepted")
	}
	if ok, _ := VerifyPassword("", ""); ok {
		t.Error("empty hash accepted")
	}
	// Hashes with weaker parameters are still accepted, and flagged for an upgrade.
	weak := "$argon2id$v=19$m=19456,t=2,p=1$c29tZXNhbHRzb21lc2FsdA$" // key appended below
	salt, _ := b64.DecodeString("c29tZXNhbHRzb21lc2FsdA")
	weak += b64.EncodeToString(derive("pw", salt, argonParams{Memory: 19456, Time: 2, Threads: 1, KeyLen: 32}))
	if ok, rehash := VerifyPassword("pw", weak); !ok || !rehash {
		t.Errorf("weak hash: ok=%v rehash=%v", ok, rehash)
	}
}

func TestCheckPassword(t *testing.T) {
	for pw, want := range map[string]error{
		"short":                    ErrPasswordTooShort,
		"aaaaaaaaaaaaaaaa":         ErrPasswordWeak,
		"Mustermann1234":           ErrPasswordWeak, // same as username
		"my tsundoku password":     ErrPasswordWeak,
		"correct horse battery":    nil,
		"ÄÖÜ äöü ß 漢字 ok":          nil,
		strings.Repeat("ab", 1000): ErrPasswordTooLong,
	} {
		if got := CheckPassword(pw, "mustermann1234"); got != want {
			t.Errorf("%q: got %v, want %v", pw, got, want)
		}
	}
}

func TestGuard(t *testing.T) {
	now := time.Unix(0, 0)
	g := NewGuard()
	g.Now = func() time.Time { return now }
	const ip = "1.1.1.1"
	for range 5 {
		if g.Check("alice", ip) != 0 {
			t.Fatal("throttled too early")
		}
		g.Fail("alice", ip)
	}
	g.Fail("alice", ip)
	if d := g.Check("alice", ip); d != 30*time.Second {
		t.Errorf("after 6 failures: %v", d)
	}
	if g.Check("bob", ip) != 0 {
		t.Error("other users are not affected")
	}
	if g.Check("alice", "2.2.2.2") != 0 {
		t.Error("other addresses are not affected")
	}
	now = now.Add(31 * time.Second)
	g.Fail("alice", ip)
	if d := g.Check("alice", ip); d != time.Minute {
		t.Errorf("backoff doubles: %v", d)
	}
	for range 20 {
		g.Fail("alice", ip)
	}
	if d := g.Check("alice", ip); d != g.MaxLockout {
		t.Errorf("capped: %v", d)
	}
	g.Succeed("alice", ip)
	if g.Check("alice", ip) != 0 {
		t.Error("Succeed did not clear")
	}

	// Per address: a burst of 10, then one attempt every 6 seconds.
	for i := range 10 {
		if g.Allow("9.9.9.9") != 0 {
			t.Fatalf("attempt %d throttled", i)
		}
	}
	if g.Allow("9.9.9.9") == 0 {
		t.Error("burst not limited")
	}
	now = now.Add(6 * time.Second)
	if g.Allow("9.9.9.9") != 0 {
		t.Error("bucket did not refill")
	}
}

func TestAgeRatings(t *testing.T) {
	conn, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for rating, want := range map[string]any{
		"Everyone": int64(0), "G": int64(0), "Kids to Adults": int64(0), "Everyone 10+": int64(10),
		"PG": int64(8), "PG-13": int64(13), "Teen": int64(13), "T": int64(13), "MA15+": int64(15),
		"FSK 16": int64(16), "16": int64(16), "16+": int64(16), "PEGI 12": int64(12), "M": int64(17),
		"Mature 17+": int64(17), "Adults Only 18+": int64(18), "R18+": int64(18), "X18+": int64(18),
		"Rating Pending": nil, "Unknown": nil, "": nil,
	} {
		var got any
		if _, err := conn.Exec(`INSERT INTO libraries (name, root_path, kind) VALUES ('l', ?, 'book')`, "/"+rating); err != nil {
			t.Fatal(err)
		}
		_, err := conn.Exec(`INSERT INTO books (library_id, path, format, title, size_bytes, age_rating)
			VALUES ((SELECT id FROM libraries WHERE root_path = ?), ?, 'epub', 't', 1, ?)`, "/"+rating, "/"+rating+"/b", rating)
		if err != nil {
			t.Fatal(err)
		}
		conn.QueryRow(`SELECT age_min FROM books WHERE path = ?`, "/"+rating+"/b").Scan(&got)
		if got != want {
			t.Errorf("%q: got %v, want %v", rating, got, want)
		}
	}
}

func TestSetupToken(t *testing.T) {
	var s SetupToken
	if s.Check("") {
		t.Error("empty token accepted before Generate")
	}
	tok := s.Generate()
	if len(tok) != 23 || !s.Check(tok) || !s.Check(strings.ToLower(strings.ReplaceAll(tok, "-", " "))) {
		t.Errorf("token %q", tok)
	}
	s.Clear()
	if s.Check(tok) {
		t.Error("token accepted after Clear")
	}
}

func TestTOTP(t *testing.T) {
	// RFC 6238 appendix B, SHA-1, truncated to 6 digits.
	secret := []byte("12345678901234567890")
	for ts, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := totpCode(secret, uint64(ts)/30); got != want {
			t.Errorf("t=%d: got %s, want %s", ts, got, want)
		}
	}
	now := time.Unix(1234567890, 0)
	if step, ok := totpMatch(secret, "005924", now, 0); !ok || step != 1234567890/30 {
		t.Error("current code rejected")
	}
	if _, ok := totpMatch(secret, totpCode(secret, 1234567890/30-1), now, 0); !ok {
		t.Error("previous step rejected")
	}
	if _, ok := totpMatch(secret, totpCode(secret, 1234567890/30-2), now, 0); ok {
		t.Error("code two steps old accepted")
	}
	if _, ok := totpMatch(secret, "005924", now, 1234567890/30); ok {
		t.Error("replayed code accepted")
	}
	if uri := totpURI(secret, "jens"); !strings.HasPrefix(uri, "otpauth://totp/Tsundoku:jens?") || !strings.Contains(uri, "issuer=Tsundoku") {
		t.Errorf("uri %s", uri)
	}
}

func TestCeremonyAttemptsAreCapped(t *testing.T) {
	cs := &Ceremonies{}
	id := cs.Start(&Ceremony{Kind: CeremonyMFA, UserID: 1})
	for i := range maxCeremonyAttempts {
		if !cs.Attempt(id, CeremonyMFA) {
			t.Fatalf("attempt %d refused", i)
		}
	}
	if cs.Attempt(id, CeremonyMFA) {
		t.Error("attempt beyond the limit allowed")
	}
	if cs.Get(id, CeremonyMFA) != nil {
		t.Error("ceremony still pending after the limit")
	}

	// Concurrent attempts never get more than the limit.
	id = cs.Start(&Ceremony{Kind: CeremonyMFA, UserID: 1})
	var granted atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if cs.Attempt(id, CeremonyMFA) {
				granted.Add(1)
			}
		}()
	}
	wg.Wait()
	if granted.Load() != maxCeremonyAttempts {
		t.Errorf("granted %d attempts, want %d", granted.Load(), maxCeremonyAttempts)
	}
}

func TestLoginKeepsFailuresUntilSucceed(t *testing.T) {
	conn, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	s := &Store{DB: conn}
	ctx := context.Background()
	if _, err := s.CreateUser(ctx, NewUser{Username: "alice", Password: "correct horse battery", Role: RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	g := NewGuard()
	g.IPBurst = 1000
	for range 5 {
		g.Fail("alice", "1.1.1.1") // e.g. wrong second factors
	}
	// A correct password alone does not clear them ...
	if _, err := s.Login(ctx, g, "alice", "correct horse battery", "1.1.1.1"); err != nil {
		t.Fatal(err)
	}
	g.Fail("alice", "1.1.1.1")
	_, err = s.Login(ctx, g, "alice", "correct horse battery", "1.1.1.1")
	var te *ThrottledError
	if !errors.As(err, &te) {
		t.Fatalf("want ThrottledError, got %v", err)
	}
	// ... only Succeed does.
	g.Succeed("alice", "1.1.1.1")
	if _, err := s.Login(ctx, g, "alice", "correct horse battery", "1.1.1.1"); err != nil {
		t.Fatal(err)
	}
}
