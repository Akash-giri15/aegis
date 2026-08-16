// Package config loads Aegis's runtime configuration.
//
// Phase 3 scope: just enough to start the bare reverse proxy (listen address,
// single backend URL). Phase 4 will extend this to load rate-limit policies
// and backend pools from a file, with hot-reload support (RFC-001 FR7).
package config

import "os"

// Config holds runtime settings for the gateway.
type Config struct {
	ListenAddr string
	BackendURL string
}

// Load reads configuration from environment variables, falling back to
// sane local-dev defaults so `make run` works with zero setup.
func Load() Config {
	return Config{
		ListenAddr: getEnv("AEGIS_LISTEN_ADDR", ":8080"),
		BackendURL: getEnv("AEGIS_BACKEND_URL", "http://localhost:5000"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
