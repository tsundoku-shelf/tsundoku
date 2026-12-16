package auth

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func testGuard() (*Guard, *time.Time) {
	now := time.Unix(1_000_000, 0)
	g := NewGuard()
	g.IPBurst = 1000
	g.Now = func() time.Time { return now }
	return g, &now
}

func TestGuardOtherAddressCannotLockOut(t *testing.T) {
	g, _ := testGuard()
	for range 10 {
		g.Fail("alice", "203.0.113.9")
	}
	if g.Check("alice", "203.0.113.9") == 0 {
		t.Fatal("attacker not throttled")
	}
	if d := g.Check("alice", "198.51.100.7"); d != 0 {
		t.Errorf("real user locked out from another address: %v", d)
	}
}

func TestGuardAccountLimitAndKnownAddresses(t *testing.T) {
	g, now := testGuard()
	g.Succeed("alice", "198.51.100.7") // the user's usual address
	// A botnet: every failure from a different address.
	for i := range 21 {
		g.Fail("alice", fmt.Sprintf("10.0.0.%d", i))
	}
	if g.Check("alice", "10.9.9.9") == 0 {
		t.Error("distributed guessing not throttled per username")
	}
	if d := g.Check("alice", "198.51.100.7"); d != 0 {
		t.Errorf("known address held back: %v", d)
	}
	if g.Check("bob", "10.9.9.9") != 0 {
		t.Error("other user affected")
	}
	*now = now.Add(knownAddrTTL + time.Hour)
	g.Fail("alice", "10.1.1.1")
	g.Fail("alice", "10.1.1.1") // keep the lock fresh after the long jump
	for range 25 {
		g.Fail("alice", "10.2.2.2")
	}
	if g.Check("alice", "198.51.100.7") == 0 {
		t.Error("known address did not expire")
	}
	// Succeed clears the account counter.
	g.Succeed("alice", "198.51.100.7")
	if g.Check("alice", "10.9.9.9") != 0 {
		t.Error("Succeed did not clear the username counter")
	}
}

func TestGuardKnownAddressesBounded(t *testing.T) {
	g, now := testGuard()
	for i := range 20 {
		g.Succeed("alice", fmt.Sprintf("10.0.0.%d", i))
		*now = now.Add(time.Minute)
	}
	if n := len(g.accounts["alice"].known); n != maxKnownAddrs {
		t.Errorf("known addresses: %d", n)
	}
	if _, ok := g.accounts["alice"].known["10.0.0.19"]; !ok {
		t.Error("newest address was dropped")
	}
}

func TestGuardMFAFailuresSurvivePasswordStep(t *testing.T) {
	g, _ := testGuard()
	for range 6 {
		g.Fail("alice", "1.1.1.1")
	}
	// Checking again (the password step of a new login) does not clear anything.
	if g.Check("alice", "1.1.1.1") == 0 {
		t.Error("failures were reset")
	}
}

func TestAddrKey(t *testing.T) {
	for in, want := range map[string]string{
		"192.0.2.1":                 "192.0.2.1",
		"192.0.2.1:5555":            "192.0.2.1",
		"::ffff:192.0.2.1":          "192.0.2.1",
		"2001:db8:1:2:aaaa::1":      "2001:db8:1:2::/64",
		"2001:db8:1:2:bbbb:cccc::9": "2001:db8:1:2::/64",
		"[2001:db8:1:2::5]:80":      "2001:db8:1:2::/64",
		"fe80::1%eth0":              "fe80::/64",
		"2001:db8:1:3::1":           "2001:db8:1:3::/64",
	} {
		if got := addrKey(in); got != want {
			t.Errorf("addrKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGuardIPv6SharesBucket(t *testing.T) {
	g, _ := testGuard()
	for range 6 {
		g.Fail("alice", "2001:db8:1:2::1")
	}
	if g.Check("alice", "2001:db8:1:2:ffff::7") == 0 {
		t.Error("same /64 should share the lock")
	}
	if g.Check("alice", "2001:db8:1:3::1") != 0 {
		t.Error("different /64 should not")
	}
	g2, _ := testGuard()
	g2.IPBurst = 2
	g2.Allow("2001:db8::1")
	g2.Allow("2001:db8::2")
	if g2.Allow("2001:db8::3") == 0 {
		t.Error("address bucket is not shared in a /64")
	}
}

func TestGuardLongUsernamesTruncated(t *testing.T) {
	g, _ := testGuard()
	long := strings.Repeat("A", 100_000)
	if k := userKey(long); len(k) != maxNameLen || k != strings.ToLower(long[:maxNameLen]) {
		t.Errorf("key length %d", len(k))
	}
	if got := userKey("  Alice "); got != "alice" {
		t.Errorf("%q", got)
	}
	if k := userKey(strings.Repeat("ä", 200)); len(k) > maxNameLen || strings.ContainsRune(k, '�') {
		t.Errorf("bad truncation: %d", len(k))
	}
	for range 6 {
		g.Fail(long+"x", "1.1.1.1")
	}
	if g.Check(long+"y", "1.1.1.1") == 0 {
		t.Error("names with the same prefix should share a key")
	}
}

func TestGuardMapsBounded(t *testing.T) {
	g, now := testGuard()
	g.MaxEntries = 100
	for i := range 1000 {
		g.Fail(fmt.Sprintf("user%d", i), fmt.Sprintf("10.1.%d.%d", i/250, i%250))
		g.FailKey(fmt.Sprintf("opds:user%d", i), fmt.Sprintf("10.2.%d.%d", i/250, i%250))
		g.Check(fmt.Sprintf("user%d", i), fmt.Sprintf("10.3.%d.%d", i/250, i%250))
		*now = now.Add(time.Millisecond)
	}
	if len(g.pairs) > 100 || len(g.accounts) > 100 || len(g.ips) > 100 {
		t.Errorf("maps grew: %d %d %d", len(g.pairs), len(g.accounts), len(g.ips))
	}
	// Idle entries are collected.
	*now = now.Add(2 * time.Hour)
	g.Fail("late", "1.2.3.4")
	g.collect(*now)
	if len(g.pairs) > 2 || len(g.accounts) > 2 {
		t.Errorf("idle entries kept: %d %d", len(g.pairs), len(g.accounts))
	}
}

func TestGuardKeyVariants(t *testing.T) {
	g, _ := testGuard()
	for range 6 {
		g.FailKey("kobo", "1.1.1.1")
	}
	if g.CheckKey("kobo", "1.1.1.1") == 0 {
		t.Error("not locked")
	}
	if g.CheckKey("kobo", "2.2.2.2") != 0 {
		t.Error("other address locked")
	}
	g.SucceedKey("kobo", "1.1.1.1")
	if g.CheckKey("kobo", "1.1.1.1") != 0 {
		t.Error("success did not reset")
	}
}
