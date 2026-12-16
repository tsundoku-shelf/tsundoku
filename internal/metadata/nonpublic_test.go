package metadata

import (
	"net"
	"testing"
)

func TestIsNonPublicIP(t *testing.T) {
	for ip, want := range map[string]bool{
		"100.64.1.1": true, "100.127.255.255": true, "100.128.0.1": false, "100.63.255.255": false,
		"198.18.0.1": true, "198.19.255.255": true, "198.20.0.1": false, "8.8.8.8": false,
		"0.1.2.3": true, "192.0.2.5": true, "203.0.113.9": true, "240.0.0.1": true, "255.255.255.255": true,
		"127.0.0.1": true, "10.0.0.1": true, "169.254.169.254": true,
		"::ffff:10.0.0.1": true, "::ffff:8.8.8.8": false, "::ffff:100.64.0.1": true,
		"64:ff9b::7f00:1": true, "64:ff9b::808:808": false,
		"2002:a00:1::": true, "2002:808:808::": false, "2002:7f00:1::": true,
		"2001:db8::1": true, "2001::1": true, "fec0::1": true, "100::1": true,
		"2606:4700::1111": false, "fd00::1": true, "::1": true, "::": true, "fe80::1": true,
	} {
		parsed := net.ParseIP(ip)
		if parsed == nil {
			t.Fatalf("bad test IP %q", ip)
		}
		if got := isNonPublicIP(parsed); got != want {
			t.Errorf("isNonPublicIP(%s) = %v, want %v", ip, got, want)
		}
		// the 4-byte form must agree with the 16-byte form
		if v4 := parsed.To4(); v4 != nil {
			if got := isNonPublicIP(v4); got != want {
				t.Errorf("isNonPublicIP(%s, 4-byte) = %v, want %v", ip, got, want)
			}
		}
	}
	if !isNonPublicIP(nil) || !isNonPublicIP(net.IP{1, 2, 3}) {
		t.Error("invalid addresses must count as non-public")
	}
}
