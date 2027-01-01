package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/airing-labs/valreta/internal/audit"
	"github.com/airing-labs/valreta/internal/auth"
	"github.com/airing-labs/valreta/internal/genieacs"
	"github.com/airing-labs/valreta/internal/secret"
)

type acsEndpointDTO struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	BaseURL         string `json:"base_url"`
	AuthRequired    bool   `json:"auth_required"`
	IsActive        bool   `json:"is_active"`
	SecretStatus    string `json:"secret_status"`
	SecretRotatedAt string `json:"secret_rotated_at"`
	EgressStatus    string `json:"egress_status"`
	CreatedAt       string `json:"created_at"`
}

type createACSEndpointReq struct {
	Name         string  `json:"name"`
	BaseURL      string  `json:"base_url"`
	Secret       *string `json:"secret"`
	AuthRequired *bool   `json:"auth_required"`
	SecretRef    *string `json:"secret_ref"`
}

func (s *Server) handleListACSEndpoints(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	rows, err := s.store.Reader.QueryContext(r.Context(), `
		SELECT id, name, base_url, auth_required, is_active, created_at
		FROM acs_endpoints
		WHERE tenant_id = ?
		ORDER BY created_at DESC
	`, claims.TenantID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query acs endpoints failed")
		return
	}
	out := make([]acsEndpointDTO, 0)
	for rows.Next() {
		var ep acsEndpointDTO
		var authRequired, active int
		if err := rows.Scan(&ep.ID, &ep.Name, &ep.BaseURL, &authRequired, &active, &ep.CreatedAt); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "scan acs endpoint failed")
			return
		}
		ep.AuthRequired = authRequired == 1
		ep.IsActive = active == 1
		out = append(out, ep)
	}
	rows.Close()
	for i := range out {
		bound, boundErr := acsBoundAddress(out[i].BaseURL)
		// Legacy userinfo is never shown; the device reads perlu_diisi
		// until the secret is filled and the stored URL is cleaned.
		out[i].BaseURL = secret.MaskBaseURL(out[i].BaseURL)
		out[i].SecretStatus, out[i].SecretRotatedAt = s.secretStatusFor(
			r.Context(), claims.TenantID, secret.PurposeACS, out[i].ID, bound, boundErr, out[i].AuthRequired)
		if host, opt, ok := acsEgressOptions(out[i].BaseURL); ok {
			out[i].EgressStatus = s.egressPolicy(claims.TenantID).ListStatus(host, opt, false)
		} else {
			out[i].EgressStatus = "alamat_ditolak"
		}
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
	if rejectSecretRef(w, req.SecretRef) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name and valid http/https base_url are required")
		return
	}
	baseURL, err := secret.NormalizeBaseURL(req.BaseURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "base_url tidak sah: hanya http/https dengan host, tanpa userinfo, query, atau fragment")
		return
	}
	// Authentication must be explicit: either a write-only secret, or
	// auth_required=false with no secret. Every other combination is 400.
	noAuth := req.AuthRequired != nil && !*req.AuthRequired
	switch {
	case noAuth && req.Secret != nil:
		writeError(w, http.StatusBadRequest, "auth_required=false tidak boleh digabung dengan secret")
		return
	case !noAuth && req.Secret == nil:
		writeError(w, http.StatusBadRequest, "isi field secret, atau nyatakan auth_required=false bila ACS tanpa autentikasi")
		return
	case req.Secret != nil:
		if err := secret.ValidateValue(*req.Secret); err != nil {
			writeError(w, http.StatusBadRequest, "secret tidak sah: 1-1024 byte tanpa karakter kontrol")
			return
		}
		if s.keyringFor() == nil {
			writeError(w, http.StatusServiceUnavailable, "secret keyring belum dikonfigurasi di server")
			return
		}
	}
	authRequired := 1
	status := secret.StatusTerisi
	if noAuth {
		authRequired = 0
		status = secret.StatusTidakPerlu
	}

	id := auth.NewID("acs")
	now := time.Now().UTC().Format(time.RFC3339)
	err = s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO acs_endpoints (id, tenant_id, name, base_url, secret_ref, auth_required, is_active, created_at)
		VALUES (?, ?, ?, ?, '', ?, 1, ?)
	`, id, claims.TenantID, req.Name, baseURL, authRequired, now); err != nil {
			return err
		}
		if err := audit.Record(r.Context(), tx, auditEntry(r, "acs_endpoint.created", "acs_endpoint", id, map[string]any{"name": req.Name})); err != nil {
			return err
		}
		if req.Secret == nil {
			return nil
		}
		_, err := s.putSecretTx(r.Context(), tx, r, "acs_endpoint", secret.PurposeACS, id, baseURL, *req.Secret, now)
		return err
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create acs endpoint failed")
		return
	}

	writeJSON(w, http.StatusCreated, acsEndpointDTO{
		ID:           id,
		Name:         req.Name,
		BaseURL:      baseURL,
		AuthRequired: !noAuth,
		IsActive:     true,
		SecretStatus: status,
		CreatedAt:    now,
	})
}

// resolveACSEndpoint returns the tenant's active ACS endpoint with its
// credential resolved. errNeedsSecretHTTP means the caller must not open
// a connection: the credential is missing, bound to another address, the
// stored base_url still carries legacy userinfo, or decryption failed.
// An endpoint with auth_required=0 is ready without a credential.
func (s *Server) resolveACSEndpoint(ctx context.Context, tenantID string) (genieacs.Endpoint, error) {
	var ep genieacs.Endpoint
	var authRequired int
	err := s.store.Reader.QueryRowContext(ctx, `
		SELECT id, base_url, auth_required
		FROM acs_endpoints
		WHERE tenant_id = ? AND is_active = 1
		ORDER BY created_at DESC
		LIMIT 1
	`, tenantID).Scan(&ep.ID, &ep.BaseURL, &authRequired)
	if err != nil {
		return genieacs.Endpoint{}, err
	}
	bound, boundErr := acsBoundAddress(ep.BaseURL)
	ep.TenantID = tenantID
	if host, opt, ok := acsEgressOptions(bound); ok && boundErr == nil {
		tgt, egressErr := s.resolveEgress(ctx, tenantID, host, opt)
		if egressErr != nil {
			return genieacs.Endpoint{}, egressErr
		}
		ep.Egress = tgt
	}
	if errors.Is(boundErr, errNeedsSecretHTTP) {
		// Legacy userinfo in the stored URL: never connect with it.
		return genieacs.Endpoint{}, errNeedsSecretHTTP
	}
	if authRequired == 0 {
		ep.BaseURL = bound
		ep.Secret = ""
		return ep, nil
	}
	if boundErr != nil {
		return genieacs.Endpoint{}, errNeedsSecretHTTP
	}
	value, _, err := s.resolveSecret(ctx, tenantID, secret.PurposeACS, ep.ID, bound)
	if err != nil {
		return genieacs.Endpoint{}, err
	}
	ep.BaseURL = bound
	ep.Secret = value
	return ep, nil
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

	ep, err = s.resolveACSEndpoint(ctx, tenantID)
	if err == sql.ErrNoRows {
		return "", genieacs.Endpoint{}, http.StatusUnprocessableEntity, "no active GenieACS endpoint configured"
	}
	if errors.Is(err, errAlamatDitolak) {
		return "", genieacs.Endpoint{}, http.StatusUnprocessableEntity, alamatDitolakMsg
	}
	if errors.Is(err, errNeedsSecretHTTP) {
		return "", genieacs.Endpoint{}, http.StatusUnprocessableEntity, "needs_secret: kredensial ACS belum diisi atau alamat berubah; ADMIN harus mengisi ulang kredensial"
	}
	if err != nil {
		return "", genieacs.Endpoint{}, http.StatusInternalServerError, "lookup acs endpoint failed"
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
