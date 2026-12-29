package config

import (
	"strings"
	"testing"
)

func TestLoadRejectsLegacyPrefix(t *testing.T) {
	t.Setenv("GNET_ENV", "production")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "GNET_ENV") {
		t.Fatalf("want error naming GNET_ENV, got %v", err)
	}
}

func TestLoadRequiresJWTSecretInProduction(t *testing.T) {
	t.Setenv("VALRETA_ENV", "production")
	t.Setenv("VALRETA_JWT_SECRET", "")
	if _, err := Load(); err == nil {
		t.Fatal("want error when VALRETA_JWT_SECRET is empty in production")
	}
}
