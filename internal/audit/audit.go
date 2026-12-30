// Package audit records append-only audit entries. Entries are written in
// the same transaction as the change they describe.
package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/airing-labs/valreta/internal/auth"
)

// Entry is one audit record. Detail is filtered by an allowlist per action.
type Entry struct {
	TenantID   string
	ActorID    string
	ActorRole  string
	Action     string
	EntityType string
	EntityID   string
	Detail     map[string]any
}

var allowedDetail = map[string][]string{
	"router.created":       {"name"},
	"olt.created":          {"name", "vendor"},
	"acs_endpoint.created": {"name"},
	"plan.created":         {"name", "dpp_amount"},
	"kml_route.uploaded":   {"name"},
	"credit_note.created":  {"invoice_id", "amount"},
	"cpe.reboot.requested": {"customer_id"},
	"cpe.reboot.succeeded": {"customer_id"},
	"cpe.reboot.failed":    {"customer_id"},
	// Secret audit detail is allowlisted to non-sensitive metadata only:
	// never the value, ciphertext, or nonce.
	"secret.created":     {"purpose", "target_id", "key_id"},
	"secret.rotated":     {"purpose", "target_id", "key_id"},
	"secret.reencrypted": {"purpose", "target_id", "key_id"},
	"secret.forgotten":   {"purpose", "target_id", "key_id"},
}

// Record inserts one audit row inside tx. It never commits on its own.
func Record(ctx context.Context, tx *sql.Tx, e Entry) error {
	detail := map[string]any{}
	for _, k := range allowedDetail[e.Action] {
		if v, ok := e.Detail[k]; ok {
			detail[k] = v
		}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("audit detail: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO audit_logs (id, tenant_id, actor_id, actor_role, action, entity_type, entity_id, detail_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		auth.NewID("aud"), e.TenantID, e.ActorID, e.ActorRole, e.Action, e.EntityType, e.EntityID, string(raw),
		time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("audit record %s: %w", e.Action, err)
	}
	return nil
}
