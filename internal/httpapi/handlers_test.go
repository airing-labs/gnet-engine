package httpapi_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/airing-labs/valreta/internal/auth"
	"github.com/airing-labs/valreta/internal/config"
	"github.com/airing-labs/valreta/internal/db"
	"github.com/airing-labs/valreta/internal/httpapi"
)

func testSecretKeys(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func newTestServer(t *testing.T) (*db.Store, http.Handler, config.Config) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	store, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg := config.Config{
		Addr:                ":0",
		DBPath:              dbPath,
		JWTSecret:           "test-secret-key-32-bytes-minimum",
		XenditCallbackToken: "xnd_test_callback_token",
		Env:                 "test",
		SecretKeys:          testSecretKeys(t),
		EgressTestAllow:     []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("192.0.2.0/24")},
		EgressLocalAddrs:    []netip.Addr{},
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	return store, httpapi.NewRouter(store, cfg, logger), cfg
}

func seedTenantOperator(t *testing.T, store *db.Store, tenantID, slug, email, password string) string {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	ctx := context.Background()
	if _, err := store.ExecWrite(ctx, `INSERT INTO tenants (id, name, slug, created_at) VALUES (?, ?, ?, ?)`, tenantID, slug, slug, now); err != nil {
		t.Fatalf("insert tenant: %v", err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("hash pw: %v", err)
	}
	opID := auth.NewID("op")
	if _, err := store.ExecWrite(ctx, `INSERT INTO operators (id, tenant_id, email, password_hash, role, created_at) VALUES (?, ?, ?, ?, 'ADMIN', ?)`, opID, tenantID, email, hash, now); err != nil {
		t.Fatalf("insert operator: %v", err)
	}
	return opID
}

func loginHelper(t *testing.T, h http.Handler, slug, email, password string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{
		"tenant_slug": slug,
		"email":       email,
		"password":    password,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", rec.Code, rec.Body.String())
	}
	var res struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Token == "" {
		t.Fatalf("invalid login response: %s", rec.Body.String())
	}
	return res.Token
}

// AT-01: Startup, SQLite WAL active, /healthz 200, embedded SPA reachable.
func TestAT01_HealthzAndEmbeddedSPA(t *testing.T) {
	_, h, _ := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz status=%d body=%s", rec.Code, rec.Body.String())
	}
	var health map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &health)
	if health["journal_mode"] != "wal" {
		t.Fatalf("expected wal journal_mode, got %q", health["journal_mode"])
	}

	reqUI := httptest.NewRequest(http.MethodGet, "/", nil)
	recUI := httptest.NewRecorder()
	h.ServeHTTP(recUI, reqUI)
	if recUI.Code != http.StatusOK {
		t.Fatalf("embedded SPA status=%d", recUI.Code)
	}
}

// AT-07: Multi-tenant isolation — Tenant A cannot see or reference Tenant B resources.
func TestAT07_MultiTenantIsolation(t *testing.T) {
	store, h, _ := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	seedTenantOperator(t, store, "t_other", "otherisp", "admin@other.id", "SecretPass123!")

	tokA := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	tokB := loginHelper(t, h, "otherisp", "admin@other.id", "SecretPass123!")

	// Tenant A creates a plan and a router.
	doAuthed := func(tok, method, path string, payload any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(payload)
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	recPlan := doAuthed(tokA, http.MethodPost, "/api/v1/plans", map[string]any{
		"name": "Home 20M", "dpp_amount": 150000, "mikrotik_profile": "20M",
	})
	if recPlan.Code != http.StatusCreated {
		t.Fatalf("create plan: %d %s", recPlan.Code, recPlan.Body.String())
	}
	var planRes struct{ ID string }
	_ = json.Unmarshal(recPlan.Body.Bytes(), &planRes)

	recRtr := doAuthed(tokA, http.MethodPost, "/api/v1/routers", map[string]any{
		"name": "CCR-Core", "host": "192.0.2.10", "username": "valreta", "secret": "router-pass-1",
	})
	if recRtr.Code != http.StatusCreated {
		t.Fatalf("create router: %d %s", recRtr.Code, recRtr.Body.String())
	}
	var rtrRes struct{ ID string }
	_ = json.Unmarshal(recRtr.Body.Bytes(), &rtrRes)

	// Tenant A creates customer.
	recCust := doAuthed(tokA, http.MethodPost, "/api/v1/customers", map[string]any{
		"code": "CUST-001", "full_name": "Budi", "phone_e164": "628123456789",
		"pppoe_username": "budi@example.net", "router_id": rtrRes.ID, "plan_id": planRes.ID, "due_day": 10,
	})
	if recCust.Code != http.StatusCreated {
		t.Fatalf("create customer: %d %s", recCust.Code, recCust.Body.String())
	}

	// Tenant B lists customers -> must see 0 items.
	recListB := doAuthed(tokB, http.MethodGet, "/api/v1/customers", nil)
	if recListB.Code != http.StatusOK {
		t.Fatalf("list customers B: %d", recListB.Code)
	}
	var listRes struct {
		Items []json.RawMessage `json:"items"`
	}
	_ = json.Unmarshal(recListB.Body.Bytes(), &listRes)
	if len(listRes.Items) != 0 {
		t.Fatalf("tenant B saw %d customers from tenant A!", len(listRes.Items))
	}

	// Tenant B tries to create a customer referencing Tenant A's router_id & plan_id -> must be 403.
	recCross := doAuthed(tokB, http.MethodPost, "/api/v1/customers", map[string]any{
		"code": "CUST-999", "full_name": "Intruder", "phone_e164": "628199999999",
		"pppoe_username": "intruder@other", "router_id": rtrRes.ID, "plan_id": planRes.ID, "due_day": 5,
	})
	if recCross.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for cross-tenant ref, got %d %s", recCross.Code, recCross.Body.String())
	}
}
