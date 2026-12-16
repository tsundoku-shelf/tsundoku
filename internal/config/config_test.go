package config

import (
	"testing"
	"time"
)

func TestMetadataRefreshInterval(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"": 168 * time.Hour, "168h": 168 * time.Hour, "12h": 12 * time.Hour, "7d": 7 * 24 * time.Hour, "0": 0,
	} {
		t.Setenv("TSUNDOKU_METADATA_REFRESH_INTERVAL", in)
		cfg, err := FromEnv()
		if err != nil || cfg.MetadataRefreshInterval != want {
			t.Errorf("%q: got %v, %v; want %v", in, cfg.MetadataRefreshInterval, err, want)
		}
	}
	for _, bad := range []string{"soon", "-1h", "xd"} {
		t.Setenv("TSUNDOKU_METADATA_REFRESH_INTERVAL", bad)
		if _, err := FromEnv(); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	// "0" for the scan interval returns early; the metadata setting must be read before that.
	t.Setenv("TSUNDOKU_SCAN_INTERVAL", "0")
	t.Setenv("TSUNDOKU_METADATA_REFRESH_INTERVAL", "24h")
	if cfg, _ := FromEnv(); cfg.MetadataRefreshInterval != 24*time.Hour || cfg.ScanInterval != 0 {
		t.Errorf("%+v", cfg)
	}
}

func TestConvertSettings(t *testing.T) {
	cfg, err := FromEnv()
	if err != nil || cfg.ConvertWorkers != 1 || cfg.ConvertTimeout != 10*time.Minute {
		t.Errorf("defaults: %+v %v", cfg, err)
	}
	t.Setenv("TSUNDOKU_CONVERT_WORKERS", "3")
	t.Setenv("TSUNDOKU_CONVERT_TIMEOUT", "45m")
	t.Setenv("TSUNDOKU_SCAN_INTERVAL", "0")
	if cfg, err = FromEnv(); err != nil || cfg.ConvertWorkers != 3 || cfg.ConvertTimeout != 45*time.Minute {
		t.Errorf("set: %+v %v", cfg, err)
	}
	for _, bad := range []string{"0", "-1", "x", "99"} {
		t.Setenv("TSUNDOKU_CONVERT_WORKERS", bad)
		if _, err := FromEnv(); err == nil {
			t.Errorf("workers %q accepted", bad)
		}
	}
	t.Setenv("TSUNDOKU_CONVERT_WORKERS", "1")
	for _, bad := range []string{"0", "-5m", "soon"} {
		t.Setenv("TSUNDOKU_CONVERT_TIMEOUT", bad)
		if _, err := FromEnv(); err == nil {
			t.Errorf("timeout %q accepted", bad)
		}
	}
}

func TestDictionaryURLs(t *testing.T) {
	t.Setenv("TSUNDOKU_DICTIONARY_URL_DE", "https://example.com/de.jsonl.gz")
	t.Setenv("TSUNDOKU_DICTIONARY_URL_EN", "file:///srv/en.jsonl")
	cfg, err := FromEnv()
	if err != nil || cfg.DictionaryURLs["de"] != "https://example.com/de.jsonl.gz" || cfg.DictionaryURLs["en"] != "file:///srv/en.jsonl" {
		t.Errorf("%+v, %v", cfg.DictionaryURLs, err)
	}
	t.Setenv("TSUNDOKU_DICTIONARY_URL_EN", "ftp://x")
	if _, err := FromEnv(); err == nil {
		t.Error("ftp accepted")
	}
}

func TestWordfreqURLs(t *testing.T) {
	t.Setenv("TSUNDOKU_WORDFREQ_URL_DE", "file:///srv/de.msgpack.gz")
	cfg, err := FromEnv()
	if err != nil || cfg.WordfreqURLs["de"] != "file:///srv/de.msgpack.gz" || cfg.WordfreqURLs["en"] != "" {
		t.Errorf("%+v, %v", cfg.WordfreqURLs, err)
	}
	t.Setenv("TSUNDOKU_WORDFREQ_URL_EN", "ftp://x")
	if _, err := FromEnv(); err == nil {
		t.Error("ftp accepted")
	}
}

func TestOIDCSessionHours(t *testing.T) {
	t.Setenv("TSUNDOKU_OIDC_ISSUER", "https://auth.example.com")
	t.Setenv("TSUNDOKU_OIDC_CLIENT_ID", "tsundoku")
	for in, want := range map[string]time.Duration{"": 24 * time.Hour, "1": time.Hour, "72": 72 * time.Hour} {
		t.Setenv("TSUNDOKU_OIDC_SESSION_HOURS", in)
		cfg, err := FromEnv()
		if err != nil || cfg.OIDC == nil || cfg.OIDC.SessionLifetime != want {
			t.Errorf("%q: got %+v, %v; want %v", in, cfg.OIDC, err, want)
		}
	}
	for _, bad := range []string{"0", "-5", "1.5", "day", "99999"} {
		t.Setenv("TSUNDOKU_OIDC_SESSION_HOURS", bad)
		if _, err := FromEnv(); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
