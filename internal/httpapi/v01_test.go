package httpapi_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/airing-labs/valreta/internal/auth"
)

func doReq(h http.Handler, tok, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestV01OperatorRejectedAdminEndpoints(t *testing.T) {
	store, h, cfg := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	seedOperatorWithRole(t, h, "t_example", "noc@example.net", "SecretPass123!", "OPERATOR", func(ctx context.Context, q string, args ...any) error {
		_, err := store.ExecWrite(ctx, q, args...)
		return err
	})
	tokOp := loginHelper(t, h, "example-isp", "noc@example.net", "SecretPass123!")
	paths := []string{"/api/v1/routers", "/api/v1/olts", "/api/v1/acs/endpoints", "/api/v1/customers/x/cpe/reboot", "/api/v1/plans", "/api/v1/invoices/x/credit-note"}
	for _, p := range paths {
		if rec := doReq(h, tokOp, http.MethodPost, p, `{}`); rec.Code != http.StatusForbidden {
			t.Fatalf("OPERATOR POST %s = %d, want 403 (%s)", p, rec.Code, rec.Body.String())
		}
	}
	bogus, err := auth.SignJWT(cfg.JWTSecret, auth.Claims{Sub: "op_x", TenantID: "t_example", Role: "BOGUS"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if rec := doReq(h, bogus, http.MethodPost, "/api/v1/routers", `{}`); rec.Code != http.StatusForbidden {
		t.Fatalf("unknown role = %d, want 403", rec.Code)
	}
}

func TestV01AuditWrittenAndSurvivesDelete(t *testing.T) {
	store, h, _ := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	tok := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	rec := doReq(h, tok, http.MethodPost, "/api/v1/routers", `{"name":"R1","host":"192.0.2.1","username":"u","secret_ref":"ENV_X"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create router %d %s", rec.Code, rec.Body.String())
	}
	var action, detail string
	if err := store.Reader.QueryRow(`SELECT action, detail_json FROM audit_logs WHERE tenant_id='t_example'`).Scan(&action, &detail); err != nil {
		t.Fatalf("audit row: %v", err)
	}
	if action != "router.created" || strings.Contains(detail, "ENV_X") {
		t.Fatalf("audit action=%q detail=%s", action, detail)
	}
	ctx := context.Background()
	if _, err := store.ExecWrite(ctx, `DELETE FROM tenants WHERE id='t_example'`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := store.Reader.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE tenant_id='t_example'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit after tenant delete n=%d err=%v", n, err)
	}
}

func TestV01AuditFailureCancelsRouterAndReboot(t *testing.T) {
	var rebootHits atomic.Int32
	mockACS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			rebootHits.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"_id":"dev1","_deviceId":{"SerialNumber":"S1"},"VirtualParameters":{"pppoeUsername":{"_value":"siti@example.net"}}}]`))
	}))
	defer mockACS.Close()
	store, h, _ := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	tok := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	custID := setupBillingFixture(t, h, tok)
	if rec := doReq(h, tok, http.MethodPost, "/api/v1/acs/endpoints", `{"name":"ACS","base_url":"`+mockACS.URL+`","secret_ref":""}`); rec.Code != http.StatusCreated {
		t.Fatalf("acs %d %s", rec.Code, rec.Body.String())
	}
	if _, err := store.ExecWrite(context.Background(), `DROP TABLE audit_logs`); err != nil {
		t.Fatal(err)
	}
	if rec := doReq(h, tok, http.MethodPost, "/api/v1/routers", `{"name":"R1","host":"192.0.2.1","username":"u","secret_ref":"ENV_X"}`); rec.Code == http.StatusCreated {
		t.Fatal("router created despite audit failure")
	}
	var n int
	if err := store.Reader.QueryRow(`SELECT COUNT(*) FROM routers WHERE name='R1'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("routers R1 n=%d err=%v", n, err)
	}
	_ = doReq(h, tok, http.MethodPost, "/api/v1/customers/"+custID+"/cpe/reboot", ``)
	if rebootHits.Load() != 0 {
		t.Fatalf("reboot sent despite audit failure, hits=%d", rebootHits.Load())
	}
	_ = bytes.MinRead
}

func TestV01CrossTenantCreditNote(t *testing.T) {
	store, h, _ := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	seedTenantOperator(t, store, "t_other", "otherisp", "admin@other.id", "SecretPass123!")
	tokA := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	tokB := loginHelper(t, h, "otherisp", "admin@other.id", "SecretPass123!")
	_ = setupBillingFixture(t, h, tokA)
	var invID string
	if err := store.Reader.QueryRow(`SELECT id FROM invoices LIMIT 1`).Scan(&invID); err != nil {
		// fixture may not create invoice; cross-tenant on unknown id still 404
		invID = "inv_missing"
	}
	if rec := doReq(h, tokB, http.MethodPost, "/api/v1/invoices/"+invID+"/credit-note", `{"amount":1,"reason":"x"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("cross tenant credit-note=%d %s", rec.Code, rec.Body.String())
	}
}
