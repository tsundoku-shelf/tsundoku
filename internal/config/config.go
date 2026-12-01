// Package config reads runtime configuration from environment variables.
package config

import (
	"fmt"
	"os"
	"time"
)

// Config holds the server settings.
type Config struct {
	Addr         string        // TSUNDOKU_ADDR, default ":8080"
	DataDir      string        // TSUNDOKU_DATA_DIR, default "./data"
	ScanInterval time.Duration // TSUNDOKU_SCAN_INTERVAL, default "1h"; "0" disables periodic scans
}

// FromEnv builds a Config from the environment, applying defaults.
func FromEnv() (Config, error) {
	cfg := Config{
		Addr:    getenv("TSUNDOKU_ADDR", ":8080"),
		DataDir: getenv("TSUNDOKU_DATA_DIR", "./data"),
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

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
