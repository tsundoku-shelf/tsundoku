package auth

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/db"
)

func newAppStore(t *testing.T) (*Store, *User, *time.Time) {
	t.Helper()
	conn, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := &Store{DB: conn, Now: func() time.Time { return now }}
	u, err := s.CreateUser(context.Background(), NewUser{Username: "Alice", Password: "correct horse battery", Role: RoleReader})
	if err != nil {
		t.Fatal(err)
	}
	return s, u, &now
}

func TestAppPasswordLifecycle(t *testing.T) {
	ctx := context.Background()
	s, u, now := newAppStore(t)
	secret, ap, err := s.CreateAppPassword(ctx, u.ID, AppKindOPDS, "  Boox  ", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^([a-z2-9]{4}-){5}[a-z2-9]{4}$`).MatchString(secret) || strings.ContainsAny(secret, "lo01") {
		t.Errorf("secret format: %q", secret)
	}
	if ap.Name != "Boox" || ap.Hint != strings.ReplaceAll(secret, "-", "")[20:] || ap.Libraries == nil {
		t.Errorf("app password: %+v", ap)
	}
	var stored []byte
	if err := s.DB.QueryRow(`SELECT token_hash FROM app_passwords`).Scan(&stored); err != nil || strings.Contains(string(stored), secret) {
		t.Fatalf("hash stored: %v", err)
	}

	// Input is normalised: case, spaces, missing dashes; username case-insensitive.
	for _, in := range []string{secret, strings.ToUpper(secret), strings.ReplaceAll(secret, "-", ""), strings.ReplaceAll(secret, "-", " ")} {
		got, gap, err := s.AuthenticateAppPasswordFor(ctx, AppKindOPDS, "aLICE", in, "1.2.3.4")
		if err != nil || got.ID != u.ID || gap.ID != ap.ID {
			t.Fatalf("auth %q: %v", in, err)
		}
	}
	if _, _, err := s.AuthenticateAppPasswordFor(ctx, AppKindOPDS, "bob", secret, ""); !errors.Is(err, ErrNoAppPassword) {
		t.Errorf("wrong username: %v", err)
	}
	if _, _, err := s.AuthenticateAppPasswordFor(ctx, AppKindOPDS, "", secret, ""); !errors.Is(err, ErrNoAppPassword) {
		t.Errorf("empty username: %v", err)
	}
	if _, _, err := s.AuthenticateAppPassword(ctx, AppKindKobo, secret, ""); !errors.Is(err, ErrNoAppPassword) {
		t.Errorf("wrong kind: %v", err)
	}

	// last_used is touched at most every five minutes.
	list, _ := s.ListAppPasswords(ctx, u.ID)
	if list[0].LastUsedAt == nil || list[0].LastIP != "1.2.3.4" {
		t.Fatalf("last use: %+v", list[0])
	}
	*now = now.Add(time.Minute)
	s.AuthenticateAppPassword(ctx, AppKindOPDS, secret, "5.6.7.8")
	if l, _ := s.ListAppPasswords(ctx, u.ID); l[0].LastIP != "1.2.3.4" {
		t.Error("touched too early")
	}
	*now = now.Add(5 * time.Minute)
	s.AuthenticateAppPassword(ctx, AppKindOPDS, secret, "5.6.7.8")
	if l, _ := s.ListAppPasswords(ctx, u.ID); l[0].LastIP != "5.6.7.8" {
		t.Error("not touched")
	}

	// Disabled users.
	s.DB.Exec(`UPDATE users SET disabled = 1`)
	if _, _, err := s.AuthenticateAppPassword(ctx, AppKindOPDS, secret, ""); !errors.Is(err, ErrNoAppPassword) {
		t.Errorf("disabled: %v", err)
	}
	s.DB.Exec(`UPDATE users SET disabled = 0`)

	// Revocation, only for the owner.
	if err := s.DeleteAppPassword(ctx, u.ID+1, ap.ID); !errors.Is(err, ErrNoAppPassword) {
		t.Errorf("foreign delete: %v", err)
	}
	if err := s.DeleteAppPassword(ctx, u.ID, ap.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AuthenticateAppPassword(ctx, AppKindOPDS, secret, ""); !errors.Is(err, ErrNoAppPassword) {
		t.Errorf("revoked: %v", err)
	}
}

func TestAppPasswordKoboAndValidation(t *testing.T) {
	ctx := context.Background()
	s, u, _ := newAppStore(t)
	s.DB.Exec(`INSERT INTO libraries (id, name, root_path, kind) VALUES (1, 'a', '/a', 'book'), (2, 'b', '/b', 'book')`)
	secret, ap, err := s.CreateAppPassword(ctx, u.ID, AppKindKobo, "Clara", []int64{2, 1, 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) != 43 || strings.ContainsAny(secret, "/+=") {
		t.Errorf("kobo secret: %q", secret)
	}
	_, got, err := s.AuthenticateAppPassword(ctx, AppKindKobo, secret, "")
	if err != nil || len(got.Libraries) != 2 || got.Libraries[0] != 1 {
		t.Fatalf("libraries: %+v %v", got, err)
	}
	// Kobo secrets are case-sensitive.
	if _, _, err := s.AuthenticateAppPassword(ctx, AppKindKobo, strings.ToUpper(secret), ""); err == nil {
		t.Error("case folded")
	}
	list, _ := s.ListAppPasswords(ctx, u.ID)
	if len(list) != 1 || list[0].ID != ap.ID || len(list[0].Libraries) != 2 {
		t.Errorf("list: %+v", list)
	}
	s.DB.Exec(`DELETE FROM libraries WHERE id = 1`)
	list, _ = s.ListAppPasswords(ctx, u.ID)
	if len(list[0].Libraries) != 1 {
		t.Errorf("library cascade: %+v", list[0].Libraries)
	}

	for _, c := range []struct {
		kind, name string
		libs       []int64
	}{{"ftp", "x", nil}, {AppKindOPDS, "  ", nil}, {AppKindOPDS, strings.Repeat("ä", 65), nil}, {AppKindOPDS, "x", []int64{2}}, {AppKindKobo, "x", []int64{99}}} {
		if _, _, err := s.CreateAppPassword(ctx, u.ID, c.kind, c.name, c.libs); !errors.Is(err, ErrInvalidAppPassword) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	if _, _, err := s.CreateAppPassword(ctx, u.ID, AppKindOPDS, strings.Repeat("ä", 64), nil); err != nil {
		t.Errorf("64 runes: %v", err)
	}
	for i := 0; i < maxAppPasswordsPerUser-2; i++ {
		if _, _, err := s.CreateAppPassword(ctx, u.ID, AppKindOPDS, "d", nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.CreateAppPassword(ctx, u.ID, AppKindOPDS, "d", nil); !errors.Is(err, ErrInvalidAppPassword) {
		t.Errorf("limit: %v", err)
	}
	// Deleting the user removes their app passwords.
	if _, err := s.DB.Exec(`DELETE FROM users WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM app_passwords`).Scan(&n)
	if n != 0 {
		t.Errorf("%d left", n)
	}
}
