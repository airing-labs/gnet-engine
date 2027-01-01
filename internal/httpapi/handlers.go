package httpapi

import (
	"database/sql"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/airing-labs/valreta/internal/audit"
	"github.com/airing-labs/valreta/internal/auth"
	"github.com/airing-labs/valreta/internal/config"
	"github.com/airing-labs/valreta/internal/db"
	"github.com/airing-labs/valreta/internal/genieacs"
	"github.com/airing-labs/valreta/internal/olt"
	"github.com/airing-labs/valreta/internal/secret"
	"github.com/airing-labs/valreta/internal/web"
)

// Server wires HTTP routes for Valreta.
type Server struct {
	store          *db.Store
	cfg            config.Config
	logger         *slog.Logger
	genie          genieacs.Bridge
	oltReader      olt.ReadOnlyReader
	keyring        *secret.Keyring
	rebootMu       sync.Mutex
	rebootLast     map[string]time.Time
	rebootCooldown time.Duration
}

// NewRouter builds the root HTTP handler with production dependencies.
func NewRouter(store *db.Store, cfg config.Config, logger *slog.Logger) http.Handler {
	return NewRouterWithDeps(store, cfg, logger, nil, nil)
}

// NewRouterWithDeps allows injecting GenieACS and OLT read-only bridges (used by tests).
func NewRouterWithDeps(store *db.Store, cfg config.Config, logger *slog.Logger, genieBridge genieacs.Bridge, oltReader olt.ReadOnlyReader) http.Handler {
	egressCfg := cfg.EgressConfig()
	if genieBridge == nil {
		client := genieacs.NewClient()
		client.Egress = &egressCfg
		genieBridge = client
	}
	if oltReader == nil {
		reader := olt.NewFiberDoctorReader()
		reader.Egress = &egressCfg
		oltReader = reader
	}
	// Config.Load normally supplies the parsed keyring. Callers that only
	// filled the raw SecretKeys value (tests) get it parsed here; a parse
	// failure leaves the keyring nil so secret operations fail closed.
	keyring := cfg.Keyring
	if keyring == nil && cfg.SecretKeys != "" {
		if parsed, err := secret.ParseKeyring(cfg.SecretKeys); err == nil {
			keyring = parsed
		} else if logger != nil {
			logger.Error("VALRETA_SECRET_KEYS tidak sah; operasi rahasia ditolak")
		}
	}
	s := &Server{
		store:          store,
		cfg:            cfg,
		logger:         logger,
		genie:          genieBridge,
		oltReader:      oltReader,
		keyring:        keyring,
		rebootLast:     make(map[string]time.Time),
		rebootCooldown: 60 * time.Second,
	}

	mux := http.NewServeMux()
	for _, rt := range routeTable {
		handler := rt.handler(s)
		if rt.public {
			mux.HandleFunc(rt.method+" "+rt.pattern, handler)
		}
	}
	protected := http.NewServeMux()
	for _, rt := range routeTable {
		if rt.public {
			continue
		}
		protected.HandleFunc(rt.method+" "+rt.pattern, RequireRole(rt.roles, rt.handler(s)))
	}

	mux.Handle("/api/v1/", RequireAuth(cfg.JWTSecret, protected))

	distFS, err := fs.Sub(web.StaticFS, "dist")
	if err == nil {
		fileServer := http.FileServer(http.FS(distFS))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			reqPath := strings.TrimPrefix(r.URL.Path, "/")
			if reqPath == "" {
				reqPath = "index.html"
			}
			if f, openErr := distFS.Open(reqPath); openErr == nil {
				_ = f.Close()
				fileServer.ServeHTTP(w, r)
				return
			}
			// SPA fallback to index.html for client-side routes.
			if raw, readErr := fs.ReadFile(distFS, "index.html"); readErr == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write(raw)
				return
			}
			http.NotFound(w, r)
		})
	}

	return LoggingMiddleware(logger, mux)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	var one int
	if err := s.store.Reader.QueryRowContext(r.Context(), "SELECT 1").Scan(&one); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	var journalMode string
	_ = s.store.Reader.QueryRowContext(r.Context(), "PRAGMA journal_mode;").Scan(&journalMode)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":       "ok",
		"journal_mode": journalMode,
	})
}

