package httpapi

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/airing-labs/fiberdoctor/pkg/driver"
	"github.com/airing-labs/valreta/internal/audit"
	"github.com/airing-labs/valreta/internal/auth"
	"github.com/airing-labs/valreta/internal/genieacs"
	"github.com/airing-labs/valreta/internal/olt"
)

type oltDeviceDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Vendor    string `json:"vendor"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Username  string `json:"username"`
	IsActive  bool   `json:"is_active"`
	CreatedAt string `json:"created_at"`
}

type createOLTReq struct {
	Name      string `json:"name"`
	Vendor    string `json:"vendor"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Username  string `json:"username"`
	SecretRef string `json:"secret_ref"`
}

func (s *Server) handleListOLTs(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	rows, err := s.store.Reader.QueryContext(r.Context(), `
		SELECT id, name, vendor, host, port, username, is_active, created_at
		FROM olt_devices
		WHERE tenant_id = ?
		ORDER BY created_at DESC
	`, claims.TenantID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query olts failed")
		return
	}
	defer rows.Close()

	out := make([]oltDeviceDTO, 0)
	for rows.Next() {
		var o oltDeviceDTO
		var active int
		if err := rows.Scan(&o.ID, &o.Name, &o.Vendor, &o.Host, &o.Port, &o.Username, &active, &o.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "scan olt failed")
			return
		}
		o.IsActive = active == 1
		out = append(out, o)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleCreateOLT(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	var req createOLTReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Vendor = strings.ToUpper(strings.TrimSpace(req.Vendor))
	req.Host = strings.TrimSpace(req.Host)
	req.Username = strings.TrimSpace(req.Username)
	req.SecretRef = strings.TrimSpace(req.SecretRef)
	if req.Port == 0 {
		req.Port = 23
	}
	if req.Vendor != "ZTE_C320" && req.Vendor != "CDATA" {
		writeError(w, http.StatusBadRequest, "vendor must be ZTE_C320 or CDATA")
		return
	}
	if req.Name == "" || req.Host == "" || req.Username == "" || req.SecretRef == "" || req.Port < 1 || req.Port > 65535 {
		writeError(w, http.StatusBadRequest, "name, vendor, host, port, username, and secret_ref are required")
		return
	}

	id := auth.NewID("olt")
	now := time.Now().UTC().Format(time.RFC3339)
	err := s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO olt_devices (id, tenant_id, name, vendor, host, port, username, secret_ref, is_active, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?)
	`, id, claims.TenantID, req.Name, req.Vendor, req.Host, req.Port, req.Username, req.SecretRef, now); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, auditEntry(r, "olt.created", "olt", id, map[string]any{"name": req.Name, "vendor": req.Vendor}))
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create olt failed")
		return
	}

	writeJSON(w, http.StatusCreated, oltDeviceDTO{
		ID:        id,
		Name:      req.Name,
		Vendor:    req.Vendor,
		Host:      req.Host,
		Port:      req.Port,
		Username:  req.Username,
		IsActive:  true,
		CreatedAt: now,
	})
}

func (s *Server) handleOLTTriage(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	oltID := r.PathValue("id")
	if oltID == "" {
		writeError(w, http.StatusBadRequest, "missing olt id")
		return
	}

	var target olt.Target
	var secretRef string
	var isActive int
	err := s.store.Reader.QueryRowContext(r.Context(), `
		SELECT id, name, vendor, host, port, username, secret_ref, is_active
		FROM olt_devices
		WHERE id = ? AND tenant_id = ?
	`, oltID, claims.TenantID).Scan(&target.ID, &target.Name, &target.Vendor, &target.Host, &target.Port, &target.Username, &secretRef, &isActive)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "olt not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "lookup olt failed")
		return
	}
	if isActive != 1 {
		writeError(w, http.StatusUnprocessableEntity, "olt device is inactive")
		return
	}
	if secretRef != "" && s.secretResolver != nil {
		target.Password = s.secretResolver(secretRef)
	}

	summary, onus, err := s.oltReader.CaptureSummaryAndONUs(r.Context(), target)
	if err != nil {
		if errors.Is(err, olt.ErrCircuitOpen) {
			writeError(w, http.StatusServiceUnavailable, "OLT endpoint temporarily unavailable")
			return
		}
		writeError(w, http.StatusBadGateway, "failed to capture OLT diagnostics")
		return
	}

	report := olt.AnalyzeTriage(target.ID, target.Name, target.Vendor, summary, onus)
	writeJSON(w, http.StatusOK, report)
}

type opticalSourceState struct {
	Status string `json:"status"`
	Data   any    `json:"data,omitempty"`
}

type oltOpticalMatch struct {
	OLTID    string   `json:"olt_id"`
	OLTName  string   `json:"olt_name"`
	ONUID    string   `json:"onu_id"`
	PONPort  string   `json:"pon_port"`
	SN       string   `json:"sn"`
	Status   string   `json:"status"`
	RxOLTDBM *float64 `json:"rx_olt_dbm,omitempty"`
	RxONUDBM *float64 `json:"rx_onu_dbm,omitempty"`
	Bucket   string   `json:"bucket"`
}

func (s *Server) handleCustomerOptical(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	custID := r.PathValue("id")
	if custID == "" {
		writeError(w, http.StatusBadRequest, "missing customer id")
		return
	}

	var fullName, pppoeUser string
	err := s.store.Reader.QueryRowContext(r.Context(), `
		SELECT full_name, pppoe_username FROM customers WHERE id = ? AND tenant_id = ?
	`, custID, claims.TenantID).Scan(&fullName, &pppoeUser)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "customer not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "lookup customer failed")
		return
	}

	// 1. CPE telemetry from GenieACS (best-effort, non-blocking across sources).
	cpeState := opticalSourceState{Status: "not_configured"}
	var cpeBucket string
	var ep genieacs.Endpoint
	var acsSecretRef string
	acsErr := s.store.Reader.QueryRowContext(r.Context(), `
		SELECT id, base_url, secret_ref FROM acs_endpoints
		WHERE tenant_id = ? AND is_active = 1
		ORDER BY created_at DESC LIMIT 1
	`, claims.TenantID).Scan(&ep.ID, &ep.BaseURL, &acsSecretRef)
	if acsErr == nil {
		if acsSecretRef != "" && s.secretResolver != nil {
			ep.Secret = s.secretResolver(acsSecretRef)
		}
		st, gErr := s.genie.GetCPEByPPPoE(r.Context(), ep, pppoeUser)
		switch {
		case gErr == nil:
			cpeState = opticalSourceState{Status: "ok", Data: st}
			cpeStatusStr := "Online"
			if !st.Online {
				cpeStatusStr = "Offline"
			}
			cpeBucket, _ = olt.ClassifyOptical(cpeStatusStr, st.RxPowerDBM, st.RxPowerDBM)
		case errors.Is(gErr, genieacs.ErrCPENotFound):
			cpeState.Status = "not_found"
		default:
			cpeState.Status = "unavailable"
		}
	}

	// 2. OLT optical telemetry via active tenant OLT devices (read-only).
	oltState := opticalSourceState{Status: "not_configured"}
	var oltBucket string
	rows, qErr := s.store.Reader.QueryContext(r.Context(), `
		SELECT id, name, vendor, host, port, username, secret_ref
		FROM olt_devices
		WHERE tenant_id = ? AND is_active = 1
		ORDER BY created_at DESC LIMIT 5
	`, claims.TenantID)
	if qErr == nil {
		var targets []olt.Target
		for rows.Next() {
			var t olt.Target
			var secRef string
			if scanErr := rows.Scan(&t.ID, &t.Name, &t.Vendor, &t.Host, &t.Port, &t.Username, &secRef); scanErr == nil {
				if secRef != "" && s.secretResolver != nil {
					t.Password = s.secretResolver(secRef)
				}
				targets = append(targets, t)
			}
		}
		rows.Close()

		if len(targets) > 0 {
			oltState.Status = "not_found"
			anyErr := false
			for _, t := range targets {
				_, onus, capErr := s.oltReader.CaptureSummaryAndONUs(r.Context(), t)
				if capErr != nil {
					anyErr = true
					continue
				}
				if matched, ok := matchCustomerONU(onus, pppoeUser, fullName); ok {
					b, _ := olt.ClassifyOptical(matched.Status, matched.RxOLT, matched.RxONU)
					oltBucket = b
					oltState = opticalSourceState{
						Status: "ok",
						Data: oltOpticalMatch{
							OLTID:    t.ID,
							OLTName:  t.Name,
							ONUID:    matched.ONUID,
							PONPort:  fmt.Sprintf("%d/%d/%d", matched.PON.Slot, matched.PON.Subslot, matched.PON.Port),
							SN:       matched.SN,
							Status:   matched.Status,
							RxOLTDBM: matched.RxOLT,
							RxONUDBM: matched.RxONU,
							Bucket:   b,
						},
					}
					break
				}
			}
			if oltState.Status == "not_found" && anyErr {
				oltState.Status = "unavailable"
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"customer_id":    custID,
		"full_name":      fullName,
		"pppoe_username": pppoeUser,
		"diagnosis":      correlateDiagnosis(cpeBucket, oltBucket),
		"cpe":            cpeState,
		"olt":            oltState,
	})
}

func matchCustomerONU(onus []driver.ONURecord, pppoeUser, fullName string) (driver.ONURecord, bool) {
	for _, o := range onus {
		if pppoeUser != "" && strings.EqualFold(strings.TrimSpace(o.PPPoE), strings.TrimSpace(pppoeUser)) {
			return o, true
		}
	}
	lowName := strings.ToLower(strings.TrimSpace(fullName))
	if lowName == "" {
		return driver.ONURecord{}, false
	}
	for _, o := range onus {
		if strings.EqualFold(strings.TrimSpace(o.CustomerName), lowName) ||
			strings.Contains(strings.ToLower(o.Description), lowName) {
			return o, true
		}
	}
	return driver.ONURecord{}, false
}

func correlateDiagnosis(cpeBucket, oltBucket string) string {
	switch {
	case oltBucket == olt.BucketLOS || cpeBucket == olt.BucketLOS:
		return "OPTICAL_LOS"
	case oltBucket == olt.BucketKritis || cpeBucket == olt.BucketKritis:
		return "OPTICAL_CRITICAL"
	case oltBucket == olt.BucketWarning || cpeBucket == olt.BucketWarning:
		return "OPTICAL_WARNING"
	case oltBucket == olt.BucketKuat || cpeBucket == olt.BucketKuat:
		return "OPTICAL_HEALTHY"
	default:
		return "NO_SIGNAL_DATA"
	}
}
