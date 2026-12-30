package httpapi_test

import (
	"context"
	"encoding/json"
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
	seedOperatorWithRole(t, h, "t_example", "lower@example.net", "SecretPass123!", "admin", func(ctx context.Context, q string, args ...any) error {
		_, err := store.ExecWrite(ctx, q, args...)
		return err
	})
	tokLower := loginHelper(t, h, "example-isp", "lower@example.net", "SecretPass123!")
	if rec := doReq(h, tokLower, http.MethodPost, "/api/v1/plans", `{"name":"P","dpp_amount":1000,"mikrotik_profile":"10M"}`); rec.Code != http.StatusCreated {
		t.Fatalf("lowercase admin POST plans = %d, want 201 (%s)", rec.Code, rec.Body.String())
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
	rec := doReq(h, tok, http.MethodPost, "/api/v1/routers", `{"name":"R1","host":"192.0.2.1","username":"u","secret":"router-pass-1"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create router %d %s", rec.Code, rec.Body.String())
	}
	var action, detail string
	if err := store.Reader.QueryRow(`SELECT action, detail_json FROM audit_logs WHERE tenant_id='t_example'`).Scan(&action, &detail); err != nil {
		t.Fatalf("audit row: %v", err)
	}
	if action != "router.created" || strings.Contains(detail, "router-pass-1") {
		t.Fatalf("audit action=%q detail=%s", action, detail)
	}
	ctx := context.Background()
	if _, err := store.ExecWrite(ctx, `DELETE FROM tenants WHERE id='t_example'`); err != nil {
		t.Fatal(err)
	}
	var n int
	// V0.2: creating a router writes router.created + secret.created in one
	// transaction; both audit rows survive tenant deletion.
	if err := store.Reader.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE tenant_id='t_example'`).Scan(&n); err != nil || n != 2 {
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
	if rec := doReq(h, tok, http.MethodPost, "/api/v1/acs/endpoints", `{"name":"ACS","base_url":"`+mockACS.URL+`","auth_required":false}`); rec.Code != http.StatusCreated {
		t.Fatalf("acs %d %s", rec.Code, rec.Body.String())
	}
	if _, err := store.ExecWrite(context.Background(), `DROP TABLE audit_logs`); err != nil {
		t.Fatal(err)
	}
	if rec := doReq(h, tok, http.MethodPost, "/api/v1/routers", `{"name":"R1","host":"192.0.2.1","username":"u","secret":"router-pass-1"}`); rec.Code == http.StatusCreated {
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
}

func TestV01CrossTenantCreditNote(t *testing.T) {
	store, h, _ := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	seedTenantOperator(t, store, "t_other", "other-isp", "admin@example.org", "SecretPass123!")
	tokA := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	tokB := loginHelper(t, h, "other-isp", "admin@example.org", "SecretPass123!")
	custID := setupBillingFixture(t, h, tokA)
	recInv := doReq(h, tokA, http.MethodPost, "/api/v1/invoices", `{"customer_id":"`+custID+`"}`)
	if recInv.Code != http.StatusCreated {
		t.Fatalf("create invoice tenant A=%d %s", recInv.Code, recInv.Body.String())
	}
	var inv struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(recInv.Body.Bytes(), &inv); err != nil || inv.ID == "" {
		t.Fatalf("invoice id: %v %s", err, recInv.Body.String())
	}
	if rec := doReq(h, tokB, http.MethodPost, "/api/v1/invoices/"+inv.ID+"/credit-note", `{"amount":1,"reason":"x"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("cross tenant credit-note=%d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(h, tokB, http.MethodPost, "/api/v1/customers/"+custID+"/cpe/reboot", ``); rec.Code != http.StatusNotFound {
		t.Fatalf("cross tenant reboot=%d %s", rec.Code, rec.Body.String())
	}
}

func mockACSReboot(t *testing.T, onReboot func()) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			if onReboot != nil {
				onReboot()
			}
			_, _ = w.Write([]byte(`{"_id":"task_1"}`))
			return
		}
		_, _ = w.Write([]byte(`[{"_id":"dev1","_deviceId":{"SerialNumber":"S1"},"VirtualParameters":{"pppoeUsername":{"_value":"siti@example.net"}}}]`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestV01RebootAuditSurvivesCustomerDelete(t *testing.T) {
	acsURL := mockACSReboot(t, nil)
	store, h, _ := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	tok := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	custID := setupBillingFixture(t, h, tok)
	if rec := doReq(h, tok, http.MethodPost, "/api/v1/acs/endpoints", `{"name":"ACS","base_url":"`+acsURL+`","auth_required":false}`); rec.Code != http.StatusCreated {
		t.Fatalf("acs %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(h, tok, http.MethodPost, "/api/v1/customers/"+custID+"/cpe/reboot", ``); rec.Code != http.StatusAccepted {
		t.Fatalf("reboot %d %s", rec.Code, rec.Body.String())
	}
	for _, action := range []string{"cpe.reboot.requested", "cpe.reboot.succeeded"} {
		var n int
		if err := store.Reader.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action=? AND entity_id=?`, action, custID).Scan(&n); err != nil || n != 1 {
			t.Fatalf("audit %s n=%d err=%v", action, n, err)
		}
	}
	if _, err := store.ExecWrite(context.Background(), `DELETE FROM customers WHERE id=?`, custID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := store.Reader.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE entity_id=?`, custID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("audit after customer delete n=%d err=%v", n, err)
	}
}

func TestV01RebootAuditSurvivesClientDisconnect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	acsURL := mockACSReboot(t, cancel)
	store, h, _ := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	tok := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	custID := setupBillingFixture(t, h, tok)
	if rec := doReq(h, tok, http.MethodPost, "/api/v1/acs/endpoints", `{"name":"ACS","base_url":"`+acsURL+`","auth_required":false}`); rec.Code != http.StatusCreated {
		t.Fatalf("acs %d %s", rec.Code, rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/customers/"+custID+"/cpe/reboot", strings.NewReader("")).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var n int
	if err := store.Reader.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE entity_id=? AND action IN ('cpe.reboot.succeeded','cpe.reboot.failed')`, custID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("reboot result audit after disconnect n=%d err=%v code=%d", n, err, rec.Code)
	}
	if err := store.Reader.QueryRow(`SELECT COUNT(*) FROM cpe_audit_logs WHERE customer_id=?`, custID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("cpe audit after disconnect n=%d err=%v", n, err)
	}
}