type loginReq struct {
	TenantSlug string `json:"tenant_slug"`
	Email      string `json:"email"`
	Password   string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.TenantSlug = strings.TrimSpace(req.TenantSlug)
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	if req.TenantSlug == "" || req.Email == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "tenant_slug, email, and password are required")
		return
	}

	var opID, tenantID, pwHash, role string
	var isActive int
	err := s.store.Reader.QueryRowContext(r.Context(), `
		SELECT o.id, o.tenant_id, o.password_hash, o.role, o.is_active
		FROM operators o
		JOIN tenants t ON t.id = o.tenant_id
		WHERE t.slug = ? AND lower(o.email) = ?
	`, req.TenantSlug, req.Email).Scan(&opID, &tenantID, &pwHash, &role, &isActive)
	if err != nil || isActive != 1 || !auth.CheckPassword(pwHash, req.Password) {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	token, err := auth.SignJWT(s.cfg.JWTSecret, auth.Claims{
		Sub:      opID,
		TenantID: tenantID,
		Role:     role,
	}, 24*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to sign token")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"token":     token,
		"tenant_id": tenantID,
		"role":      role,
	})
}

// --- Plans ---

type planDTO struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	DPPAmount        int64  `json:"dpp_amount"`
	MikrotikProfile  string `json:"mikrotik_profile"`
	IsolirProfile    string `json:"isolir_profile"`
	BillingCycleDays int    `json:"billing_cycle_days"`
	CreatedAt        string `json:"created_at"`
}

type createPlanReq struct {
	Name             string `json:"name"`
	DPPAmount        int64  `json:"dpp_amount"`
	MikrotikProfile  string `json:"mikrotik_profile"`
	IsolirProfile    string `json:"isolir_profile"`
	BillingCycleDays int    `json:"billing_cycle_days"`
}

func (s *Server) handleListPlans(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	rows, err := s.store.Reader.QueryContext(r.Context(), `
		SELECT id, name, dpp_amount, mikrotik_profile, isolir_profile, billing_cycle_days, created_at
		FROM plans WHERE tenant_id = ? ORDER BY created_at DESC
	`, claims.TenantID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query plans failed")
		return
	}
	defer rows.Close()

	out := make([]planDTO, 0)
	for rows.Next() {
		var p planDTO
		if err := rows.Scan(&p.ID, &p.Name, &p.DPPAmount, &p.MikrotikProfile, &p.IsolirProfile, &p.BillingCycleDays, &p.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "scan plan failed")
			return
		}
		out = append(out, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	var req createPlanReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.MikrotikProfile = strings.TrimSpace(req.MikrotikProfile)
	if req.IsolirProfile == "" {
		req.IsolirProfile = "ISOLIR"
	}
	if req.BillingCycleDays <= 0 {
		req.BillingCycleDays = 30
	}
	if req.Name == "" || req.DPPAmount < 0 || req.MikrotikProfile == "" {
		writeError(w, http.StatusBadRequest, "name, dpp_amount (>=0), and mikrotik_profile are required")
		return
	}

	id := auth.NewID("pln")
	now := time.Now().UTC().Format(time.RFC3339)
	err := s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO plans (id, tenant_id, name, dpp_amount, mikrotik_profile, isolir_profile, billing_cycle_days, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, id, claims.TenantID, req.Name, req.DPPAmount, req.MikrotikProfile, req.IsolirProfile, req.BillingCycleDays, now); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, auditEntry(r, "plan.created", "plan", id, map[string]any{"name": req.Name, "dpp_amount": req.DPPAmount}))
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create plan failed")
		return
	}
	writeJSON(w, http.StatusCreated, planDTO{
		ID:               id,
		Name:             req.Name,
		DPPAmount:        req.DPPAmount,
		MikrotikProfile:  req.MikrotikProfile,
		IsolirProfile:    req.IsolirProfile,
		BillingCycleDays: req.BillingCycleDays,
		CreatedAt:        now,
	})
}

