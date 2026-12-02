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
