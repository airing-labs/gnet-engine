package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/airing-labs/valreta/internal/audit"
	"github.com/airing-labs/valreta/internal/auth"
	"github.com/airing-labs/valreta/internal/genieacs"
)

type acsEndpointDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	BaseURL   string `json:"base_url"`
	IsActive  bool   `json:"is_active"`
	CreatedAt string `json:"created_at"`
}

type createACSEndpointReq struct {
	Name      string `json:"name"`
	BaseURL   string `json:"base_url"`
	SecretRef string `json:"secret_ref"`
}

func (s *Server) handleListACSEndpoints(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	rows, err := s.store.Reader.QueryContext(r.Context(), `
		SELECT id, name, base_url, is_active, created_at
		FROM acs_endpoints
		WHERE tenant_id = ?
		ORDER BY created_at DESC
	`, claims.TenantID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query acs endpoints failed")
		return
	}
	defer rows.Close()

	out := make([]acsEndpointDTO, 0)
	for rows.Next() {
		var ep acsEndpointDTO
		var active int
		if err := rows.Scan(&ep.ID, &ep.Name, &ep.BaseURL, &active, &ep.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "scan acs endpoint failed")
			return
		}
		ep.IsActive = active == 1
		out = append(out, ep)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleCreateACSEndpoint(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	var req createACSEndpointReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.BaseURL = strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	req.SecretRef = strings.TrimSpace(req.SecretRef)

	u, err := url.Parse(req.BaseURL)
	if req.Name == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		writeError(w, http.StatusBadRequest, "name and valid http/https base_url are required")
		return
	}

	id := auth.NewID("acs")
	now := time.Now().UTC().Format(time.RFC3339)
	err = s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO acs_endpoints (id, tenant_id, name, base_url, secret_ref, is_active, created_at)
		VALUES (?, ?, ?, ?, ?, 1, ?)
	`, id, claims.TenantID, req.Name, req.BaseURL, req.SecretRef, now); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, auditEntry(r, "acs_endpoint.created", "acs_endpoint", id, map[string]any{"name": req.Name}))
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create acs endpoint failed")
		return
	}

	writeJSON(w, http.StatusCreated, acsEndpointDTO{
		ID:        id,
		Name:      req.Name,
		BaseURL:   req.BaseURL,
		IsActive:  true,
		CreatedAt: now,
	})
}

func (s *Server) resolveCustomerAndACS(ctx context.Context, tenantID, custID string) (pppoeUser string, ep genieacs.Endpoint, httpErr int, msg string) {
	err := s.store.Reader.QueryRowContext(ctx, `
		SELECT pppoe_username FROM customers WHERE id = ? AND tenant_id = ?
	`, custID, tenantID).Scan(&pppoeUser)
	if err == sql.ErrNoRows {
		return "", genieacs.Endpoint{}, http.StatusNotFound, "customer not found"
	}
	if err != nil {
		return "", genieacs.Endpoint{}, http.StatusInternalServerError, "lookup customer failed"
	}

	var secretRef string
	err = s.store.Reader.QueryRowContext(ctx, `
		SELECT id, base_url, secret_ref
		FROM acs_endpoints
		WHERE tenant_id = ? AND is_active = 1
		ORDER BY created_at DESC
		LIMIT 1
	`, tenantID).Scan(&ep.ID, &ep.BaseURL, &secretRef)
	if err == sql.ErrNoRows {
		return "", genieacs.Endpoint{}, http.StatusUnprocessableEntity, "no active GenieACS endpoint configured"
	}
	if err != nil {
		return "", genieacs.Endpoint{}, http.StatusInternalServerError, "lookup acs endpoint failed"
	}

	if secretRef != "" && s.secretResolver != nil {
		ep.Secret = s.secretResolver(secretRef)
	}
	return pppoeUser, ep, 0, ""
}

func (s *Server) handleGetCustomerCPE(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	custID := r.PathValue("id")
	if custID == "" {
		writeError(w, http.StatusBadRequest, "missing customer id")
		return
	}

	pppoeUser, ep, code, msg := s.resolveCustomerAndACS(r.Context(), claims.TenantID, custID)
	if code != 0 {
		writeError(w, code, msg)
		return
	}

	st, err := s.genie.GetCPEByPPPoE(r.Context(), ep, pppoeUser)
	if err != nil {
		switch {
		case errors.Is(err, genieacs.ErrCPENotFound):
			writeError(w, http.StatusNotFound, "cpe device not found in GenieACS")
		case errors.Is(err, genieacs.ErrCircuitOpen):
			writeError(w, http.StatusServiceUnavailable, "GenieACS endpoint temporarily unavailable")
		default:
			writeError(w, http.StatusBadGateway, "failed to query GenieACS")
		}
		return
	}

	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleRebootCustomerCPE(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())

	custID := r.PathValue("id")
	if custID == "" {
		writeError(w, http.StatusBadRequest, "missing customer id")
		return
	}

	pppoeUser, ep, code, msg := s.resolveCustomerAndACS(r.Context(), claims.TenantID, custID)
	if code != 0 {
		writeError(w, code, msg)
		return
	}

	if !s.allowCPEReboot(custID) {
		writeError(w, http.StatusTooManyRequests, "reboot rate limit exceeded (max 1 per 60s)")
		return
	}

	st, err := s.genie.GetCPEByPPPoE(r.Context(), ep, pppoeUser)
	if err != nil {
		switch {
		case errors.Is(err, genieacs.ErrCPENotFound):
			writeError(w, http.StatusNotFound, "cpe device not found in GenieACS")
		case errors.Is(err, genieacs.ErrCircuitOpen):
			writeError(w, http.StatusServiceUnavailable, "GenieACS endpoint temporarily unavailable")
		default:
			writeError(w, http.StatusBadGateway, "failed to query GenieACS")
		}
		return
	}

	if err := s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
		return audit.Record(r.Context(), tx, auditEntry(r, "cpe.reboot.requested", "customer", custID, map[string]any{"customer_id": custID}))
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "audit reboot request failed")
		return
	}
	// The reboot and its audit records must survive a client disconnect.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
	defer cancel()
	rebootErr := s.genie.RebootCPE(ctx, ep, st.DeviceID)
	auditAction := "cpe.reboot.succeeded"
	if rebootErr != nil {
		auditAction = "cpe.reboot.failed"
	}
	if err := s.store.WithWriteTx(ctx, func(tx *sql.Tx) error {
		return audit.Record(ctx, tx, auditEntry(r, auditAction, "customer", custID, map[string]any{"customer_id": custID}))
	}); err != nil && s.logger != nil {
		s.logger.Error("audit reboot result failed", "error", err)
	}
	result := "SUCCESS"
	if rebootErr != nil {
		result = "FAILED"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, _ = s.store.ExecWrite(ctx, `
		INSERT INTO cpe_audit_logs (id, tenant_id, customer_id, device_id, action, actor_id, result, created_at)
		VALUES (?, ?, ?, ?, 'REBOOT', ?, ?, ?)
	`, auth.NewID("aud"), claims.TenantID, custID, st.DeviceID, claims.Sub, result, now)

	if rebootErr != nil {
		if errors.Is(rebootErr, genieacs.ErrCircuitOpen) {
			writeError(w, http.StatusServiceUnavailable, "GenieACS endpoint temporarily unavailable")
			return
		}
		writeError(w, http.StatusBadGateway, "CPE reboot command failed")
		return
	}

	s.markCPEReboot(custID)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":      "reboot_sent",
		"customer_id": custID,
		"device_id":   st.DeviceID,
	})
}

func (s *Server) allowCPEReboot(custID string) bool {
	s.rebootMu.Lock()
	defer s.rebootMu.Unlock()
	last, ok := s.rebootLast[custID]
	if !ok {
		return true
	}
	return time.Since(last) >= s.rebootCooldown
}

func (s *Server) markCPEReboot(custID string) {
	s.rebootMu.Lock()
	defer s.rebootMu.Unlock()
	if s.rebootLast == nil {
		s.rebootLast = make(map[string]time.Time)
	}
	s.rebootLast[custID] = time.Now()
}
