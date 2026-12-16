package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/airing-labs/gnet-engine/internal/auth"
)

func seedOperatorWithRole(t *testing.T, h http.Handler, tenantID, email, password, role string, storeExec func(ctx context.Context, q string, args ...any) error) {
	t.Helper()
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("hash pw: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if err := storeExec(context.Background(),
		`INSERT INTO operators (id, tenant_id, email, password_hash, role, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		auth.NewID("op"), tenantID, email, hash, role, now); err != nil {
		t.Fatalf("insert operator %s: %v", role, err)
	}
}

// AT-09 (HTTP API): ACS endpoints without secret_ref leak, tenant isolation,
// CPE telemetry read, ADMIN-only reboot, audit log, and 60s rate limit (429).
func TestAT09_GenieACSBridgeEndpointsAndSecurity(t *testing.T) {
	var rebootHits atomic.Int32
	mockACS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/devices":
			_, _ = w.Write([]byte(`[{
				"_id":"ZTEGC-998877",
				"_lastInform":"` + time.Now().UTC().Format(time.RFC3339) + `",
				"_deviceId":{"SerialNumber":"ZTEGC998877","ProductClass":"F670L"},
				"VirtualParameters":{
					"pppoeUsername":{"_value":"siti@example.net"},
					"RXPower":{"_value":-20.12},
					"TXPower":{"_value":1.85},
					"temperature":{"_value":41.0}
				},
				"Device":{
					"DeviceInfo":{"UpTime":{"_value":7200}},
					"WiFi":{"SSID":{"1":{"SSID":{"_value":"EXAMPLE-SITI"}}}}
				}
			}]`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/devices/") && strings.HasSuffix(r.URL.Path, "/tasks"):
			rebootHits.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"_id":"task_1"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockACS.Close()

	store, h, _ := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	seedTenantOperator(t, store, "t_other", "otherisp", "admin@other.id", "SecretPass123!")

	seedOperatorWithRole(t, h, "t_example", "noc@example.net", "SecretPass123!", "OPERATOR", func(ctx context.Context, q string, args ...any) error {
		_, err := store.ExecWrite(ctx, q, args...)
		return err
	})

	tokAdmin := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	tokOp := loginHelper(t, h, "example-isp", "noc@example.net", "SecretPass123!")
	tokOther := loginHelper(t, h, "otherisp", "admin@other.id", "SecretPass123!")

	custID := setupBillingFixture(t, h, tokAdmin)

	// Register ACS endpoint for Tenant A.
	acsBody, _ := json.Marshal(map[string]string{
		"name":       "ACS-JKT5",
		"base_url":   mockACS.URL,
		"secret_ref": "ENV_ACS_TOP_SECRET",
	})
	reqACS := httptest.NewRequest(http.MethodPost, "/api/v1/acs/endpoints", bytes.NewReader(acsBody))
	reqACS.Header.Set("Authorization", "Bearer "+tokAdmin)
	recACS := httptest.NewRecorder()
	h.ServeHTTP(recACS, reqACS)
	if recACS.Code != http.StatusCreated {
		t.Fatalf("create acs endpoint: %d %s", recACS.Code, recACS.Body.String())
	}
	if strings.Contains(recACS.Body.String(), "ENV_ACS_TOP_SECRET") {
		t.Fatalf("secret_ref leaked in POST response")
	}

	// List ACS endpoints must not expose secret_ref.
	reqListACS := httptest.NewRequest(http.MethodGet, "/api/v1/acs/endpoints", nil)
	reqListACS.Header.Set("Authorization", "Bearer "+tokAdmin)
	recListACS := httptest.NewRecorder()
	h.ServeHTTP(recListACS, reqListACS)
	if recListACS.Code != http.StatusOK || strings.Contains(recListACS.Body.String(), "ENV_ACS_TOP_SECRET") || !strings.Contains(recListACS.Body.String(), "ACS-JKT5") {
		t.Fatalf("unexpected ACS list response: %d %s", recListACS.Code, recListACS.Body.String())
	}

	// Cross-tenant CPE read -> 404.
	reqCross := httptest.NewRequest(http.MethodGet, "/api/v1/customers/"+custID+"/cpe", nil)
	reqCross.Header.Set("Authorization", "Bearer "+tokOther)
	recCross := httptest.NewRecorder()
	h.ServeHTTP(recCross, reqCross)
	if recCross.Code != http.StatusNotFound {
		t.Fatalf("expected 404 cross-tenant CPE read, got %d", recCross.Code)
	}

	// Valid CPE read by OPERATOR -> 200 with RX power & SSID.
	reqCPE := httptest.NewRequest(http.MethodGet, "/api/v1/customers/"+custID+"/cpe", nil)
	reqCPE.Header.Set("Authorization", "Bearer "+tokOp)
	recCPE := httptest.NewRecorder()
	h.ServeHTTP(recCPE, reqCPE)
	if recCPE.Code != http.StatusOK {
		t.Fatalf("get CPE status=%d body=%s", recCPE.Code, recCPE.Body.String())
	}
	var cpe struct {
		DeviceID   string   `json:"device_id"`
		RxPowerDBM *float64 `json:"rx_power_dbm"`
		SSID       string   `json:"ssid"`
		Online     bool     `json:"online"`
	}
	_ = json.Unmarshal(recCPE.Body.Bytes(), &cpe)
	if cpe.DeviceID != "ZTEGC-998877" || cpe.RxPowerDBM == nil || *cpe.RxPowerDBM != -20.12 || cpe.SSID != "EXAMPLE-SITI" || !cpe.Online {
		t.Fatalf("unexpected CPE payload: %+v", cpe)
	}

	// Reboot by non-ADMIN OPERATOR -> 403 Forbidden.
	reqOpReboot := httptest.NewRequest(http.MethodPost, "/api/v1/customers/"+custID+"/cpe/reboot", nil)
	reqOpReboot.Header.Set("Authorization", "Bearer "+tokOp)
	recOpReboot := httptest.NewRecorder()
	h.ServeHTTP(recOpReboot, reqOpReboot)
	if recOpReboot.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for OPERATOR reboot, got %d", recOpReboot.Code)
	}

	// Reboot #1 by ADMIN -> 202 Accepted + audit log row.
	reqReboot1 := httptest.NewRequest(http.MethodPost, "/api/v1/customers/"+custID+"/cpe/reboot", nil)
	reqReboot1.Header.Set("Authorization", "Bearer "+tokAdmin)
	recReboot1 := httptest.NewRecorder()
	h.ServeHTTP(recReboot1, reqReboot1)
	if recReboot1.Code != http.StatusAccepted || rebootHits.Load() != 1 {
		t.Fatalf("expected 202 reboot #1, got %d %s hits=%d", recReboot1.Code, recReboot1.Body.String(), rebootHits.Load())
	}

	// Reboot #2 within 60s -> 429 Too Many Requests.
	reqReboot2 := httptest.NewRequest(http.MethodPost, "/api/v1/customers/"+custID+"/cpe/reboot", nil)
	reqReboot2.Header.Set("Authorization", "Bearer "+tokAdmin)
	recReboot2 := httptest.NewRecorder()
	h.ServeHTTP(recReboot2, reqReboot2)
	if recReboot2.Code != http.StatusTooManyRequests || rebootHits.Load() != 1 {
		t.Fatalf("expected 429 rate limit on reboot #2, got %d hits=%d", recReboot2.Code, rebootHits.Load())
	}

	var auditCount int
	_ = store.Reader.QueryRow(`SELECT COUNT(*) FROM cpe_audit_logs WHERE customer_id = ? AND action = 'REBOOT' AND result = 'SUCCESS'`, custID).Scan(&auditCount)
	if auditCount != 1 {
		t.Fatalf("expected 1 cpe_audit_logs row, got %d", auditCount)
	}
}
