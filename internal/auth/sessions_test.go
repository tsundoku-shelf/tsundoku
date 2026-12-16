package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSessionLifetimeCap(t *testing.T) {
	ctx := context.Background()
	s, u, now := newAppStore(t)

	// A normal persistent session keeps the normal absolute lifetime.
	tok, normal, err := s.CreateSession(ctx, u.ID, true, "ua", "1.2.3.4")
	if err != nil {
		t.Fatal(err)
	}
	// A capped session (SSO) cannot outlive the cap, even when persistent.
	ssoTok, capped, err := s.CreateSessionMax(ctx, u.ID, true, "ua", "1.2.3.4", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if want := now.Add(24 * time.Hour); !capped.ExpiresAt.Equal(want) {
		t.Errorf("capped expires_at = %v, want %v", capped.ExpiresAt, want)
	}
	if !normal.ExpiresAt.Equal(now.Add(IdleTimeout)) {
		t.Errorf("normal expires_at = %v", normal.ExpiresAt)
	}

	// Active use within the cap keeps both alive and never extends the capped one beyond it.
	*now = now.Add(23 * time.Hour)
	if _, _, _, err := s.Authenticate(ctx, ssoTok, "1.2.3.4"); err != nil {
		t.Fatalf("capped session before cap: %v", err)
	}
	var abs string
	if err := s.DB.QueryRowContext(ctx, `SELECT absolute_expires_at FROM sessions WHERE id = ?`, capped.ID).Scan(&abs); err != nil {
		t.Fatal(err)
	}
	if want := fmtTime(capped.CreatedAt.Add(24 * time.Hour)); abs != want {
		t.Errorf("absolute_expires_at = %s, want %s", abs, want)
	}

	// After the cap the SSO session is gone (and deleted), the password session lives on.
	*now = now.Add(2 * time.Hour)
	if _, _, _, err := s.Authenticate(ctx, ssoTok, "1.2.3.4"); !errors.Is(err, ErrNoSession) {
		t.Errorf("capped session after cap: %v", err)
	}
	var n int
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE id = ?`, capped.ID).Scan(&n)
	if n != 0 {
		t.Error("expired capped session not deleted")
	}
	if _, _, _, err := s.Authenticate(ctx, tok, "1.2.3.4"); err != nil {
		t.Errorf("normal session after 25h: %v", err)
	}

	// Purge removes capped sessions past their cap too.
	_, _, err = s.CreateSessionMax(ctx, u.ID, false, "ua", "ip", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(2 * time.Hour)
	if err := s.PurgeExpiredSessions(ctx); err != nil {
		t.Fatal(err)
	}
	list, _ := s.Sessions(ctx, u.ID)
	if len(list) != 1 || list[0].ID != normal.ID {
		t.Errorf("sessions after purge: %+v", list)
	}
}

func TestIsSSOOnly(t *testing.T) {
	ctx := context.Background()
	s, local, _ := newAppStore(t)
	sso, err := s.CreateSSOUser(ctx, "bob", "Bob", RoleReader, "https://idp", "sub-1", "b@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if only, err := s.IsSSOOnly(ctx, sso); err != nil || !only {
		t.Errorf("SSO user: %v, %v", only, err)
	}
	if only, err := s.IsSSOOnly(ctx, local); err != nil || only {
		t.Errorf("local user: %v, %v", only, err)
	}
	// An SSO user who sets a local password is no longer SSO-only.
	if err := s.LinkIdentity(ctx, local.ID, "https://idp", "sub-2", ""); err != nil {
		t.Fatal(err)
	}
	if only, _ := s.IsSSOOnly(ctx, local); only {
		t.Error("user with password and identity counted as SSO-only")
	}
}
