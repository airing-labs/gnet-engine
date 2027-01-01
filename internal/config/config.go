package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"

	"github.com/airing-labs/valreta/internal/egress"
	"github.com/airing-labs/valreta/internal/secret"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Addr      string
	DBPath    string
	JWTSecret string
	// SecretKeys is the raw VALRETA_SECRET_KEYS value; Keyring is its
	// parsed form. Code that builds Config by hand (tests) may set only
	// SecretKeys and parse it, or set Keyring directly.
	SecretKeys string
	Keyring    *secret.Keyring
	// EphemeralSecrets is true when development mode generated random
	// per-process server secrets because they were left empty: sessions
	// and device secrets do not survive a restart.
	EphemeralSecrets    bool
	XenditCallbackToken string
	WAToken             string
	WABaseURL           string
	DisableWorkers      bool
	MikrotikScheme      string
	Env                 string
	// EgressAllow is the raw VALRETA_EGRESS_ALLOW value (operator-only,
	// per tenant); EgressAllowParsed is its parsed form.
	EgressAllow            string
	EgressAllowParsed      map[string][]netip.Prefix
	AllowPlainHTTPMikrotik bool
	// Test-only egress injection, never read from the environment.
	EgressTestAllow  []netip.Prefix
	EgressResolver   egress.Resolver
	EgressDial       egress.DialFunc
	EgressLocalAddrs []netip.Addr
}

// EgressConfig builds the shared egress configuration.
func (c Config) EgressConfig() egress.Config {
	allow := c.EgressAllowParsed
	if allow == nil && c.EgressAllow != "" {
		allow, _ = egress.ParseAllow(c.EgressAllow)
	}
	return egress.Config{
		Allow: allow, Production: c.Env == "production",
		AllowPlainMikrotik: c.AllowPlainHTTPMikrotik,
		Resolver:           c.EgressResolver, Dial: c.EgressDial,
		LocalAddrs: c.EgressLocalAddrs, TestAllow: c.EgressTestAllow,
	}
}

// Load reads configuration from environment variables. Server secrets are
// fail-closed (SPEC V0.2 S1): empty, too short, or example values are
// rejected in every mode; in development an empty JWT secret or keyring
// is replaced with a random per-process value, in production it refuses
// to start. Error messages name the variable, never its value.
func Load() (Config, error) {
	// The GNET_ prefix was renamed to VALRETA_. Ignoring leftovers would silently
	// drop VALRETA_ENV=production and fall back to development defaults.
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "GNET_") {
			return Config{}, fmt.Errorf("%s is no longer read: rename GNET_* variables to VALRETA_*", name)
		}
	}
	// Key order in VALRETA_SECRET_KEYS decides the active key; a leftover
	// pointer variable must not be silently ignored.
	if v, ok := os.LookupEnv("VALRETA_SECRET_KEY_ACTIVE"); ok && v != "" {
		return Config{}, errors.New("VALRETA_SECRET_KEY_ACTIVE is no longer read: put the active key first in VALRETA_SECRET_KEYS")
	}

	cfg := Config{
		Addr:                   envOr("VALRETA_ADDR", ":8088"),
		DBPath:                 envOr("VALRETA_DB_PATH", "./valreta.db"),
		JWTSecret:              os.Getenv("VALRETA_JWT_SECRET"),
		SecretKeys:             os.Getenv("VALRETA_SECRET_KEYS"),
		XenditCallbackToken:    os.Getenv("VALRETA_XENDIT_CALLBACK_TOKEN"),
		WAToken:                os.Getenv("VALRETA_WA_API_TOKEN"),
		WABaseURL:              envOr("VALRETA_WA_API_URL", "https://api.fonnte.com"),
		DisableWorkers:         os.Getenv("VALRETA_DISABLE_WORKERS") == "1",
		MikrotikScheme:         envOr("VALRETA_MIKROTIK_SCHEME", "https"),
		EgressAllow:            os.Getenv("VALRETA_EGRESS_ALLOW"),
		AllowPlainHTTPMikrotik: os.Getenv("VALRETA_ALLOW_PLAIN_HTTP_MIKROTIK") == "1",
		Env:                    envOr("VALRETA_ENV", "development"),
	}
	production := cfg.Env == "production"
	allow, err := egress.ParseAllow(cfg.EgressAllow)
	if err != nil {
		return Config{}, err
	}
	cfg.EgressAllowParsed = allow
	if production && cfg.MikrotikScheme == "http" && !cfg.AllowPlainHTTPMikrotik {
		return Config{}, errors.New("VALRETA_MIKROTIK_SCHEME=http in production requires VALRETA_ALLOW_PLAIN_HTTP_MIKROTIK=1 and a VALRETA_EGRESS_ALLOW entry covering the router address")
	}

	if cfg.JWTSecret == "" {
		if production {
			return Config{}, errors.New("VALRETA_JWT_SECRET is required in production")
		}
		random, err := randomHex(32)
		if err != nil {
			return Config{}, err
		}
		cfg.JWTSecret = random
		cfg.EphemeralSecrets = true
	} else if err := checkServerSecret("VALRETA_JWT_SECRET", cfg.JWTSecret, 32); err != nil {
		return Config{}, err
	}

	if cfg.SecretKeys == "" {
		if production {
			return Config{}, errors.New("VALRETA_SECRET_KEYS is required in production: comma-separated base64 32-byte keys, active key first")
		}
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return Config{}, fmt.Errorf("generate ephemeral VALRETA_SECRET_KEYS: %w", err)
		}
		cfg.SecretKeys = base64.StdEncoding.EncodeToString(key)
		cfg.EphemeralSecrets = true
	}
	keyring, err := secret.ParseKeyring(cfg.SecretKeys)
	if err != nil {
		return Config{}, fmt.Errorf("VALRETA_SECRET_KEYS: %w", err)
	}
	cfg.Keyring = keyring

	// Optional integration tokens: empty disables the integration, but a
	// short or example value is a misconfiguration, not a credential.
	if cfg.XenditCallbackToken != "" {
		if err := checkServerSecret("VALRETA_XENDIT_CALLBACK_TOKEN", cfg.XenditCallbackToken, 16); err != nil {
			return Config{}, err
		}
	}
	if cfg.WAToken != "" {
		if err := checkServerSecret("VALRETA_WA_API_TOKEN", cfg.WAToken, 16); err != nil {
			return Config{}, err
		}
	}

	return cfg, nil
}

var exampleMarkers = []string{
	"change_me", "change-me", "changeme", "example", "placeholder",
	"dev-insecure", "your-", "your_", "replace_me", "replace-me",
}

func checkServerSecret(name, value string, minLen int) error {
	lower := strings.ToLower(value)
	for _, marker := range exampleMarkers {
		if strings.Contains(lower, marker) {
			return fmt.Errorf("%s still holds an example value; set a real random secret", name)
		}
	}
	if len(value) < minLen {
		return fmt.Errorf("%s is too short: at least %d characters required", name, minLen)
	}
	return nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate ephemeral server secret: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
