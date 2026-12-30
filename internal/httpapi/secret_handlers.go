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
	"github.com/airing-labs/valreta/internal/secret"
)

// errNeedsSecretHTTP marks a device whose credential is not ready to use:
// not filled yet, bound to a different address, or undecryptable. Callers
// must not open a device connection in this state.
var errNeedsSecretHTTP = errors.New("needs_secret")

const secretRefRejectedMsg = "field secret_ref tidak lagi dipakai; kirim nilai kredensial lewat field secret (sekali tulis)"

// keyringFor returns the parsed keyring from config, parsing the raw
// VALRETA_SECRET_KEYS value when the caller only filled SecretKeys (tests).
// A nil result means secret operations fail closed.
func (s *Server) keyringFor() *secret.Keyring {
	return s.keyring
}

// rejectSecretRef reports whether the request still carries the legacy
// secret_ref field. It must be rejected with 400 naming its replacement.
func rejectSecretRef(w http.ResponseWriter, ref *string) bool {
	if ref == nil {
		return false
	}
	writeError(w, http.StatusBadRequest, secretRefRejectedMsg)
	return true
}

// secretStatusFor computes secret_status/secret_rotated_at for list views
// without ever returning the value. boundErr means the current device
// address cannot be normalized (for example a legacy ACS base_url that
// still carries userinfo), which is always perlu_diisi.
func (s *Server) secretStatusFor(ctx context.Context, tenantID string, purpose secret.Purpose, targetID, bound string, boundErr error, required bool) (string, string) {
	if !required && !errors.Is(boundErr, errNeedsSecretHTTP) {
		return secret.StatusTidakPerlu, ""
	}
	if boundErr != nil || s.keyringFor() == nil {
		return secret.StatusPerluDiisi, ""
	}
	return secret.Status(ctx, s.store.Reader, s.keyringFor(), tenantID, purpose, targetID, bound, required)
}

// resolveSecret returns the decrypted credential for one device, or
// errNeedsSecretHTTP when it is not ready. The value never leaves the
// process except towards the device client that needs it.
func (s *Server) resolveSecret(ctx context.Context, tenantID string, purpose secret.Purpose, targetID, bound string) (string, secret.Row, error) {
	kr := s.keyringFor()
	if kr == nil {
		return "", secret.Row{}, errNeedsSecretHTTP
	}
	value, row, err := secret.Resolve(ctx, s.store.Reader, kr, tenantID, purpose, targetID, bound)
	if err != nil {
		if errors.Is(err, secret.ErrDecryptFailed) && s.logger != nil {
			s.logger.Warn("secret.decrypt_failed",
				"tenant_id", tenantID, "purpose", string(purpose), "target_id", targetID)
		}
		if errors.Is(err, secret.ErrNeedsSecret) || errors.Is(err, secret.ErrDecryptFailed) {
			return "", row, errNeedsSecretHTTP
		}
		return "", row, err
	}
	return value, row, nil
}

// recordSecretAudit writes secret.created/secret.rotated inside tx with the
// allowlisted detail fields only (purpose, target_id, key_id).
func recordSecretAudit(ctx context.Context, tx *sql.Tx, r *http.Request, entityType string, purpose secret.Purpose, targetID string, row secret.Row, rotated bool) error {
	action := "secret.created"
	if rotated {
		action = "secret.rotated"
	}
	return audit.Record(ctx, tx, auditEntry(r, action, entityType, targetID, map[string]any{
		"purpose":   string(purpose),
		"target_id": targetID,
		"key_id":    row.KeyID,
	}))
}

// putSecretTx stores value for a device inside an existing transaction and
// records the matching audit entry in the same transaction.
func (s *Server) putSecretTx(ctx context.Context, tx *sql.Tx, r *http.Request, entityType string, purpose secret.Purpose, targetID, bound, value, now string) (secret.Row, error) {
	claims, _ := auth.ClaimsFromContext(ctx)
	row, rotated, err := secret.PutTx(ctx, tx, s.keyringFor(), claims.TenantID, purpose, targetID, bound, value, now)
	if err != nil {
		return secret.Row{}, err
	}
	if err := recordSecretAudit(ctx, tx, r, entityType, purpose, targetID, row, rotated); err != nil {
		return secret.Row{}, err
	}
	return row, nil
}

type putSecretReq struct {
	Secret    *string `json:"secret"`
	SecretRef *string `json:"secret_ref"`
}

// deviceKind describes one secret-bearing device table for the generic
// PUT .../secret handler.
type deviceKind struct {
	entityType string
	purpose    secret.Purpose
	// lookup returns the bound address for the device and the normalized
	// address value to persist back to the device row in the same
	// transaction (host for router/OLT, cleaned base_url for ACS), so a
	// legacy non-compact IPv6 host cannot leave the secret bound to an
	// address the SQL worker filter never matches. found=false means
	// 404 (including cross-tenant ids).
	lookup func(ctx context.Context, tenantID, id string) (bound, cleanStored string, found bool, err error)
	// persist writes cleanStored to the device row inside tx.
	persist func(ctx context.Context, tx *sql.Tx, tenantID, id, cleanStored string) error
}

