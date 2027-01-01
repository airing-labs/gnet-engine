package worker

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/airing-labs/valreta/internal/db"
	"github.com/airing-labs/valreta/internal/egress"
	"github.com/airing-labs/valreta/internal/secret"
)

type workerFixture struct {
	store   *db.Store
	keyring *secret.Keyring
	prov    *fakeProvisioner
	runner  *Runner
	logBuf  *bytes.Buffer
	now     string
}

func newWorkerFixture(t *testing.T) *workerFixture {
	t.Helper()
	store, err := db.Open(filepath.Join(t.TempDir(), "worker-v02.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	keyRaw := make([]byte, 32)
	_, _ = rand.Read(keyRaw)
	kr, err := secret.ParseKeyring(base64.StdEncoding.EncodeToString(keyRaw))
	if err != nil {
		t.Fatal(err)
	}
	prov := &fakeProvisioner{}
	buf := &bytes.Buffer{}
	runner := NewRunnerWithKeyring(store, prov, &fakeNotifier{},
		slog.New(slog.NewJSONHandler(buf, nil)), kr)
	runner.Egress = egress.Config{LocalAddrs: []netip.Addr{}, TestAllow: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}}
	return &workerFixture{store: store, keyring: kr, prov: prov, runner: runner, logBuf: buf,
		now: time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)}
}

