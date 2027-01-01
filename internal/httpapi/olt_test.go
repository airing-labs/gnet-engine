package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/airing-labs/fiberdoctor/pkg/driver"
	"github.com/airing-labs/valreta/internal/config"
	"github.com/airing-labs/valreta/internal/db"
	"github.com/airing-labs/valreta/internal/httpapi"
	"github.com/airing-labs/valreta/internal/olt"
)

type fakeOLTReader struct {
	summary  *driver.OLTSummary
	onus     []driver.ONURecord
	err      error
	calls    int
	password string
}

func (f *fakeOLTReader) CaptureSummaryAndONUs(_ context.Context, target olt.Target) (*driver.OLTSummary, []driver.ONURecord, error) {
	f.calls++
	f.password = target.Password
	return f.summary, f.onus, f.err
}

// AT-10 (HTTP API): OLT CRUD without secret leak, tenant isolation,
// blast-radius triage, and correlated CPE + OLT optical endpoint.
func TestAT10_OLTTriageAndCorrelatedOpticalAPI(t *testing.T) {
	mockACS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{
			"_id":"dev_siti",
			"_lastInform":"` + time.Now().UTC().Format(time.RFC3339) + `",
			"_deviceId":{"SerialNumber":"ZTEGC555","ProductClass":"F609"},
			"VirtualParameters":{"pppoeUsername":{"_value":"siti@example.net"},"RXPower":{"_value":-28.5}}
		}]`))
	}))
	defer mockACS.Close()

	dbPath := filepath.Join(t.TempDir(), "olt_test.db")
	store, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	rxCrit := -27.8
	fakeOLT := &fakeOLTReader{
		summary: &driver.OLTSummary{ID: "olt_1", Name: "OLT-PAP", IP: "192.0.2.10", TotalONUs: 2},
		onus: []driver.ONURecord{
			{
				OLT: "OLT-PAP", ONUID: "1/2/1:1",
				PON:   driver.PONLocation{Slot: 1, Subslot: 2, Port: 1, Index: 1},
				PPPoE: "siti@example.net", SN: "ZTEGSYNTH001", Status: "Online", RxOLT: &rxCrit,
			},
		},
	}

	cfg := config.Config{Addr: ":0", DBPath: dbPath, JWTSecret: "test-secret-key-32-bytes-minimum", Env: "test", SecretKeys: testSecretKeys(t), EgressTestAllow: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("192.0.2.0/24")}, EgressLocalAddrs: []netip.Addr{}}
	h := httpapi.NewRouterWithDeps(store, cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, fakeOLT)

	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	seedTenantOperator(t, store, "t_other", "otherisp", "admin@other.id", "SecretPass123!")
	tokA := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	tokB := loginHelper(t, h, "otherisp", "admin@other.id", "SecretPass123!")

	custID := setupBillingFixture(t, h, tokA)

	// Register ACS endpoint for Tenant A.
	acsBody, _ := json.Marshal(map[string]any{"name": "ACS-Main", "base_url": mockACS.URL, "auth_required": false})
	reqACS := httptest.NewRequest(http.MethodPost, "/api/v1/acs/endpoints", bytes.NewReader(acsBody))
	reqACS.Header.Set("Authorization", "Bearer "+tokA)
	h.ServeHTTP(httptest.NewRecorder(), reqACS)

	// Register OLT device for Tenant A; verify the secret is NOT leaked.
	oltBody, _ := json.Marshal(map[string]any{
		"name": "OLT-Papringan", "vendor": "ZTE_C320", "host": "192.0.2.10",
		"port": 23, "username": "noc", "secret": "olt-pass-1",
	})
	reqOLT := httptest.NewRequest(http.MethodPost, "/api/v1/olts", bytes.NewReader(oltBody))
	reqOLT.Header.Set("Authorization", "Bearer "+tokA)
	recOLT := httptest.NewRecorder()
	h.ServeHTTP(recOLT, reqOLT)
	if recOLT.Code != http.StatusCreated || strings.Contains(recOLT.Body.String(), "olt-pass-1") {
		t.Fatalf("create olt unexpected: %d %s", recOLT.Code, recOLT.Body.String())
	}
	var createdOLT struct{ ID string }
	_ = json.Unmarshal(recOLT.Body.Bytes(), &createdOLT)

	// Cross-tenant OLT triage -> 404.
	reqCross := httptest.NewRequest(http.MethodGet, "/api/v1/olts/"+createdOLT.ID+"/triage", nil)
	reqCross.Header.Set("Authorization", "Bearer "+tokB)
	recCross := httptest.NewRecorder()
	h.ServeHTTP(recCross, reqCross)
	if recCross.Code != http.StatusNotFound {
		t.Fatalf("expected 404 cross-tenant OLT triage, got %d", recCross.Code)
	}

	// Valid OLT triage -> read_only=true, 1 GPON_DROPCORE_FAULT incident.
	reqTri := httptest.NewRequest(http.MethodGet, "/api/v1/olts/"+createdOLT.ID+"/triage", nil)
	reqTri.Header.Set("Authorization", "Bearer "+tokA)
	recTri := httptest.NewRecorder()
	h.ServeHTTP(recTri, reqTri)
	if recTri.Code != http.StatusOK {
		t.Fatalf("triage status=%d body=%s", recTri.Code, recTri.Body.String())
	}
	var tri olt.TriageReport
	_ = json.Unmarshal(recTri.Body.Bytes(), &tri)
	if !tri.ReadOnly || tri.SOPCounts.Kritis != 1 || len(tri.Incidents) != 1 || tri.Incidents[0].Classification != olt.ClassDropcoreFault {
		t.Fatalf("unexpected triage report: %+v", tri)
	}

	// Correlated customer optical view -> combines CPE (-28.5) and OLT (-27.8) => OPTICAL_CRITICAL.
	reqOpt := httptest.NewRequest(http.MethodGet, "/api/v1/customers/"+custID+"/optical", nil)
	reqOpt.Header.Set("Authorization", "Bearer "+tokA)
	recOpt := httptest.NewRecorder()
	h.ServeHTTP(recOpt, reqOpt)
	if recOpt.Code != http.StatusOK {
		t.Fatalf("optical status=%d body=%s", recOpt.Code, recOpt.Body.String())
	}
	var optRes struct {
		Diagnosis string         `json:"diagnosis"`
		CPE       map[string]any `json:"cpe"`
		OLT       map[string]any `json:"olt"`
	}
	_ = json.Unmarshal(recOpt.Body.Bytes(), &optRes)
	if optRes.Diagnosis != "OPTICAL_CRITICAL" || optRes.CPE["status"] != "ok" || optRes.OLT["status"] != "ok" {
		t.Fatalf("unexpected correlated optical result: %+v", optRes)
	}
}
