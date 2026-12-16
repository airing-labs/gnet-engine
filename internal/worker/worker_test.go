package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/airing-labs/gnet-engine/internal/db"
	"github.com/airing-labs/gnet-engine/internal/mikrotik"
)

type fakeProvisioner struct {
	err    error
	called []string
}

func (f *fakeProvisioner) Isolate(_ context.Context, target mikrotik.RouterTarget, pppoeUser, isolirProfile string) error {
	f.called = append(f.called, "ISOLATE:"+pppoeUser+":"+isolirProfile+":"+target.Password)
	return f.err
}

func (f *fakeProvisioner) Unisolate(_ context.Context, target mikrotik.RouterTarget, pppoeUser, normalProfile string) error {
	f.called = append(f.called, "UNISOLATE:"+pppoeUser+":"+normalProfile+":"+target.Password)
	return f.err
}

type fakeNotifier struct {
	err    error
	sentTo []string
}

func (f *fakeNotifier) Send(_ context.Context, phoneE164, _ string) error {
	f.sentTo = append(f.sentTo, phoneE164)
	return f.err
}

func TestWorkerOutboxSuccessAndRetryFailure(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "worker.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	now := time.Now().UTC().Add(-1 * time.Minute).Format(time.RFC3339)
	_, _ = store.ExecWrite(ctx, `INSERT INTO tenants (id, name, slug, created_at) VALUES ('t1','Ring','ring',?)`, now)
	_, _ = store.ExecWrite(ctx, `INSERT INTO routers (id, tenant_id, name, host, api_port, username, secret_ref, created_at) VALUES ('r1','t1','CCR','192.0.2.1',8728,'api','RTR_PASS',?)`, now)
	_, _ = store.ExecWrite(ctx, `INSERT INTO plans (id, tenant_id, name, dpp_amount, mikrotik_profile, isolir_profile, created_at) VALUES ('p1','t1','20M',150000,'20M','ISOLIR',?)`, now)
	_, _ = store.ExecWrite(ctx, `INSERT INTO customers (id, tenant_id, code, full_name, phone_e164, pppoe_username, router_id, plan_id, status, due_day, created_at, updated_at) VALUES ('c1','t1','C1','Budi','628123456789','budi@ring','r1','p1','ACTIVE',10,?,?)`, now, now)

	_, _ = store.ExecWrite(ctx, `INSERT INTO provisioning_jobs (id, tenant_id, customer_id, router_id, action, status, next_run_at, created_at, updated_at) VALUES ('j1','t1','c1','r1','ISOLATE','PENDING',?,?,?)`, now, now, now)
	_, _ = store.ExecWrite(ctx, `INSERT INTO notification_jobs (id, tenant_id, customer_id, channel, template_key, payload_json, status, next_run_at, created_at) VALUES ('n1','t1','c1','whatsapp','ISOLATION_NOTICE','{"customer_name":"Budi","phone_e164":"628123456789"}','PENDING',?,?)`, now, now)

	prov := &fakeProvisioner{}
	notif := &fakeNotifier{}
	runner := NewRunner(store, prov, notif, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	runner.MaxAttempts = 1
	runner.SecretResolver = func(ref string) string {
		if ref == "RTR_PASS" {
			return "super-secret"
		}
		return ""
	}

	if n := runner.ProcessProvisioningOnce(ctx); n != 1 {
		t.Fatalf("expected 1 provisioning job processed, got %d", n)
	}
	if n := runner.ProcessNotificationsOnce(ctx); n != 1 {
		t.Fatalf("expected 1 notification job processed, got %d", n)
	}

	var pStatus, nStatus string
	_ = store.Reader.QueryRow(`SELECT status FROM provisioning_jobs WHERE id='j1'`).Scan(&pStatus)
	_ = store.Reader.QueryRow(`SELECT status FROM notification_jobs WHERE id='n1'`).Scan(&nStatus)
	if pStatus != "DONE" || nStatus != "SENT" {
		t.Fatalf("unexpected statuses: prov=%s notif=%s", pStatus, nStatus)
	}

	// Test secret redaction on failure reaching MaxAttempts.
	_, _ = store.ExecWrite(ctx, `INSERT INTO provisioning_jobs (id, tenant_id, customer_id, router_id, action, status, next_run_at, created_at, updated_at) VALUES ('j2','t1','c1','r1','UNISOLATE','PENDING',?,?,?)`, now, now, now)
	prov.err = errors.New("dial failed with super-secret")
	runner.ProcessProvisioningOnce(ctx)

	var j2Status, j2Err string
	_ = store.Reader.QueryRow(`SELECT status, last_error FROM provisioning_jobs WHERE id='j2'`).Scan(&j2Status, &j2Err)
	if j2Status != "FAILED" || j2Err == "" || j2Err != "dial failed with [REDACTED]" {
		t.Fatalf("expected FAILED with redacted secret, got status=%s err=%q", j2Status, j2Err)
	}
}
