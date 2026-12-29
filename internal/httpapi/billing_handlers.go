package httpapi

import (
	"crypto/subtle"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/airing-labs/valreta/internal/audit"
	"github.com/airing-labs/valreta/internal/auth"
	"github.com/airing-labs/valreta/internal/billing"
)

type invoiceDTO struct {
	ID            string `json:"id"`
	CustomerID    string `json:"customer_id"`
	InvoiceNumber string `json:"invoice_number"`
	PeriodStart   string `json:"period_start"`
	PeriodEnd     string `json:"period_end"`
	DueDate       string `json:"due_date"`
	DPPAmount     int64  `json:"dpp_amount"`
	PPNRateBPS    int64  `json:"ppn_rate_bps"`
	PPNAmount     int64  `json:"ppn_amount"`
	TotalAmount   int64  `json:"total_amount"`
	Status        string `json:"status"`
	PaymentURL    string `json:"payment_url"`
	PaidAt        string `json:"paid_at"`
	CreatedAt     string `json:"created_at"`
}

type createInvoiceReq struct {
	CustomerID  string `json:"customer_id"`
	PeriodStart string `json:"period_start"`
	PeriodEnd   string `json:"period_end"`
	DueDate     string `json:"due_date"`
}

func (s *Server) handleListInvoices(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	limit := parseIntQuery(r, "limit", 50, 1, 200)
	offset := parseIntQuery(r, "offset", 0, 0, 1000000)

	rows, err := s.store.Reader.QueryContext(r.Context(), `
		SELECT id, customer_id, invoice_number, period_start, period_end, due_date,
		       dpp_amount, ppn_rate_bps, ppn_amount, total_amount, status, payment_url, paid_at, created_at
		FROM invoices
		WHERE tenant_id = ?
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?
	`, claims.TenantID, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query invoices failed")
		return
	}
	defer rows.Close()

	out := make([]invoiceDTO, 0)
	for rows.Next() {
		var inv invoiceDTO
		if err := rows.Scan(&inv.ID, &inv.CustomerID, &inv.InvoiceNumber, &inv.PeriodStart, &inv.PeriodEnd, &inv.DueDate,
			&inv.DPPAmount, &inv.PPNRateBPS, &inv.PPNAmount, &inv.TotalAmount, &inv.Status, &inv.PaymentURL, &inv.PaidAt, &inv.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "scan invoice failed")
			return
		}
		out = append(out, inv)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "limit": limit, "offset": offset})
}

func (s *Server) handleCreateInvoice(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	var req createInvoiceReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.CustomerID == "" {
		writeError(w, http.StatusBadRequest, "customer_id is required")
		return
	}

	now := time.Now().UTC()
	if req.PeriodStart == "" {
		req.PeriodStart = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}
	if req.PeriodEnd == "" {
		req.PeriodEnd = time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}

	var dpp, ppnRateBPS int64
	var dueDay int
	err := s.store.Reader.QueryRowContext(r.Context(), `
		SELECT p.dpp_amount, t.ppn_rate_bps, c.due_day
		FROM customers c
		JOIN plans p ON p.id = c.plan_id
		JOIN tenants t ON t.id = c.tenant_id
		WHERE c.id = ? AND c.tenant_id = ?
	`, req.CustomerID, claims.TenantID).Scan(&dpp, &ppnRateBPS, &dueDay)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "customer not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "lookup customer plan failed")
		return
	}

	if req.DueDate == "" {
		req.DueDate = time.Date(now.Year(), now.Month(), dueDay, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}

	ppnAmount, totalAmount := billing.ComputePPN(dpp, ppnRateBPS)
	invID := auth.NewID("inv")
	invNum := billing.GenerateInvoiceNumber(now)
	createdAt := now.Format(time.RFC3339)

	_, err = s.store.ExecWrite(r.Context(), `
		INSERT INTO invoices (
			id, tenant_id, customer_id, invoice_number, period_start, period_end, due_date,
			dpp_amount, ppn_rate_bps, ppn_amount, total_amount, status, payment_url, paid_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'UNPAID', '', '', ?)
	`, invID, claims.TenantID, req.CustomerID, invNum, req.PeriodStart, req.PeriodEnd, req.DueDate,
		dpp, ppnRateBPS, ppnAmount, totalAmount, createdAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create invoice failed")
		return
	}

	writeJSON(w, http.StatusCreated, invoiceDTO{
		ID:            invID,
		CustomerID:    req.CustomerID,
		InvoiceNumber: invNum,
		PeriodStart:   req.PeriodStart,
		PeriodEnd:     req.PeriodEnd,
		DueDate:       req.DueDate,
		DPPAmount:     dpp,
		PPNRateBPS:    ppnRateBPS,
		PPNAmount:     ppnAmount,
		TotalAmount:   totalAmount,
		Status:        "UNPAID",
		CreatedAt:     createdAt,
	})
}

