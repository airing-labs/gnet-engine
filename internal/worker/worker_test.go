package worker

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/airing-labs/valreta/internal/db"
	"github.com/airing-labs/valreta/internal/egress"
	"github.com/airing-labs/valreta/internal/mikrotik"
	"github.com/airing-labs/valreta/internal/secret"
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
	_, _ = store.ExecWrite(ctx, `INSERT INTO routers (id, tenant_id, name, host, api_port, username, secret_ref, created_at) VALUES ('r1','t1','CCR','192.0.2.1',8728,'api','',?)`, now)
	keyRaw := make([]byte, 32)
	_, _ = rand.Read(keyRaw)
	keyring, err := secret.ParseKeyring(base64.StdEncoding.EncodeToString(keyRaw))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, _, err := secret.PutTx(ctx, tx, keyring, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728", "super-secret", now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_, _ = store.ExecWrite(ctx, `INSERT INTO plans (id, tenant_id, name, dpp_amount, mikrotik_profile, isolir_profile, created_at) VALUES ('p1','t1','20M',150000,'20M','ISOLIR',?)`, now)
	_, _ = store.ExecWrite(ctx, `INSERT INTO customers (id, tenant_id, code, full_name, phone_e164, pppoe_username, router_id, plan_id, status, due_day, created_at, updated_at) VALUES ('c1','t1','C1','Budi','628123456789','budi@ring','r1','p1','ISOLATED',10,?,?)`, now, now)

	_, _ = store.ExecWrite(ctx, `INSERT INTO provisioning_jobs (id, tenant_id, customer_id, router_id, action, status, next_run_at, created_at, updated_at) VALUES ('j1','t1','c1','r1','ISOLATE','PENDING',?,?,?)`, now, now, now)
	_, _ = store.ExecWrite(ctx, `INSERT INTO notification_jobs (id, tenant_id, customer_id, channel, template_key, payload_json, status, next_run_at, created_at) VALUES ('n1','t1','c1','whatsapp','ISOLATION_NOTICE','{"customer_name":"Budi","phone_e164":"628123456789"}','PENDING',?,?)`, now, now)

	prov := &fakeProvisioner{}
	notif := &fakeNotifier{}
	runner := NewRunnerWithKeyring(store, prov, notif, slog.New(slog.NewJSONHandler(io.Discard, nil)), keyring)
	runner.Egress = egress.Config{LocalAddrs: []netip.Addr{}, TestAllow: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}}
	runner.MaxAttempts = 1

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
	_, _ = store.ExecWrite(ctx, `UPDATE customers SET status='ACTIVE' WHERE id='c1'`)
	_, _ = store.ExecWrite(ctx, `INSERT INTO provisioning_jobs (id, tenant_id, customer_id, router_id, action, status, next_run_at, created_at, updated_at) VALUES ('j2','t1','c1','r1','UNISOLATE','PENDING',?,?,?)`, now, now, now)
	prov.err = errors.New("dial failed with super-secret")
	runner.ProcessProvisioningOnce(ctx)

	var j2Status, j2Err string
	_ = store.Reader.QueryRow(`SELECT status, last_error FROM provisioning_jobs WHERE id='j2'`).Scan(&j2Status, &j2Err)
	if j2Status != "FAILED" || j2Err == "" || j2Err != "dial failed with [REDACTED]" {
		t.Fatalf("expected FAILED with redacted secret, got status=%s err=%q", j2Status, j2Err)
	}
}
