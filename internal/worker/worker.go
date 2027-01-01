package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/airing-labs/valreta/internal/db"
	"github.com/airing-labs/valreta/internal/egress"
	"github.com/airing-labs/valreta/internal/mikrotik"
	"github.com/airing-labs/valreta/internal/notify"
	"github.com/airing-labs/valreta/internal/secret"
)

// Runner executes background provisioning and notification outbox loops.
// Router credentials come only from tenant_secrets via Keyring; a nil
// keyring holds every provisioning job instead of sending an empty or
// environment-resolved password.
type Runner struct {
	Store          *db.Store
	Provisioner    mikrotik.Provisioner
	Notifier       notify.Sender
	Logger         *slog.Logger
	Interval       time.Duration
	MaxAttempts    int
	Keyring        *secret.Keyring
	Egress         egress.Config
	MikrotikScheme string
}

// NewRunnerWithKeyring creates an outbox worker Runner with safe defaults.
func NewRunnerWithKeyring(store *db.Store, prov mikrotik.Provisioner, notifier notify.Sender, logger *slog.Logger, keyring *secret.Keyring) *Runner {
	return &Runner{
		Store:       store,
		Provisioner: prov,
		Notifier:    notifier,
		Logger:      logger,
		Interval:    5 * time.Second,
		MaxAttempts: 5,
		Keyring:     keyring,
	}
}

func (r *Runner) logger() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.Default()
}

// Start runs ticker loops until ctx is canceled.
func (r *Runner) Start(ctx context.Context) {
	interval := r.Interval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.ProcessProvisioningOnce(ctx)
			r.ProcessNotificationsOnce(ctx)
		}
	}
}

type provJobRow struct {
	ID             string
	TenantID       string
	Action         string
	Attempts       int
	CustomerStatus string
	PPPoEUser      string
	NormalProfile  string
	IsolirProfile  string
	RouterID       string
	Host           string
	APIPort        int
	Username       string
}

// stale reports whether the customer status no longer matches the job:
// ISOLATE only runs for ISOLATED, UNISOLATE only for ACTIVE.
func (j provJobRow) stale() bool {
	return (j.Action == "ISOLATE" && j.CustomerStatus != "ISOLATED") ||
		(j.Action == "UNISOLATE" && j.CustomerStatus != "ACTIVE")
}