// seedTenantRouterCustomer creates tenant+router+plan+customer+job.
// secretValue "" means legacy device without a stored secret.
func (f *workerFixture) seed(t *testing.T, tenant, router, customer, job, action, custStatus, secretValue string, routerActive int) {
	t.Helper()
	ctx := context.Background()
	now := f.now
	exec := func(q string, args ...any) {
		if _, err := f.store.ExecWrite(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT OR IGNORE INTO tenants (id,name,slug,created_at) VALUES (?,?,?,?)`, tenant, tenant, tenant, now)
	exec(`INSERT INTO routers (id,tenant_id,name,host,api_port,username,secret_ref,is_active,created_at) VALUES (?,?,?,'192.0.2.1',8728,'api','OLD_REF',?,?)`,
		router, tenant, router, routerActive, now)
	exec(`INSERT OR IGNORE INTO plans (id,tenant_id,name,dpp_amount,mikrotik_profile,isolir_profile,created_at) VALUES (?,?,?,1000,'10M','ISOLIR',?)`,
		"p-"+tenant, tenant, "P", now)
	exec(`INSERT INTO customers (id,tenant_id,code,full_name,phone_e164,pppoe_username,router_id,plan_id,status,due_day,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,10,?,?)`,
		customer, tenant, customer, "Cust", "628120000000", customer+"@example.net", router, "p-"+tenant, custStatus, now, now)
	if secretValue != "" {
		if err := f.store.WithWriteTx(ctx, func(tx *sql.Tx) error {
			_, _, err := secret.PutTx(ctx, tx, f.keyring, tenant, secret.PurposeRouter, router, "192.0.2.1:8728", secretValue, now)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO provisioning_jobs (id,tenant_id,customer_id,router_id,action,status,next_run_at,created_at,updated_at)
		VALUES (?,?,?,?,?,'PENDING',?,?,?)`, job, tenant, customer, router, action, now, now, now)
}

func (f *workerFixture) jobState(t *testing.T, job string) (status string, attempts int, lastErr, nextRun string) {
	t.Helper()
	if err := f.store.Reader.QueryRow(`SELECT status,attempts,last_error,next_run_at FROM provisioning_jobs WHERE id=?`, job).
		Scan(&status, &attempts, &lastErr, &nextRun); err != nil {
		t.Fatal(err)
	}
	return
}

// Tes 9/10/19 (pekerja): legacy/no-secret and inactive held, then runs after fill.
func TestV02WorkerHeldLegacyAndInactive(t *testing.T) {
	f := newWorkerFixture(t)
	f.seed(t, "t1", "r1", "c1", "j1", "ISOLATE", "ISOLATED", "", 1)
	if n := f.runner.ProcessProvisioningOnce(context.Background()); n != 0 || len(f.prov.called) != 0 {
		t.Fatalf("pekerjaan tanpa rahasia harus ditahan, n=%d called=%v", n, f.prov.called)
	}
	status, attempts, _, nextRun := f.jobState(t, "j1")
	if status != "PENDING" || attempts != 0 || nextRun != f.now {
		t.Fatalf("tertahan berubah: status=%s attempts=%d next=%s", status, attempts, nextRun)
	}
	// Fill the secret: the same job now runs with the stored value, never OLD_REF.
	ctx := context.Background()
	if err := f.store.WithWriteTx(ctx, func(tx *sql.Tx) error {
		_, _, err := secret.PutTx(ctx, tx, f.keyring, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728", "stored-pass", f.now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n := f.runner.ProcessProvisioningOnce(ctx); n != 1 || len(f.prov.called) != 1 ||
		!strings.Contains(f.prov.called[0], "stored-pass") || strings.Contains(f.prov.called[0], "OLD_REF") {
		t.Fatalf("sesudah diisi harus jalan: n=%d called=%v", n, f.prov.called)
	}
	// Inactive router held even with a secret.
	f.seed(t, "t1", "r2", "c2", "j2", "ISOLATE", "ISOLATED", "pass-2", 0)
	if n := f.runner.ProcessProvisioningOnce(ctx); n != 0 {
		t.Fatalf("router tidak aktif harus ditahan, n=%d", n)
	}
	if status, attempts, _, _ := f.jobState(t, "j2"); status != "PENDING" || attempts != 0 {
		t.Fatalf("j2 status=%s attempts=%d", status, attempts)
	}
}

// Tes 15: ten held jobs of tenant A do not block tenant B.
func TestV02WorkerHeldDoesNotBlockOtherTenant(t *testing.T) {
	f := newWorkerFixture(t)
	for i := 0; i < 10; i++ {
		sfx := string(rune('a' + i))
		f.seed(t, "ta", "ra"+sfx, "ca"+sfx, "ja"+sfx, "ISOLATE", "ISOLATED", "", 1)
	}
	f.seed(t, "tb", "rb", "cb", "jb", "ISOLATE", "ISOLATED", "pass-b", 1)
	if n := f.runner.ProcessProvisioningOnce(context.Background()); n != 1 {
		t.Fatalf("pekerjaan B harus jalan, n=%d called=%v", n, f.prov.called)
	}
	if status, _, _, _ := f.jobState(t, "jb"); status != "DONE" {
		t.Fatalf("jb status=%s want DONE", status)
	}
	var pending int
	_ = f.store.Reader.QueryRow(`SELECT COUNT(*) FROM provisioning_jobs WHERE tenant_id='ta' AND status='PENDING' AND attempts=0`).Scan(&pending)
	if pending != 10 {
		t.Fatalf("tertahan A pending=%d want 10", pending)
	}
}

// Tes 16: stale isolate/unisolate marked DONE without connection.
func TestV02WorkerStaleJobsDone(t *testing.T) {
	f := newWorkerFixture(t)
	f.seed(t, "t1", "r1", "c1", "j1", "ISOLATE", "ACTIVE", "pass-1", 1)
	f.seed(t, "t1", "r2", "c2", "j2", "UNISOLATE", "ISOLATED", "", 1)
	_ = f.runner.ProcessProvisioningOnce(context.Background())
	if len(f.prov.called) != 0 {
		t.Fatalf("pekerjaan usang tidak boleh membuka koneksi: %v", f.prov.called)
	}
	for _, job := range []string{"j1", "j2"} {
		if status, attempts, lastErr, _ := f.jobState(t, job); status != "DONE" || attempts != 0 || lastErr == "" {
			t.Fatalf("%s status=%s attempts=%d lastErr=%q want DONE/0/alasan", job, status, attempts, lastErr)
		}
	}
}

// Tes 8/11 (pekerja): decrypt failure held + log not audit; stored error
// redacts plain/base64/URL-encoded secret forms.
func TestV02WorkerDecryptFailHeldAndRedaction(t *testing.T) {
	f := newWorkerFixture(t)
	f.seed(t, "t1", "r1", "c1", "j1", "ISOLATE", "ISOLATED", "pass-1", 1)
	ctx := context.Background()
	if _, err := f.store.ExecWrite(ctx, `UPDATE tenant_secrets SET ciphertext=x'00112233' WHERE target_id='r1'`); err != nil {
		t.Fatal(err)
	}
	var auditBefore int
	_ = f.store.Reader.QueryRow(`SELECT COUNT(*) FROM audit_logs`).Scan(&auditBefore)
	if n := f.runner.ProcessProvisioningOnce(ctx); n != 0 || len(f.prov.called) != 0 {
		t.Fatalf("dekripsi gagal harus ditahan tanpa koneksi, n=%d called=%v", n, f.prov.called)
	}
	status, attempts, _, nextRun := f.jobState(t, "j1")
	next, perr := time.Parse(time.RFC3339, nextRun)
	if status != "PENDING" || attempts != 0 || perr != nil ||
		next.Before(time.Now().UTC().Add(4*time.Minute)) || next.After(time.Now().UTC().Add(6*time.Minute)) {
		t.Fatalf("j1 status=%s attempts=%d next=%s want PENDING/0/+5m", status, attempts, nextRun)
	}
	if !strings.Contains(f.logBuf.String(), "secret.decrypt_failed") || strings.Contains(f.logBuf.String(), "pass-1") {
		t.Fatalf("log decrypt_failed salah: %s", f.logBuf.String())
	}
	var auditAfter int
	_ = f.store.Reader.QueryRow(`SELECT COUNT(*) FROM audit_logs`).Scan(&auditAfter)
	if auditAfter != auditBefore {
		t.Fatalf("decrypt_failed tidak boleh masuk audit: %d -> %d", auditBefore, auditAfter)
	}

	// Redaction of stored last_error in all encoded forms.
	value := "p@ss word/+="
	f2 := newWorkerFixture(t)
	f2.seed(t, "t1", "r1", "c1", "j1", "ISOLATE", "ISOLATED", value, 1)
	f2.runner.MaxAttempts = 1
	f2.prov.err = errors.New("dial plain=" + value +
		" b64=" + base64.StdEncoding.EncodeToString([]byte(value)) +
		" b64url=" + base64.URLEncoding.EncodeToString([]byte(value)) +
		" query=" + url.QueryEscape(value) + " path=" + url.PathEscape(value))
	f2.runner.ProcessProvisioningOnce(context.Background())
	_, _, lastErr, _ := f2.jobState(t, "j1")
	for _, leak := range []string{value, base64.StdEncoding.EncodeToString([]byte(value)),
		base64.URLEncoding.EncodeToString([]byte(value)), url.QueryEscape(value), url.PathEscape(value)} {
		if strings.Contains(lastErr, leak) {
			t.Fatalf("last_error bocor %q: %q", leak, lastErr)
		}
	}
	_ = io.Discard
}

// Tes 15 (dekripsi gagal): sepuluh pekerjaan tenant A yang gagal dibuka
// dimundurkan 5 menit tanpa attempts, lalu pekerjaan tenant B jalan.
func TestV02WorkerDecryptFailDoesNotBlockOtherTenant(t *testing.T) {
	f := newWorkerFixture(t)
	for i := 0; i < 10; i++ {
		sfx := string(rune('a' + i))
		f.seed(t, "ta", "ra"+sfx, "ca"+sfx, "ja"+sfx, "ISOLATE", "ISOLATED", "pass-a", 1)
	}
	f.seed(t, "tb", "rb", "cb", "jb", "ISOLATE", "ISOLATED", "pass-b", 1)
	ctx := context.Background()
	if _, err := f.store.ExecWrite(ctx, `UPDATE tenant_secrets SET ciphertext=x'00112233' WHERE tenant_id='ta'`); err != nil {
		t.Fatal(err)
	}
	_ = f.runner.ProcessProvisioningOnce(ctx)
	_ = f.runner.ProcessProvisioningOnce(ctx)
	if status, attempts, _, _ := f.jobState(t, "jb"); status != "DONE" || attempts != 0 {
		t.Fatalf("jb status=%s attempts=%d want DONE/0", status, attempts)
	}
	var deferred int
	_ = f.store.Reader.QueryRow(`SELECT COUNT(*) FROM provisioning_jobs WHERE tenant_id='ta' AND status='PENDING' AND attempts=0 AND next_run_at > ?`,
		time.Now().UTC().Add(4*time.Minute).Format(time.RFC3339)).Scan(&deferred)
	if deferred != 10 {
		t.Fatalf("pekerjaan A termundur=%d want 10", deferred)
	}
}

// Alamat yang tidak bisa dinormalisasi juga dimundurkan, bukan diambil
// ulang setiap putaran.
func TestV02WorkerBadAddressDeferred(t *testing.T) {
	f := newWorkerFixture(t)
	f.seed(t, "t1", "r1", "c1", "j1", "ISOLATE", "ISOLATED", "pass-1", 1)
	ctx := context.Background()
	for _, q := range []string{
		`UPDATE routers SET host='bad host' WHERE id='r1'`,
		`UPDATE tenant_secrets SET bound_address='bad host:8728' WHERE target_id='r1'`,
	} {
		if _, err := f.store.ExecWrite(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	_ = f.runner.ProcessProvisioningOnce(ctx)
	status, attempts, _, nextRun := f.jobState(t, "j1")
	next, perr := time.Parse(time.RFC3339, nextRun)
	if status != "PENDING" || attempts != 0 || perr != nil || next.Before(time.Now().UTC().Add(4*time.Minute)) {
		t.Fatalf("j1 status=%s attempts=%d next=%s want PENDING/0/+5m", status, attempts, nextRun)
	}
	if len(f.prov.called) != 0 {
		t.Fatalf("tidak boleh koneksi: %v", f.prov.called)
	}
}
