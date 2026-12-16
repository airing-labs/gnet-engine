package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"github.com/airing-labs/gnet-engine/internal/auth"
)

func (s *Server) handleIsolateCustomer(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	custID := r.PathValue("id")
	if custID == "" {
		writeError(w, http.StatusBadRequest, "missing customer id")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	jobID := auth.NewID("prv")

	var statusCode int
	var errMsg string
	err := s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
		var routerID, fullName, phone string
		err := tx.QueryRowContext(r.Context(), `
			SELECT router_id, full_name, phone_e164
			FROM customers
			WHERE id = ? AND tenant_id = ?
		`, custID, claims.TenantID).Scan(&routerID, &fullName, &phone)
		if err == sql.ErrNoRows {
			statusCode = http.StatusNotFound
			errMsg = "customer not found"
			return err
		}
		if err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "lookup customer failed"
			return err
		}

		if _, err := tx.ExecContext(r.Context(), `
			UPDATE customers SET status = 'ISOLATED', updated_at = ? WHERE id = ? AND tenant_id = ?
		`, now, custID, claims.TenantID); err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "update customer failed"
			return err
		}

		if _, err := tx.ExecContext(r.Context(), `
			INSERT INTO provisioning_jobs (id, tenant_id, customer_id, router_id, action, status, next_run_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, 'ISOLATE', 'PENDING', ?, ?, ?)
		`, jobID, claims.TenantID, custID, routerID, now, now, now); err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "enqueue provisioning job failed"
			return err
		}

		payload, _ := json.Marshal(map[string]any{
			"customer_name": fullName,
			"phone_e164":    phone,
		})
		if _, err := tx.ExecContext(r.Context(), `
			INSERT INTO notification_jobs (id, tenant_id, customer_id, channel, template_key, payload_json, status, next_run_at, created_at)
			VALUES (?, ?, ?, 'whatsapp', 'ISOLATION_NOTICE', ?, 'PENDING', ?, ?)
		`, auth.NewID("ntf"), claims.TenantID, custID, string(payload), now, now); err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "enqueue notification job failed"
			return err
		}
		return nil
	})
	if err != nil {
		writeError(w, statusCode, errMsg)
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":  "queued",
		"action":  "ISOLATE",
		"job_id":  jobID,
		"cust_id": custID,
	})
}

func (s *Server) handleUnisolateCustomer(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	custID := r.PathValue("id")
	if custID == "" {
		writeError(w, http.StatusBadRequest, "missing customer id")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	jobID := auth.NewID("prv")

	var statusCode int
	var errMsg string
	err := s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
		var routerID string
		err := tx.QueryRowContext(r.Context(), `
			SELECT router_id FROM customers WHERE id = ? AND tenant_id = ?
		`, custID, claims.TenantID).Scan(&routerID)
		if err == sql.ErrNoRows {
			statusCode = http.StatusNotFound
			errMsg = "customer not found"
			return err
		}
		if err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "lookup customer failed"
			return err
		}

		if _, err := tx.ExecContext(r.Context(), `
			UPDATE customers SET status = 'ACTIVE', updated_at = ? WHERE id = ? AND tenant_id = ?
		`, now, custID, claims.TenantID); err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "update customer failed"
			return err
		}

		if _, err := tx.ExecContext(r.Context(), `
			INSERT INTO provisioning_jobs (id, tenant_id, customer_id, router_id, action, status, next_run_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, 'UNISOLATE', 'PENDING', ?, ?, ?)
		`, jobID, claims.TenantID, custID, routerID, now, now, now); err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "enqueue provisioning job failed"
			return err
		}
		return nil
	})
	if err != nil {
		writeError(w, statusCode, errMsg)
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":  "queued",
		"action":  "UNISOLATE",
		"job_id":  jobID,
		"cust_id": custID,
	})
}

type dashboardSummaryDTO struct {
	CustomersActive   int   `json:"customers_active"`
	CustomersIsolated int   `json:"customers_isolated"`
	InvoicesUnpaid    int   `json:"invoices_unpaid"`
	InvoicesPaid      int   `json:"invoices_paid"`
	RevenuePaid       int64 `json:"revenue_paid"`
	ReceivableUnpaid  int64 `json:"receivable_unpaid"`
	JobsPending       int   `json:"jobs_pending"`
	JobsFailed        int   `json:"jobs_failed"`
}

func (s *Server) handleDashboardSummary(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	var out dashboardSummaryDTO

	_ = s.store.Reader.QueryRowContext(r.Context(), `
		SELECT
			COALESCE(SUM(CASE WHEN status = 'ACTIVE' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'ISOLATED' THEN 1 ELSE 0 END), 0)
		FROM customers WHERE tenant_id = ?
	`, claims.TenantID).Scan(&out.CustomersActive, &out.CustomersIsolated)

	_ = s.store.Reader.QueryRowContext(r.Context(), `
		SELECT
			COALESCE(SUM(CASE WHEN status = 'UNPAID' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'PAID' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'PAID' THEN total_amount ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'UNPAID' THEN total_amount ELSE 0 END), 0)
		FROM invoices WHERE tenant_id = ?
	`, claims.TenantID).Scan(&out.InvoicesUnpaid, &out.InvoicesPaid, &out.RevenuePaid, &out.ReceivableUnpaid)

	_ = s.store.Reader.QueryRowContext(r.Context(), `
		SELECT
			COALESCE(SUM(CASE WHEN status = 'PENDING' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'FAILED' THEN 1 ELSE 0 END), 0)
		FROM provisioning_jobs WHERE tenant_id = ?
	`, claims.TenantID).Scan(&out.JobsPending, &out.JobsFailed)

	writeJSON(w, http.StatusOK, out)
}
