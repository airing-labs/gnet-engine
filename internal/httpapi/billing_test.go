package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func setupBillingFixture(t *testing.T, h http.Handler, tok string) (custID string) {
	t.Helper()
	do := func(method, path string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	rPlan := do(http.MethodPost, "/api/v1/plans", map[string]any{
		"name": "Fiber 30M", "dpp_amount": 200000, "mikrotik_profile": "30M",
	})
	if rPlan.Code != http.StatusCreated {
		t.Fatalf("create plan: %d %s", rPlan.Code, rPlan.Body.String())
	}
	var plan struct{ ID string }
	_ = json.Unmarshal(rPlan.Body.Bytes(), &plan)

	rRtr := do(http.MethodPost, "/api/v1/routers", map[string]any{
		"name": "CCR-1", "host": "192.0.2.20", "username": "valreta", "secret": "router-pass-1",
	})
	if rRtr.Code != http.StatusCreated {
		t.Fatalf("create router: %d %s", rRtr.Code, rRtr.Body.String())
	}
	var rtr struct{ ID string }
	_ = json.Unmarshal(rRtr.Body.Bytes(), &rtr)

	rCust := do(http.MethodPost, "/api/v1/customers", map[string]any{
		"code": "C-100", "full_name": "Siti Aminah", "phone_e164": "6281299988877",
		"pppoe_username": "siti@example.net", "router_id": rtr.ID, "plan_id": plan.ID, "due_day": 15,
	})
	if rCust.Code != http.StatusCreated {
		t.Fatalf("create customer: %d %s", rCust.Code, rCust.Body.String())
	}
	var cust struct{ ID string }
	_ = json.Unmarshal(rCust.Body.Bytes(), &cust)
	return cust.ID
}

// AT-02 & AT-03: Tax snapshot locked at issuance, tenant rate change does not mutate old invoices,
// and corrections only via credit_notes.
func TestAT02_AT03_TaxSnapshotAndAppendOnlyCreditNote(t *testing.T) {
	store, h, _ := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	tok := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	custID := setupBillingFixture(t, h, tok)

	reqBody, _ := json.Marshal(map[string]string{"customer_id": custID})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/invoices", bytes.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invoice: %d %s", rec.Code, rec.Body.String())
	}
	var inv struct {
		ID          string `json:"id"`
		DPPAmount   int64  `json:"dpp_amount"`
		PPNRateBPS  int64  `json:"ppn_rate_bps"`
		PPNAmount   int64  `json:"ppn_amount"`
		TotalAmount int64  `json:"total_amount"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &inv)
	// 200,000 * 11% = 22,000 -> total 222,000
	if inv.DPPAmount != 200000 || inv.PPNRateBPS != 1100 || inv.PPNAmount != 22000 || inv.TotalAmount != 222000 {
		t.Fatalf("unexpected tax calculation: %+v", inv)
	}

	// Simulate tenant PPN rate hike to 12% (1200 bps).
	if _, err := store.ExecWrite(context.Background(), `UPDATE tenants SET ppn_rate_bps = 1200 WHERE id = 't_example'`); err != nil {
		t.Fatalf("update tenant ppn: %v", err)
	}

	// Existing invoice must keep 11% snapshot.
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/invoices", nil)
	reqList.Header.Set("Authorization", "Bearer "+tok)
	recList := httptest.NewRecorder()
	h.ServeHTTP(recList, reqList)
	if !strings.Contains(recList.Body.String(), `"ppn_amount":22000`) {
		t.Fatalf("existing invoice mutated after tenant PPN rate change: %s", recList.Body.String())
	}

	// Credit note exceeding total_amount must fail 400.
	badCN, _ := json.Marshal(map[string]any{"amount": 300000, "reason": "terlalu besar"})
	reqBadCN := httptest.NewRequest(http.MethodPost, "/api/v1/invoices/"+inv.ID+"/credit-note", bytes.NewReader(badCN))
	reqBadCN.Header.Set("Authorization", "Bearer "+tok)
	recBadCN := httptest.NewRecorder()
	h.ServeHTTP(recBadCN, reqBadCN)
	if recBadCN.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for excessive credit note, got %d", recBadCN.Code)
	}

	// Valid partial credit note must succeed 201.
	okCN, _ := json.Marshal(map[string]any{"amount": 22000, "reason": "diskon gangguan"})
	reqOkCN := httptest.NewRequest(http.MethodPost, "/api/v1/invoices/"+inv.ID+"/credit-note", bytes.NewReader(okCN))
	reqOkCN.Header.Set("Authorization", "Bearer "+tok)
	recOkCN := httptest.NewRecorder()
	h.ServeHTTP(recOkCN, reqOkCN)
	if recOkCN.Code != http.StatusCreated {
		t.Fatalf("expected 201 credit note, got %d %s", recOkCN.Code, recOkCN.Body.String())
	}

	// CSV export contains header + invoice row.
	reqCSV := httptest.NewRequest(http.MethodGet, "/api/v1/invoices/export.csv", nil)
	reqCSV.Header.Set("Authorization", "Bearer "+tok)
	recCSV := httptest.NewRecorder()
	h.ServeHTTP(recCSV, reqCSV)
	if recCSV.Code != http.StatusOK || !strings.Contains(recCSV.Body.String(), "222000") {
		t.Fatalf("unexpected CSV export: %d %s", recCSV.Code, recCSV.Body.String())
	}
}

// AT-04 & AT-05: Xendit webhook security (401 on bad token) and idempotency (2x same payment ID -> 1 job each).
func TestAT04_AT05_XenditWebhookSecurityAndIdempotency(t *testing.T) {
	store, h, cfg := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	tok := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	custID := setupBillingFixture(t, h, tok)

	// Mark customer as ISOLATED first to verify auto-unisolir on payment.
	_, _ = store.ExecWrite(context.Background(), `UPDATE customers SET status = 'ISOLATED' WHERE id = ?`, custID)

	reqBody, _ := json.Marshal(map[string]string{"customer_id": custID})
	reqInv := httptest.NewRequest(http.MethodPost, "/api/v1/invoices", bytes.NewReader(reqBody))
	reqInv.Header.Set("Authorization", "Bearer "+tok)
	recInv := httptest.NewRecorder()
	h.ServeHTTP(recInv, reqInv)
	var inv struct {
		ID          string `json:"id"`
		TotalAmount int64  `json:"total_amount"`
	}
	_ = json.Unmarshal(recInv.Body.Bytes(), &inv)

	webhookPayload, _ := json.Marshal(map[string]any{
		"id":          "xnd_pay_001",
		"external_id": inv.ID,
		"status":      "PAID",
		"amount":      inv.TotalAmount,
	})

	// AT-05: Invalid token -> 401 Unauthorized.
	reqUnauth := httptest.NewRequest(http.MethodPost, "/webhooks/xendit", bytes.NewReader(webhookPayload))
	reqUnauth.Header.Set("X-Callback-Token", "wrong-token")
	recUnauth := httptest.NewRecorder()
	h.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong token, got %d", recUnauth.Code)
	}

	// AT-04: First valid webhook -> processed.
	req1 := httptest.NewRequest(http.MethodPost, "/webhooks/xendit", bytes.NewReader(webhookPayload))
	req1.Header.Set("X-Callback-Token", cfg.XenditCallbackToken)
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK || !strings.Contains(rec1.Body.String(), `"processed"`) {
		t.Fatalf("first webhook failed: %d %s", rec1.Code, rec1.Body.String())
	}

	// AT-04: Duplicate webhook with same payment ID -> 200 already_processed.
	req2 := httptest.NewRequest(http.MethodPost, "/webhooks/xendit", bytes.NewReader(webhookPayload))
	req2.Header.Set("X-Callback-Token", cfg.XenditCallbackToken)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), `"already_processed"`) {
		t.Fatalf("duplicate webhook unexpected: %d %s", rec2.Code, rec2.Body.String())
	}

	// Verify exact DB counts: 1 payment_event, 1 provisioning_job (UNISOLATE), 1 notification_job, customer ACTIVE.
	var payCnt, provCnt, notifCnt int
	var custStatus string
	_ = store.Reader.QueryRow(`SELECT COUNT(*) FROM payment_events WHERE invoice_id = ?`, inv.ID).Scan(&payCnt)
	_ = store.Reader.QueryRow(`SELECT COUNT(*) FROM provisioning_jobs WHERE customer_id = ? AND action = 'UNISOLATE'`, custID).Scan(&provCnt)
	_ = store.Reader.QueryRow(`SELECT COUNT(*) FROM notification_jobs WHERE customer_id = ?`, custID).Scan(&notifCnt)
	_ = store.Reader.QueryRow(`SELECT status FROM customers WHERE id = ?`, custID).Scan(&custStatus)

	if payCnt != 1 || provCnt != 1 || notifCnt != 1 || custStatus != "ACTIVE" {
		t.Fatalf("idempotency invariant broken: pay=%d prov=%d notif=%d custStatus=%s", payCnt, provCnt, notifCnt, custStatus)
	}
}

func TestManualIsolateUnisolateAndSummary(t *testing.T) {
	store, h, _ := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	seedTenantOperator(t, store, "t_other", "otherisp", "admin@other.id", "SecretPass123!")
	tokA := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	tokB := loginHelper(t, h, "otherisp", "admin@other.id", "SecretPass123!")
	custID := setupBillingFixture(t, h, tokA)

	// Cross-tenant isolate must return 404.
	reqCross := httptest.NewRequest(http.MethodPost, "/api/v1/customers/"+custID+"/isolate", nil)
	reqCross.Header.Set("Authorization", "Bearer "+tokB)
	recCross := httptest.NewRecorder()
	h.ServeHTTP(recCross, reqCross)
	if recCross.Code != http.StatusNotFound {
		t.Fatalf("expected 404 cross-tenant isolate, got %d", recCross.Code)
	}

	// Valid isolate by tenant A -> 202.
	reqIso := httptest.NewRequest(http.MethodPost, "/api/v1/customers/"+custID+"/isolate", nil)
	reqIso.Header.Set("Authorization", "Bearer "+tokA)
	recIso := httptest.NewRecorder()
	h.ServeHTTP(recIso, reqIso)
	if recIso.Code != http.StatusAccepted {
		t.Fatalf("expected 202 isolate, got %d %s", recIso.Code, recIso.Body.String())
	}

	// Summary reflects 1 isolated customer and 1 pending job.
	reqSum := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/summary", nil)
	reqSum.Header.Set("Authorization", "Bearer "+tokA)
	recSum := httptest.NewRecorder()
	h.ServeHTTP(recSum, reqSum)
	if recSum.Code != http.StatusOK {
		t.Fatalf("summary status=%d", recSum.Code)
	}
	var sum struct {
		CustomersIsolated int `json:"customers_isolated"`
		JobsPending       int `json:"jobs_pending"`
	}
	_ = json.Unmarshal(recSum.Body.Bytes(), &sum)
	if sum.CustomersIsolated != 1 || sum.JobsPending != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	// Valid unisolate -> 202.
	reqUn := httptest.NewRequest(http.MethodPost, "/api/v1/customers/"+custID+"/unisolate", nil)
	reqUn.Header.Set("Authorization", "Bearer "+tokA)
	recUn := httptest.NewRecorder()
	h.ServeHTTP(recUn, reqUn)
	if recUn.Code != http.StatusAccepted {
		t.Fatalf("expected 202 unisolate, got %d", recUn.Code)
	}
}