func (s *Server) routerKind() deviceKind {
	return deviceKind{
		entityType: "router",
		purpose:    secret.PurposeRouter,
		lookup: func(ctx context.Context, tenantID, id string) (string, string, bool, error) {
			var host string
			var port int
			err := s.store.Reader.QueryRowContext(ctx, `
				SELECT host, api_port FROM routers WHERE id = ? AND tenant_id = ?
			`, id, tenantID).Scan(&host, &port)
			if err == sql.ErrNoRows {
				return "", "", false, nil
			}
			if err != nil {
				return "", "", false, err
			}
			bound, hostNorm, err := secret.NormalizeHostPort(host, port)
			return bound, hostNorm, true, err
		},
		persist: func(ctx context.Context, tx *sql.Tx, tenantID, id, cleanStored string) error {
			_, err := tx.ExecContext(ctx, `UPDATE routers SET host = ? WHERE id = ? AND tenant_id = ?`, cleanStored, id, tenantID)
			return err
		},
	}
}

func (s *Server) oltKind() deviceKind {
	return deviceKind{
		entityType: "olt",
		purpose:    secret.PurposeOLT,
		lookup: func(ctx context.Context, tenantID, id string) (string, string, bool, error) {
			var host string
			var port int
			err := s.store.Reader.QueryRowContext(ctx, `
				SELECT host, port FROM olt_devices WHERE id = ? AND tenant_id = ?
			`, id, tenantID).Scan(&host, &port)
			if err == sql.ErrNoRows {
				return "", "", false, nil
			}
			if err != nil {
				return "", "", false, err
			}
			bound, hostNorm, err := secret.NormalizeHostPort(host, port)
			return bound, hostNorm, true, err
		},
		persist: func(ctx context.Context, tx *sql.Tx, tenantID, id, cleanStored string) error {
			_, err := tx.ExecContext(ctx, `UPDATE olt_devices SET host = ? WHERE id = ? AND tenant_id = ?`, cleanStored, id, tenantID)
			return err
		},
	}
}

func (s *Server) acsKind() deviceKind {
	return deviceKind{
		entityType: "acs_endpoint",
		purpose:    secret.PurposeACS,
		lookup: func(ctx context.Context, tenantID, id string) (string, string, bool, error) {
			var baseURL string
			err := s.store.Reader.QueryRowContext(ctx, `
				SELECT base_url FROM acs_endpoints WHERE id = ? AND tenant_id = ?
			`, id, tenantID).Scan(&baseURL)
			if err == sql.ErrNoRows {
				return "", "", false, nil
			}
			if err != nil {
				return "", "", false, err
			}
			// Filling the secret also cleans legacy userinfo out of the
			// stored base_url and binds the secret to the clean address.
			clean, err := secret.NormalizeBaseURL(secret.MaskBaseURL(baseURL))
			return clean, clean, true, err
		},
		persist: func(ctx context.Context, tx *sql.Tx, tenantID, id, cleanStored string) error {
			_, err := tx.ExecContext(ctx, `UPDATE acs_endpoints SET base_url = ?, auth_required = 1 WHERE id = ? AND tenant_id = ?`, cleanStored, id, tenantID)
			return err
		},
	}
}

// handlePutSecret fills or rotates one device credential. ADMIN-only is
// enforced by the route table before this handler reads the body.
func (s *Server) handlePutSecret(kind deviceKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims, _ := auth.ClaimsFromContext(r.Context())
		id := r.PathValue("id")
		if id == "" {
			writeError(w, http.StatusBadRequest, "missing device id")
			return
		}
		var req putSecretReq
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		if rejectSecretRef(w, req.SecretRef) {
			return
		}
		if req.Secret == nil {
			writeError(w, http.StatusBadRequest, "field secret wajib diisi")
			return
		}
		if err := secret.ValidateValue(*req.Secret); err != nil {
			writeError(w, http.StatusBadRequest, "secret tidak sah: 1-1024 byte tanpa karakter kontrol")
			return
		}
		bound, cleanStored, found, err := kind.lookup(r.Context(), claims.TenantID, id)
		if !found && err == nil {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		if err != nil {
			if found {
				writeError(w, http.StatusBadRequest, "alamat perangkat saat ini tidak sah; perbaiki alamat perangkat lebih dulu")
			} else {
				writeError(w, http.StatusInternalServerError, "lookup device failed")
			}
			return
		}
		if s.keyringFor() == nil {
			writeError(w, http.StatusServiceUnavailable, "secret keyring belum dikonfigurasi di server")
			return
		}
		now := time.Now().UTC().Format(time.RFC3339)
		var row secret.Row
		err = s.store.WithWriteTx(r.Context(), func(tx *sql.Tx) error {
			if cleanStored != "" && kind.persist != nil {
				if err := kind.persist(r.Context(), tx, claims.TenantID, id, cleanStored); err != nil {
					return err
				}
			}
			var err error
			row, err = s.putSecretTx(r.Context(), tx, r, kind.entityType, kind.purpose, id, bound, *req.Secret, now)
			return err
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "store secret failed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id":                id,
			"secret_status":     secret.StatusTerisi,
			"secret_rotated_at": row.RotatedAt,
		})
	}
}

func (s *Server) handlePutRouterSecret(w http.ResponseWriter, r *http.Request) {
	s.handlePutSecret(s.routerKind())(w, r)
}

func (s *Server) handlePutOLTSecret(w http.ResponseWriter, r *http.Request) {
	s.handlePutSecret(s.oltKind())(w, r)
}

func (s *Server) handlePutACSSecret(w http.ResponseWriter, r *http.Request) {
	s.handlePutSecret(s.acsKind())(w, r)
}

// acsBoundAddress returns the normalized bound address for a stored ACS
// base_url. A legacy base_url that still carries userinfo is never ready:
// it must be cleaned by filling the secret first.
func acsBoundAddress(baseURL string) (string, error) {
	if u, err := url.Parse(strings.TrimSpace(baseURL)); err == nil && u.User != nil {
		return "", errNeedsSecretHTTP
	}
	return secret.NormalizeBaseURL(baseURL)
}
