package config

import (
	"errors"
	"os"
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
	cfg := Config{
		Addr:                envOr("GNET_ADDR", ":8088"),
		DBPath:              envOr("GNET_DB_PATH", "./gnet.db"),
		JWTSecret:           os.Getenv("GNET_JWT_SECRET"),
		XenditCallbackToken: os.Getenv("GNET_XENDIT_CALLBACK_TOKEN"),
		WAToken:             os.Getenv("GNET_WA_API_TOKEN"),
		WABaseURL:           envOr("GNET_WA_API_URL", "https://api.fonnte.com"),
		DisableWorkers:      os.Getenv("GNET_DISABLE_WORKERS") == "1",
		MikrotikScheme:      envOr("GNET_MIKROTIK_SCHEME", "https"),
		Env:                 envOr("GNET_ENV", "development"),
	}

	if cfg.JWTSecret == "" {
		if cfg.Env == "production" {
			return Config{}, errors.New("GNET_JWT_SECRET is required in production")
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