// ProcessProvisioningOnce executes up to 10 due PENDING provisioning jobs.
// Held jobs are filtered in SQL so they do not consume the fetch quota:
// inactive router, missing secret, or bound_address that no longer matches
// the router address. Stale jobs pass the filter regardless of secret
// readiness and are marked DONE without opening a connection. A decrypt
// failure holds the job PENDING without consuming attempts, defers
// next_run_at by 5 minutes so held jobs cannot starve other tenants,
// opens no connection, and logs secret.decrypt_failed; it is not an
// audit event. The same deferral applies when the router address
// cannot be normalized.
func (r *Runner) ProcessProvisioningOnce(ctx context.Context) int {
	if r.Provisioner == nil {
		return 0
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	// Normalized bound address of the router's current host:port, matching
	// secret.NormalizeHostPort: lowercased, trimmed, no trailing dot,
	// IPv6 bracketed.
	boundExpr := `(CASE
		WHEN substr(trim(rt.host), 1, 1) = '[' AND substr(trim(rt.host), -1) = ']'
			THEN lower(trim(rt.host)) || ':' || rt.api_port
		WHEN instr(trim(rt.host), ':') > 0
			THEN '[' || lower(trim(rt.host)) || ']:' || rt.api_port
		ELSE rtrim(lower(trim(rt.host)), '.') || ':' || rt.api_port
	END)`
	rows, err := r.Store.Reader.QueryContext(ctx, `
		SELECT j.id, j.tenant_id, j.action, j.attempts, c.status, c.pppoe_username,
		       p.mikrotik_profile, p.isolir_profile,
		       rt.id, rt.host, rt.api_port, rt.username
		FROM provisioning_jobs j
		JOIN customers c ON c.id = j.customer_id
		JOIN plans p ON p.id = c.plan_id
		JOIN routers rt ON rt.id = j.router_id
		LEFT JOIN tenant_secrets ts
		       ON ts.tenant_id = j.tenant_id AND ts.purpose = 'router'
		      AND ts.target_id = rt.id AND ts.bound_address = `+boundExpr+`
		WHERE j.status = 'PENDING' AND j.next_run_at <= ?
		  AND (
		    (j.action = 'ISOLATE' AND c.status <> 'ISOLATED')
		    OR (j.action = 'UNISOLATE' AND c.status <> 'ACTIVE')
		    OR (rt.is_active = 1 AND ts.id IS NOT NULL)
		  )
		ORDER BY j.created_at ASC
		LIMIT 10
	`, nowStr)
	if err != nil {
		r.logger().Error("query provisioning jobs failed", "err", err)
		return 0
	}
	defer rows.Close()

	var jobs []provJobRow
	for rows.Next() {
		var j provJobRow
		if err := rows.Scan(&j.ID, &j.TenantID, &j.Action, &j.Attempts, &j.CustomerStatus,
			&j.PPPoEUser, &j.NormalProfile, &j.IsolirProfile,
			&j.RouterID, &j.Host, &j.APIPort, &j.Username); err != nil {
			continue
		}
		jobs = append(jobs, j)
	}
	rows.Close()

	processed := 0
	for _, j := range jobs {
		now := time.Now().UTC()
		if j.stale() {
			_, _ = r.Store.ExecWrite(ctx, `
				UPDATE provisioning_jobs SET status = 'DONE', last_error = ?, updated_at = ? WHERE id = ?
			`, "dilewati: status pelanggan sudah berubah ("+j.CustomerStatus+") untuk aksi "+j.Action,
				now.Format(time.RFC3339), j.ID)
			processed++
			continue
		}

		bound, hostNorm, err := secret.NormalizeHostPort(j.Host, j.APIPort)
		if err != nil {
			// Address cannot be normalized: hold, deferred, no attempts.
			r.logger().Warn("secret.needs_secret", "job_id", j.ID, "tenant_id", j.TenantID, "router_id", j.RouterID)
			r.deferJob(ctx, j.ID, now)
			continue
		}
		// Egress first: a denied address never decrypts the secret.
		scheme := r.MikrotikScheme
		if scheme == "" {
			scheme = "https"
		}
		egressTarget, egressErr := r.Egress.Policy(j.TenantID).Resolve(ctx, hostNorm,
			egress.Options{Plain: scheme == "http", PlainKind: "mikrotik"})
		if egressErr != nil {
			if errors.Is(egressErr, egress.ErrDenied) {
				r.logger().Warn("egress.alamat_ditolak", "job_id", j.ID, "tenant_id", j.TenantID, "router_id", j.RouterID, "host", hostNorm)
				r.deferJobReason(ctx, j.ID, now, "alamat_ditolak")
			} else {
				r.failJob(ctx, j, now, egressErr, "")
			}
			processed++
			continue
		}
		password, _, err := secret.Resolve(ctx, r.Store.Reader, r.Keyring, j.TenantID, secret.PurposeRouter, j.RouterID, bound)
		if err != nil {
			if errors.Is(err, secret.ErrDecryptFailed) || errors.Is(err, secret.ErrKeyMissing) {
				r.logger().Warn("secret.decrypt_failed", "job_id", j.ID, "tenant_id", j.TenantID, "router_id", j.RouterID)
			}
			// Held: stays PENDING, attempts untouched, next_run_at
			// deferred 5 minutes, no connection, never empty password.
			r.deferJob(ctx, j.ID, now)
			continue
		}
		target := mikrotik.RouterTarget{
			ID:       j.RouterID,
			TenantID: j.TenantID,
			Egress:   egressTarget,
			Host:     hostNorm,
			APIPort:  j.APIPort,
			Username: j.Username,
			Password: password,
		}

		var execErr error
		if j.Action == "ISOLATE" {
			execErr = r.Provisioner.Isolate(ctx, target, j.PPPoEUser, j.IsolirProfile)
		} else {
			execErr = r.Provisioner.Unisolate(ctx, target, j.PPPoEUser, j.NormalProfile)
		}

		if execErr == nil {
			_, _ = r.Store.ExecWrite(ctx, `
				UPDATE provisioning_jobs SET status = 'DONE', last_error = '', updated_at = ? WHERE id = ?
			`, now.Format(time.RFC3339), j.ID)
		} else if errors.Is(execErr, egress.ErrDenied) {
			r.deferJobReason(ctx, j.ID, now, "alamat_ditolak")
		} else {
			r.failJob(ctx, j, now, execErr, password)
		}
		processed++
	}
	return processed
}

// deferJob pushes a held job 5 minutes out without consuming attempts,
// so a batch of undecryptable secrets cannot fill the fetch quota and
// starve other tenants' jobs.
func (r *Runner) failJob(ctx context.Context, j provJobRow, now time.Time, execErr error, password string) {
	nextAttempt := j.Attempts + 1
	status := "PENDING"
	if nextAttempt >= r.maxAttempts() {
		status = "FAILED"
	}
	backoff := time.Duration(1<<min(nextAttempt, 5)) * 10 * time.Second
	_, _ = r.Store.ExecWrite(ctx, `
		UPDATE provisioning_jobs
		SET status = ?, attempts = ?, last_error = ?, next_run_at = ?, updated_at = ?
		WHERE id = ?
	`, status, nextAttempt, sanitizeErr(execErr, password), now.Add(backoff).Format(time.RFC3339), now.Format(time.RFC3339), j.ID)
}

func (r *Runner) deferJobReason(ctx context.Context, jobID string, now time.Time, reason string) {
	_, _ = r.Store.ExecWrite(ctx, `
		UPDATE provisioning_jobs SET next_run_at = ?, last_error = ?, updated_at = ?
		WHERE id = ? AND status = 'PENDING'
	`, now.Add(5*time.Minute).Format(time.RFC3339), reason, now.Format(time.RFC3339), jobID)
}

func (r *Runner) deferJob(ctx context.Context, jobID string, now time.Time) {
	_, _ = r.Store.ExecWrite(ctx, `
		UPDATE provisioning_jobs SET next_run_at = ?, updated_at = ?
		WHERE id = ? AND status = 'PENDING'
	`, now.Add(5*time.Minute).Format(time.RFC3339), now.Format(time.RFC3339), jobID)
}

type notifJobRow struct {
	ID          string
	TemplateKey string
	PayloadJSON string
	Attempts    int
}

// ProcessNotificationsOnce dispatches up to 10 due PENDING WhatsApp notification jobs.
func (r *Runner) ProcessNotificationsOnce(ctx context.Context) int {
	if r.Notifier == nil {
		return 0
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	rows, err := r.Store.Reader.QueryContext(ctx, `
		SELECT id, template_key, payload_json, attempts
		FROM notification_jobs
		WHERE status = 'PENDING' AND next_run_at <= ?
		ORDER BY created_at ASC
		LIMIT 10
	`, nowStr)
	if err != nil {
		r.logger().Error("query notification jobs failed", "err", err)
		return 0
	}
	defer rows.Close()

	var jobs []notifJobRow
	for rows.Next() {
		var j notifJobRow
		if err := rows.Scan(&j.ID, &j.TemplateKey, &j.PayloadJSON, &j.Attempts); err != nil {
			continue
		}
		jobs = append(jobs, j)
	}
	rows.Close()

	processed := 0
	for _, j := range jobs {
		phone, msg, renderErr := notify.RenderTemplate(j.TemplateKey, j.PayloadJSON)
		var sendErr error
		if renderErr != nil {
			sendErr = renderErr
		} else {
			sendErr = r.Notifier.Send(ctx, phone, msg)
		}

		now := time.Now().UTC()
		if sendErr == nil {
			_, _ = r.Store.ExecWrite(ctx, `
				UPDATE notification_jobs SET status = 'SENT', last_error = '' WHERE id = ?
			`, j.ID)
		} else {
			nextAttempt := j.Attempts + 1
			status := "PENDING"
			if nextAttempt >= r.maxAttempts() {
				status = "FAILED"
			}
			backoff := time.Duration(1<<min(nextAttempt, 5)) * 10 * time.Second
			_, _ = r.Store.ExecWrite(ctx, `
				UPDATE notification_jobs
				SET status = ?, attempts = ?, last_error = ?, next_run_at = ?
				WHERE id = ?
			`, status, nextAttempt, sanitizeErr(sendErr, ""), now.Add(backoff).Format(time.RFC3339), j.ID)
		}
		processed++
	}
	return processed
}

func (r *Runner) maxAttempts() int {
	if r.MaxAttempts <= 0 {
		return 5
	}
	return r.MaxAttempts
}

// sanitizeErr redacts the secret in plain, base64, and URL-encoded forms
// before an error is stored, then truncates.
func sanitizeErr(err error, secretValue string) string {
	msg := secret.Redact(err.Error(), secretValue)
	if len(msg) > 240 {
		return msg[:240]
	}
	return msg
}
