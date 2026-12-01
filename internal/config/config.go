// Package config reads runtime configuration from environment variables.
package config

import "os"

// Config holds the server settings.
type Config struct {
	Addr    string // TSUNDOKU_ADDR, default ":8080"
	DataDir string // TSUNDOKU_DATA_DIR, default "./data"
}

// FromEnv builds a Config from the environment, applying defaults.
func FromEnv() Config {
	return Config{
		Addr:    getenv("TSUNDOKU_ADDR", ":8080"),
		DataDir: getenv("TSUNDOKU_DATA_DIR", "./data"),
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
