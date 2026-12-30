package config

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func testKeyB64(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func setBaseEnv(t *testing.T, env string) {
	t.Helper()
	t.Setenv("VALRETA_ENV", env)
	t.Setenv("VALRETA_JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("VALRETA_SECRET_KEYS", testKeyB64(t))
	t.Setenv("VALRETA_SECRET_KEY_ACTIVE", "")
	t.Setenv("VALRETA_XENDIT_CALLBACK_TOKEN", "")
	t.Setenv("VALRETA_WA_API_TOKEN", "")
}

// Tes 6/21 (S1): server secrets empty/short/example rejected in all modes;
// development empty becomes random per process.
func TestV02ServerSecretsS1(t *testing.T) {
	// Production: empty JWT or empty keyring refused.
	setBaseEnv(t, "production")
	t.Setenv("VALRETA_JWT_SECRET", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "VALRETA_JWT_SECRET") {
		t.Fatalf("produksi JWT kosong harus ditolak, got %v", err)
	}
	setBaseEnv(t, "production")
	t.Setenv("VALRETA_SECRET_KEYS", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "VALRETA_SECRET_KEYS") {
		t.Fatalf("produksi keyring kosong harus ditolak, got %v", err)
	}
	// Short/example rejected in development and production alike.
	for _, env := range []string{"development", "production"} {
		for _, bad := range []string{"pendek", "CHANGE_ME_PLEASE_CHANGE_ME_PLEASE_123456", "dev-insecure-jwt-secret-change-me"} {
			setBaseEnv(t, env)
			t.Setenv("VALRETA_JWT_SECRET", bad)
			if _, err := Load(); err == nil {
				t.Fatalf("env=%s JWT %q harus ditolak", env, bad)
			}
		}
		setBaseEnv(t, env)
		t.Setenv("VALRETA_SECRET_KEYS", "CHANGE_ME")
		if _, err := Load(); err == nil {
			t.Fatalf("env=%s keyring contoh harus ditolak", env)
		}
		setBaseEnv(t, env)
		t.Setenv("VALRETA_SECRET_KEY_ACTIVE", "2")
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "VALRETA_SECRET_KEY_ACTIVE") {
			t.Fatalf("env=%s KEY_ACTIVE lama harus ditolak, got %v", env, err)
		}
		setBaseEnv(t, env)
		t.Setenv("VALRETA_XENDIT_CALLBACK_TOKEN", "CHANGE_ME")
		if _, err := Load(); err == nil {
			t.Fatalf("env=%s token contoh harus ditolak", env)
		}
	}
	// Development empty: random per process, different across loads.
	setBaseEnv(t, "development")
	t.Setenv("VALRETA_JWT_SECRET", "")
	t.Setenv("VALRETA_SECRET_KEYS", "")
	cfg1, err := Load()
	if err != nil {
		t.Fatalf("dev kosong harus acak, got %v", err)
	}
	cfg2, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg1.JWTSecret == "" || cfg1.JWTSecret == cfg2.JWTSecret {
		t.Fatal("JWT dev harus acak per proses")
	}
	if cfg1.Keyring == nil || cfg2.Keyring == nil || cfg1.Keyring.ActiveID() == cfg2.Keyring.ActiveID() {
		t.Fatal("keyring dev harus acak per proses")
	}
	if !cfg1.EphemeralSecrets {
		t.Fatal("dev acak harus ditandai EphemeralSecrets")
	}
	// Valid production config loads with parsed keyring.
	setBaseEnv(t, "production")
	cfg, err := Load()
	if err != nil || cfg.Keyring == nil || cfg.EphemeralSecrets {
		t.Fatalf("produksi sah: cfg=%+v err=%v", cfg, err)
	}
}