type createCreditNoteReq struct {
	Amount int64  `json:"amount"`
	Reason string `json:"reason"`
}

func (s *Server) handleCreateCreditNote(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	invoiceID := r.PathValue("id")
	if invoiceID == "" {
		writeError(w, http.StatusBadRequest, "missing invoice id")
		return
	}

	var req createCreditNoteReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Amount <= 0 || req.Reason == "" {
		writeError(w, http.StatusBadRequest, "amount (>0) and reason are required")
		return
	}

	cnID := auth.NewID("cn")
	now := time.Now().UTC().Format(time.RFC3339)

	var statusCode int
	var errMsg string
	err := s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
		var totalAmount, credited int64
		var invStatus string
		err := tx.QueryRowContext(r.Context(), `
			SELECT i.total_amount, i.status, COALESCE((SELECT SUM(cn.amount) FROM credit_notes cn WHERE cn.invoice_id = i.id), 0)
			FROM invoices i
			WHERE i.id = ? AND i.tenant_id = ?
		`, invoiceID, claims.TenantID).Scan(&totalAmount, &invStatus, &credited)
		if err == sql.ErrNoRows {
			statusCode = http.StatusNotFound
			errMsg = "invoice not found"
			return err
		}
		if err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "lookup invoice failed"
			return err
		}
		if invStatus == "VOID" {
			statusCode = http.StatusBadRequest
			errMsg = "cannot credit void invoice"
			return fmt.Errorf("void invoice")
		}
		if req.Amount > (totalAmount - credited) {
			statusCode = http.StatusBadRequest
			errMsg = "credit note exceeds remaining invoice amount"
			return fmt.Errorf("credit exceeds remaining")
		}

		_, err = tx.ExecContext(r.Context(), `
			INSERT INTO credit_notes (id, tenant_id, invoice_id, amount, reason, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, cnID, claims.TenantID, invoiceID, req.Amount, req.Reason, claims.Sub, now)
		if err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "insert credit note failed"
			return err
		}
		if err := audit.Record(r.Context(), tx, auditEntry(r, "credit_note.created", "credit_note", cnID, map[string]any{"invoice_id": invoiceID, "amount": req.Amount})); err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "audit credit note failed"
			return err
		}
		return nil
	})
	if err != nil {
		writeError(w, statusCode, errMsg)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"id":         cnID,
		"invoice_id": invoiceID,
		"amount":     req.Amount,
		"reason":     req.Reason,
		"created_at": now,
	})
}

func (s *Server) handleExportInvoicesCSV(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	month := strings.TrimSpace(r.URL.Query().Get("month")) // optional YYYY-MM filter

	query := `
		SELECT i.invoice_number, c.code, c.full_name, i.period_start, i.due_date,
		       i.dpp_amount, i.ppn_rate_bps, i.ppn_amount, i.total_amount, i.status, i.paid_at
		FROM invoices i
		JOIN customers c ON c.id = i.customer_id
		WHERE i.tenant_id = ?
	`
	args := []any{claims.TenantID}
	if month != "" {
		query += " AND substr(i.period_start, 1, 7) = ?"
		args = append(args, month)
	}
	query += " ORDER BY i.created_at ASC"

	rows, err := s.store.Reader.QueryContext(r.Context(), query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "export query failed")
		return
	}
	defer rows.Close()

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="invoices-tax-export.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"invoice_number", "customer_code", "customer_name", "period_start", "due_date", "dpp_amount", "ppn_rate_bps", "ppn_amount", "total_amount", "status", "paid_at"})

	for rows.Next() {
		var invNum, code, name, pStart, due, status, paidAt string
		var dpp, bps, ppn, total int64
		if err := rows.Scan(&invNum, &code, &name, &pStart, &due, &dpp, &bps, &ppn, &total, &status, &paidAt); err != nil {
			continue
		}
		_ = cw.Write([]string{
			invNum, code, name, pStart, due,
			strconv.FormatInt(dpp, 10), strconv.FormatInt(bps, 10),
			strconv.FormatInt(ppn, 10), strconv.FormatInt(total, 10),
			status, paidAt,
		})
	}
	cw.Flush()
}

type xenditWebhookReq struct {
	ID         string `json:"id"`
	ExternalID string `json:"external_id"`
	Status     string `json:"status"`
	Amount     int64  `json:"amount"`
	PaidAt     string `json:"paid_at"`
}

func (s *Server) handleXenditWebhook(w http.ResponseWriter, r *http.Request) {
	expected := s.cfg.XenditCallbackToken
	got := r.Header.Get("X-Callback-Token")
	if expected == "" || got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(expected)) != 1 {
		writeError(w, http.StatusUnauthorized, "invalid callback token")
		return
	}

	// Optional replay guard (> 5 minutes) when webhook-timestamp header is sent.
	if tsRaw := strings.TrimSpace(r.Header.Get("X-Callback-Timestamp")); tsRaw != "" {
		ts, err := time.Parse(time.RFC3339, tsRaw)
		if err != nil || time.Since(ts) > 5*time.Minute || time.Until(ts) > 5*time.Minute {
			writeError(w, http.StatusUnauthorized, "stale callback timestamp")
			return
		}
	}

	var req xenditWebhookReq
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.ID == "" || req.ExternalID == "" {
		writeError(w, http.StatusBadRequest, "id and external_id are required")
		return
	}

	redactedPayload, _ := json.Marshal(map[string]any{
		"id":          req.ID,
		"external_id": req.ExternalID,
		"status":      req.Status,
		"amount":      req.Amount,
	})
	now := time.Now().UTC().Format(time.RFC3339)

	var alreadyProcessed bool
	var statusCode int
	var errMsg string

	err := s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
		var invID, tenantID, customerID, routerID, custStatus, phone, fullName, invNum string
		err := tx.QueryRowContext(r.Context(), `
			SELECT i.id, i.tenant_id, i.customer_id, c.router_id, c.status, c.phone_e164, c.full_name, i.invoice_number
			FROM invoices i
			JOIN customers c ON c.id = i.customer_id
			WHERE i.id = ? OR i.invoice_number = ?
		`, req.ExternalID, req.ExternalID).Scan(&invID, &tenantID, &customerID, &routerID, &custStatus, &phone, &fullName, &invNum)
		if err == sql.ErrNoRows {
			statusCode = http.StatusNotFound
			errMsg = "invoice not found"
			return err
		}
		if err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "lookup invoice failed"
			return err
		}

		// Idempotency gate via UNIQUE(provider, external_payment_id).
		res, err := tx.ExecContext(r.Context(), `
			INSERT OR IGNORE INTO payment_events (
				id, tenant_id, invoice_id, provider, external_payment_id, amount, status, raw_payload_redacted, received_at
			) VALUES (?, ?, ?, 'xendit', ?, ?, ?, ?, ?)
		`, auth.NewID("pay"), tenantID, invID, req.ID, req.Amount, req.Status, string(redactedPayload), now)
		if err != nil {
			statusCode = http.StatusInternalServerError
			errMsg = "record payment event failed"
			return err
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			alreadyProcessed = true
			return nil
		}

		upperStatus := strings.ToUpper(strings.TrimSpace(req.Status))
		if upperStatus == "PAID" || upperStatus == "SETTLED" {
			paidAt := req.PaidAt
			if paidAt == "" {
				paidAt = now
			}
			if _, err := tx.ExecContext(r.Context(), `
				UPDATE invoices SET status = 'PAID', paid_at = ? WHERE id = ? AND status = 'UNPAID'
			`, paidAt, invID); err != nil {
				statusCode = http.StatusInternalServerError
				errMsg = "mark invoice paid failed"
				return err
			}

			if custStatus == "ISOLATED" {
				_, _ = tx.ExecContext(r.Context(), `UPDATE customers SET status = 'ACTIVE', updated_at = ? WHERE id = ?`, now, customerID)
			}

			// Enqueue MikroTik UNISOLATE outbox job.
			if _, err := tx.ExecContext(r.Context(), `
				INSERT INTO provisioning_jobs (id, tenant_id, customer_id, router_id, action, status, next_run_at, created_at, updated_at)
				VALUES (?, ?, ?, ?, 'UNISOLATE', 'PENDING', ?, ?, ?)
			`, auth.NewID("prv"), tenantID, customerID, routerID, now, now, now); err != nil {
				statusCode = http.StatusInternalServerError
				errMsg = "enqueue provisioning job failed"
				return err
			}

			// Enqueue WhatsApp receipt notification outbox job.
			notifPayload, _ := json.Marshal(map[string]any{
				"invoice_number": invNum,
				"customer_name":  fullName,
				"phone_e164":     phone,
				"amount":         req.Amount,
			})
			if _, err := tx.ExecContext(r.Context(), `
				INSERT INTO notification_jobs (id, tenant_id, customer_id, channel, template_key, payload_json, status, next_run_at, created_at)
				VALUES (?, ?, ?, 'whatsapp', 'PAYMENT_RECEIPT', ?, 'PENDING', ?, ?)
			`, auth.NewID("ntf"), tenantID, customerID, string(notifPayload), now, now); err != nil {
				statusCode = http.StatusInternalServerError
				errMsg = "enqueue notification job failed"
				return err
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, statusCode, errMsg)
		return
	}

	if alreadyProcessed {
		writeJSON(w, http.StatusOK, map[string]string{"status": "already_processed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "processed"})
}
