package config

import (
	"slices"
	"strings"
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

func TestHintsURLs(t *testing.T) {
	t.Setenv("TSUNDOKU_HINTS_URL_DE", "file:///srv/hints-de.jsonl.gz")
	cfg, err := FromEnv()
	if err != nil || cfg.HintsURLs["de"] != "file:///srv/hints-de.jsonl.gz" || cfg.HintsURLs["en"] != "" {
		t.Errorf("%+v, %v", cfg.HintsURLs, err)
	}
	t.Setenv("TSUNDOKU_HINTS_URL_EN", "ftp://x")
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

func TestAndroidSettings(t *testing.T) {
	a := strings.Repeat("aa:", 31) + "bb"
	b := strings.Repeat("01:", 31) + "FF"
	t.Setenv("TSUNDOKU_SCAN_INTERVAL", "0")
	cfg, err := FromEnv()
	if err != nil || len(cfg.AndroidCertFingerprints) != 0 || cfg.AndroidPackage != "" {
		t.Errorf("defaults: %+v %v", cfg, err)
	}
	t.Setenv("TSUNDOKU_ANDROID_CERT_FINGERPRINTS", a+" , "+b+",")
	t.Setenv("TSUNDOKU_ANDROID_PACKAGE", "com.example.my_tsundoku")
	cfg, err = FromEnv()
	want := []string{strings.ToUpper(a), b}
	if err != nil || !slices.Equal(cfg.AndroidCertFingerprints, want) || cfg.AndroidPackage != "com.example.my_tsundoku" {
		t.Errorf("set: %+v %v", cfg, err)
	}
	for _, bad := range []string{"AA:BB", strings.Repeat("ZZ:", 31) + "ZZ", strings.ReplaceAll(a, ":", ""), a + ":00"} {
		t.Setenv("TSUNDOKU_ANDROID_CERT_FINGERPRINTS", bad)
		if _, err := FromEnv(); err == nil {
			t.Errorf("fingerprint %q accepted", bad)
		}
	}
	t.Setenv("TSUNDOKU_ANDROID_CERT_FINGERPRINTS", "")
	for _, bad := range []string{"tsundoku", "com..x", "1com.example", "com.example.", "com.ex ample"} {
		t.Setenv("TSUNDOKU_ANDROID_PACKAGE", bad)
		if _, err := FromEnv(); err == nil {
			t.Errorf("package %q accepted", bad)
		}
	}
}

func TestLanguageURLSettings(t *testing.T) {
	kinds := []string{"DICTIONARY", "WORDFREQ", "HINTS"}
	urls := func(c Config) []map[string]string {
		return []map[string]string{c.DictionaryURLs, c.WordfreqURLs, c.HintsURLs}
	}
	for i, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			name := "TSUNDOKU_" + kind + "_URL_DE"
			// A blank value counts as unset.
			t.Setenv(name, "  ")
			cfg, err := FromEnv()
			if err != nil || urls(cfg)[i] != nil {
				t.Errorf("blank: %v, %v", urls(cfg)[i], err)
			}
			t.Setenv(name, " http://example.com/x ")
			cfg, err = FromEnv()
			if err != nil || len(urls(cfg)[i]) != 1 || urls(cfg)[i]["de"] != "http://example.com/x" {
				t.Errorf("trimmed: %v, %v", urls(cfg)[i], err)
			}
			t.Setenv(name, " ftp://x ")
			want := name + `: want an http(s) or file:// URL, got "ftp://x"`
			if _, err := FromEnv(); err == nil || err.Error() != want {
				t.Errorf("error = %v, want %s", err, want)
			}
		})
	}
	// The first wrong setting is reported: dictionaries, then word frequencies, then hints.
	for i := len(kinds) - 1; i >= 0; i-- {
		t.Setenv("TSUNDOKU_"+kinds[i]+"_URL_EN", "ftp://x")
		if _, err := FromEnv(); err == nil || !strings.HasPrefix(err.Error(), "TSUNDOKU_"+kinds[i]+"_URL_EN:") {
			t.Errorf("error = %v, want one about %s", err, kinds[i])
		}
	}
}
