package worker

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/airing-labs/gnet-engine/internal/db"
	"github.com/airing-labs/gnet-engine/internal/mikrotik"
	"github.com/airing-labs/gnet-engine/internal/notify"
)

// Runner executes background provisioning and notification outbox loops.
type Runner struct {
	Store          *db.Store
	Provisioner    mikrotik.Provisioner
	Notifier       notify.Sender
	Logger         *slog.Logger
	Interval       time.Duration
	MaxAttempts    int
	SecretResolver func(ref string) string
}

// NewRunner creates an outbox worker Runner with safe defaults.
func NewRunner(store *db.Store, prov mikrotik.Provisioner, notifier notify.Sender, logger *slog.Logger) *Runner {
	return &Runner{
		Store:          store,
		Provisioner:    prov,
		Notifier:       notifier,
		Logger:         logger,
		Interval:       5 * time.Second,
		MaxAttempts:    5,
		SecretResolver: os.Getenv,
	}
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
	ID            string
	Action        string
	Attempts      int
	PPPoEUser     string
	NormalProfile string
	IsolirProfile string
	RouterID      string
	Host          string
	APIPort       int
	Username      string
	SecretRef     string
}

// ProcessProvisioningOnce executes up to 10 due PENDING provisioning jobs.
func (r *Runner) ProcessProvisioningOnce(ctx context.Context) int {
	if r.Provisioner == nil {
		return 0
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	rows, err := r.Store.Reader.QueryContext(ctx, `
		SELECT j.id, j.action, j.attempts, c.pppoe_username, p.mikrotik_profile, p.isolir_profile,
		       rt.id, rt.host, rt.api_port, rt.username, rt.secret_ref
		FROM provisioning_jobs j
		JOIN customers c ON c.id = j.customer_id
		JOIN plans p ON p.id = c.plan_id
		JOIN routers rt ON rt.id = j.router_id
		WHERE j.status = 'PENDING' AND j.next_run_at <= ?
		ORDER BY j.created_at ASC
		LIMIT 10
	`, nowStr)
	if err != nil {
		r.Logger.Error("query provisioning jobs failed", "err", err)
		return 0
	}
	defer rows.Close()

	var jobs []provJobRow
	for rows.Next() {
		var j provJobRow
		if err := rows.Scan(&j.ID, &j.Action, &j.Attempts, &j.PPPoEUser, &j.NormalProfile, &j.IsolirProfile,
			&j.RouterID, &j.Host, &j.APIPort, &j.Username, &j.SecretRef); err != nil {
			continue
		}
		jobs = append(jobs, j)
	}
	rows.Close()

	processed := 0
	for _, j := range jobs {
		secret := ""
		if r.SecretResolver != nil {
			secret = r.SecretResolver(j.SecretRef)
		}
		target := mikrotik.RouterTarget{
			ID:       j.RouterID,
			Host:     j.Host,
			APIPort:  j.APIPort,
			Username: j.Username,
			Password: secret,
		}

		var execErr error
		if j.Action == "ISOLATE" {
			execErr = r.Provisioner.Isolate(ctx, target, j.PPPoEUser, j.IsolirProfile)
		} else {
			execErr = r.Provisioner.Unisolate(ctx, target, j.PPPoEUser, j.NormalProfile)
		}

		now := time.Now().UTC()
		if execErr == nil {
			_, _ = r.Store.ExecWrite(ctx, `
				UPDATE provisioning_jobs SET status = 'DONE', last_error = '', updated_at = ? WHERE id = ?
			`, now.Format(time.RFC3339), j.ID)
		} else {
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
			`, status, nextAttempt, sanitizeErr(execErr, secret), now.Add(backoff).Format(time.RFC3339), now.Format(time.RFC3339), j.ID)
		}
		processed++
	}
	return processed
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
		r.Logger.Error("query notification jobs failed", "err", err)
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

func sanitizeErr(err error, secret string) string {
	msg := err.Error()
	if secret != "" {
		msg = strings.ReplaceAll(msg, secret, "[REDACTED]")
	}
	if len(msg) > 240 {
		return msg[:240]
	}
	return msg
}
