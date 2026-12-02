// Package config reads runtime configuration from environment variables.
package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

// Config holds the server settings.
type Config struct {
	Addr         string        // TSUNDOKU_ADDR, default ":8080"
	DataDir      string        // TSUNDOKU_DATA_DIR, default "./data"
	ScanInterval time.Duration // TSUNDOKU_SCAN_INTERVAL, default "1h"; "0" disables periodic scans
	// TSUNDOKU_TRUSTED_PROXIES: comma-separated addresses or CIDR ranges of reverse proxies whose
	// X-Forwarded-For header is believed. Empty by default: the client address is the TCP peer.
	TrustedProxies []netip.Prefix
	// TSUNDOKU_PUBLIC_URL: the address users open, e.g. "https://books.example.com". Passkeys are
	// bound to its host name. If empty, the host of each request is used.
	PublicURL *url.URL
}

// FromEnv builds a Config from the environment, applying defaults.
func FromEnv() (Config, error) {
	cfg := Config{
		Addr:    getenv("TSUNDOKU_ADDR", ":8080"),
		DataDir: getenv("TSUNDOKU_DATA_DIR", "./data"),
	}
	proxies, err := ParsePrefixes(os.Getenv("TSUNDOKU_TRUSTED_PROXIES"))
	if err != nil {
		return cfg, fmt.Errorf("TSUNDOKU_TRUSTED_PROXIES: %w", err)
	}
	cfg.TrustedProxies = proxies
	if v := os.Getenv("TSUNDOKU_PUBLIC_URL"); v != "" {
		u, err := url.Parse(strings.TrimRight(v, "/"))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return cfg, fmt.Errorf("TSUNDOKU_PUBLIC_URL: want an http(s) URL like https://books.example.com, got %q", v)
		}
		cfg.PublicURL = u
	}

	iv := getenv("TSUNDOKU_SCAN_INTERVAL", "1h")
	if iv == "0" {
		return cfg, nil
	}
	d, err := time.ParseDuration(iv)
	if err != nil || d < 0 {
		return cfg, fmt.Errorf("TSUNDOKU_SCAN_INTERVAL: invalid duration %q (e.g. 30m, 6h, 0)", iv)
	}
	cfg.ScanInterval = d
	return cfg, nil
}

// ParsePrefixes parses a comma-separated list of IP addresses and CIDR ranges.
func ParsePrefixes(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.Split(s, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if strings.Contains(f, "/") {
			p, err := netip.ParsePrefix(f)
			if err != nil {
				return nil, err
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(f)
		if err != nil {
			return nil, err
		}
		out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
	}
	return out, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