// --- Routers ---

type routerDTO struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Host            string `json:"host"`
	APIPort         int    `json:"api_port"`
	Username        string `json:"username"`
	IsActive        bool   `json:"is_active"`
	SecretStatus    string `json:"secret_status"`
	SecretRotatedAt string `json:"secret_rotated_at"`
	EgressStatus    string `json:"egress_status"`
	CreatedAt       string `json:"created_at"`
}

type createRouterReq struct {
	Name      string  `json:"name"`
	Host      string  `json:"host"`
	APIPort   int     `json:"api_port"`
	Username  string  `json:"username"`
	Secret    *string `json:"secret"`
	SecretRef *string `json:"secret_ref"`
}

func (s *Server) handleListRouters(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	rows, err := s.store.Reader.QueryContext(r.Context(), `
		SELECT id, name, host, api_port, username, is_active, created_at
		FROM routers WHERE tenant_id = ? ORDER BY created_at DESC
	`, claims.TenantID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query routers failed")
		return
	}
	out := make([]routerDTO, 0)
	for rows.Next() {
		var rt routerDTO
		var active int
		if err := rows.Scan(&rt.ID, &rt.Name, &rt.Host, &rt.APIPort, &rt.Username, &active, &rt.CreatedAt); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "scan router failed")
			return
		}
		rt.IsActive = active == 1
		out = append(out, rt)
	}
	rows.Close()
	for i := range out {
		bound, _, boundErr := secret.NormalizeHostPort(out[i].Host, out[i].APIPort)
		out[i].SecretStatus, out[i].SecretRotatedAt = s.secretStatusFor(
			r.Context(), claims.TenantID, secret.PurposeRouter, out[i].ID, bound, boundErr, true)
		out[i].EgressStatus = s.egressPolicy(claims.TenantID).ListStatus(out[i].Host,
			egressOptionsMikrotik(s.cfg.MikrotikScheme), s.routerHeldDenied(r.Context(), claims.TenantID, out[i].ID))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleCreateRouter(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	var req createRouterReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if rejectSecretRef(w, req.SecretRef) {
		return
	}
	if req.APIPort == 0 {
		req.APIPort = 8728
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Username = strings.TrimSpace(req.Username)
	if req.Name == "" || req.Username == "" || req.Secret == nil {
		writeError(w, http.StatusBadRequest, "name, host, username, and secret are required")
		return
	}
	if err := secret.ValidateValue(*req.Secret); err != nil {
		writeError(w, http.StatusBadRequest, "secret tidak sah: 1-1024 byte tanpa karakter kontrol")
		return
	}
	bound, hostNorm, err := secret.NormalizeHostPort(req.Host, req.APIPort)
	if err != nil {
		writeError(w, http.StatusBadRequest, "host atau api_port tidak sah")
		return
	}
	if s.keyringFor() == nil {
		writeError(w, http.StatusServiceUnavailable, "secret keyring belum dikonfigurasi di server")
		return
	}

	id := auth.NewID("rtr")
	now := time.Now().UTC().Format(time.RFC3339)
	err = s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO routers (id, tenant_id, name, host, api_port, username, secret_ref, is_active, created_at)
		VALUES (?, ?, ?, ?, ?, ?, '', 1, ?)
	`, id, claims.TenantID, req.Name, hostNorm, req.APIPort, req.Username, now); err != nil {
			return err
		}
		if err := audit.Record(r.Context(), tx, auditEntry(r, "router.created", "router", id, map[string]any{"name": req.Name})); err != nil {
			return err
		}
		_, err := s.putSecretTx(r.Context(), tx, r, "router", secret.PurposeRouter, id, bound, *req.Secret, now)
		return err
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create router failed")
		return
	}
	writeJSON(w, http.StatusCreated, routerDTO{
		ID:           id,
		Name:         req.Name,
		Host:         hostNorm,
		APIPort:      req.APIPort,
		Username:     req.Username,
		IsActive:     true,
		SecretStatus: secret.StatusTerisi,
		CreatedAt:    now,
	})
}

// --- Customers ---

type customerDTO struct {
	ID            string `json:"id"`
	Code          string `json:"code"`
	FullName      string `json:"full_name"`
	PhoneE164     string `json:"phone_e164"`
	PPPoEUsername string `json:"pppoe_username"`
	RouterID      string `json:"router_id"`
	PlanID        string `json:"plan_id"`
	Status        string `json:"status"`
	DueDay        int    `json:"due_day"`
	CreatedAt     string `json:"created_at"`
}

type createCustomerReq struct {
	Code          string `json:"code"`
	FullName      string `json:"full_name"`
	PhoneE164     string `json:"phone_e164"`
	PPPoEUsername string `json:"pppoe_username"`
	RouterID      string `json:"router_id"`
	PlanID        string `json:"plan_id"`
	DueDay        int    `json:"due_day"`
}

func (s *Server) handleListCustomers(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	limit := parseIntQuery(r, "limit", 50, 1, 200)
	offset := parseIntQuery(r, "offset", 0, 0, 1000000)

	rows, err := s.store.Reader.QueryContext(r.Context(), `
		SELECT id, code, full_name, phone_e164, pppoe_username, router_id, plan_id, status, due_day, created_at
		FROM customers
		WHERE tenant_id = ?
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?
	`, claims.TenantID, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query customers failed")
		return
	}
	defer rows.Close()

	out := make([]customerDTO, 0)
	for rows.Next() {
		var c customerDTO
		if err := rows.Scan(&c.ID, &c.Code, &c.FullName, &c.PhoneE164, &c.PPPoEUsername, &c.RouterID, &c.PlanID, &c.Status, &c.DueDay, &c.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "scan customer failed")
			return
		}
		out = append(out, c)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  out,
		"limit":  limit,
		"offset": offset,
	})
}

func (s *Server) handleCreateCustomer(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	var req createCustomerReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.DueDay == 0 {
		req.DueDay = 1
	}
	if req.Code == "" || req.FullName == "" || req.PhoneE164 == "" || req.PPPoEUsername == "" || req.RouterID == "" || req.PlanID == "" || req.DueDay < 1 || req.DueDay > 28 {
		writeError(w, http.StatusBadRequest, "missing required fields or invalid due_day (1..28)")
		return
	}

	// Enforce cross-tenant FK isolation: router_id and plan_id MUST belong to claims.TenantID.
	var okCheck int
	err := s.store.Reader.QueryRowContext(r.Context(), `
		SELECT 1 FROM routers r, plans p
		WHERE r.id = ? AND r.tenant_id = ? AND p.id = ? AND p.tenant_id = ?
	`, req.RouterID, claims.TenantID, req.PlanID, claims.TenantID).Scan(&okCheck)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusForbidden, "router_id or plan_id does not belong to tenant")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "verify tenant references failed")
		return
	}

	id := auth.NewID("cst")
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.store.ExecWrite(r.Context(), `
		INSERT INTO customers (id, tenant_id, code, full_name, phone_e164, pppoe_username, router_id, plan_id, status, due_day, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'ACTIVE', ?, ?, ?)
	`, id, claims.TenantID, req.Code, req.FullName, req.PhoneE164, req.PPPoEUsername, req.RouterID, req.PlanID, req.DueDay, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			writeError(w, http.StatusConflict, "customer code or pppoe_username already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "create customer failed")
		return
	}

	s.logger.Info("customer created", "tenant_id", claims.TenantID, "customer_id", id, "phone", MaskPhone(req.PhoneE164))
	writeJSON(w, http.StatusCreated, customerDTO{
		ID:            id,
		Code:          req.Code,
		FullName:      req.FullName,
		PhoneE164:     req.PhoneE164,
		PPPoEUsername: req.PPPoEUsername,
		RouterID:      req.RouterID,
		PlanID:        req.PlanID,
		Status:        "ACTIVE",
		DueDay:        req.DueDay,
		CreatedAt:     now,
	})
}

func parseIntQuery(r *http.Request, key string, def, minVal, maxVal int) int {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
