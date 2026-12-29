package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Addr                string
	DBPath              string
	JWTSecret           string
	XenditCallbackToken string
	WAToken             string
	WABaseURL           string
	DisableWorkers      bool
	MikrotikScheme      string
	Env                 string
}

// Load reads configuration from environment variables with safe defaults for local dev.
func Load() (Config, error) {
	// The GNET_ prefix was renamed to VALRETA_. Ignoring leftovers would silently
	// drop VALRETA_ENV=production and fall back to development defaults.
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "GNET_") {
			return Config{}, fmt.Errorf("%s is no longer read: rename GNET_* variables to VALRETA_*", name)
		}
	}

	cfg := Config{
		Addr:                envOr("VALRETA_ADDR", ":8088"),
		DBPath:              envOr("VALRETA_DB_PATH", "./valreta.db"),
		JWTSecret:           os.Getenv("VALRETA_JWT_SECRET"),
		XenditCallbackToken: os.Getenv("VALRETA_XENDIT_CALLBACK_TOKEN"),
		WAToken:             os.Getenv("VALRETA_WA_API_TOKEN"),
		WABaseURL:           envOr("VALRETA_WA_API_URL", "https://api.fonnte.com"),
		DisableWorkers:      os.Getenv("VALRETA_DISABLE_WORKERS") == "1",
		MikrotikScheme:      envOr("VALRETA_MIKROTIK_SCHEME", "https"),
		Env:                 envOr("VALRETA_ENV", "development"),
	}

	if cfg.JWTSecret == "" {
		if cfg.Env == "production" {
			return Config{}, errors.New("VALRETA_JWT_SECRET is required in production")
		}
		cfg.JWTSecret = "dev-insecure-jwt-secret-change-me"
	}

	return cfg, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
