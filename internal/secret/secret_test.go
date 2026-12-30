package secret_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/airing-labs/valreta/internal/db"
	"github.com/airing-labs/valreta/internal/secret"
)

func randKeyB64(t *testing.T) (string, []byte) {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b), b
}

func mustKeyring(t *testing.T, raw string) *secret.Keyring {
	t.Helper()
	kr, err := secret.ParseKeyring(raw)
	if err != nil {
		t.Fatalf("ParseKeyring: %v", err)
	}
	return kr
}

func openStore(t *testing.T) *db.Store {
	t.Helper()
	store, err := db.Open(filepath.Join(t.TempDir(), "secret.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func seedTenant(t *testing.T, store *db.Store, id string) {
	t.Helper()
	if _, err := store.ExecWrite(context.Background(),
		`INSERT INTO tenants (id, name, slug, created_at) VALUES (?, ?, ?, '2026-01-01T00:00:00Z')`,
		id, id, id); err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, store *db.Store, kr *secret.Keyring, tenant string, purpose secret.Purpose, target, bound, value string) secret.Row {
	t.Helper()
	var row secret.Row
	err := store.WithWriteTx(context.Background(), func(tx *sql.Tx) error {
		var err error
		row, _, err = secret.PutTx(context.Background(), tx, kr, tenant, purpose, target, bound, value, "2026-01-01T00:00:00Z")
		return err
	})
	if err != nil {
		t.Fatalf("PutTx: %v", err)
	}
	return row
}

// Tes 2/6/14 (unit): keyring parsing, fingerprint key_id, wrong key refusal.
func TestV02KeyringParseFingerprintAndWrongKey(t *testing.T) {
	activeB64, activeRaw := randKeyB64(t)
	oldB64, _ := randKeyB64(t)
	kr := mustKeyring(t, activeB64+","+oldB64)
	sum := sha256.Sum256(activeRaw)
	if kr.ActiveID() != hex.EncodeToString(sum[:]) {
		t.Fatalf("key_id bukan sidik jari SHA256: %s", kr.ActiveID())
	}
	for _, bad := range []string{
		"", "bukan-base64!!!", base64.StdEncoding.EncodeToString([]byte("pendek")),
		activeB64 + "," + activeB64, activeB64 + ",", "," + activeB64,
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	} {
		if _, err := secret.ParseKeyring(bad); err == nil {
			t.Fatalf("ParseKeyring(%q) harus gagal", bad)
		}
	}

	store := openStore(t)
	seedTenant(t, store, "t1")
	row := put(t, store, kr, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728", "nilai-rahasia")
	if row.KeyID != kr.ActiveID() {
		t.Fatalf("row key_id=%s want %s", row.KeyID, kr.ActiveID())
	}
	if err := secret.ValidateStoredKeys(context.Background(), store.Reader, kr); err != nil {
		t.Fatalf("ValidateStoredKeys kunci benar: %v", err)
	}
	wrongB64, _ := randKeyB64(t)
	wrong := mustKeyring(t, wrongB64)
	err := secret.ValidateStoredKeys(context.Background(), store.Reader, wrong)
	if err == nil || !strings.Contains(err.Error(), row.KeyID) {
		t.Fatalf("kunci salah harus menolak hidup menyebut key_id, got %v", err)
	}
	if !errors.Is(err, secret.ErrKeyMissing) {
		t.Fatalf("error harus ErrKeyMissing, got %v", err)
	}
	for _, want := range []string{"VALRETA_SECRET_KEYS", "valreta secret forget-key " + row.KeyID} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("pesan galat harus menyebut %q: %v", want, err)
		}
	}
	// Tes 14: kunci benar dipasang kembali, rahasia terbuka tanpa isi ulang.
	if err := secret.ValidateStoredKeys(context.Background(), store.Reader, kr); err != nil {
		t.Fatalf("kunci benar dipasang kembali: %v", err)
	}
	got, _, err := secret.Resolve(context.Background(), store.Reader, kr, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728")
	if err != nil || got != "nilai-rahasia" {
		t.Fatalf("Resolve sesudah kunci kembali=%q err=%v", got, err)
	}
}

// Tes 4: binding, AAD tamper, purpose check, unique.
func TestV02BindingAADAndPurpose(t *testing.T) {
	keyB64, _ := randKeyB64(t)
	kr := mustKeyring(t, keyB64)
	store := openStore(t)
	seedTenant(t, store, "t1")
	seedTenant(t, store, "t2")
	row := put(t, store, kr, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728", "nilai-rahasia")

	got, _, err := secret.Resolve(context.Background(), store.Reader, kr, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728")
	if err != nil || got != "nilai-rahasia" {
		t.Fatalf("Resolve=%q err=%v", got, err)
	}
	// Bound address differs -> needs secret, value not returned.
	if _, _, err := secret.Resolve(context.Background(), store.Reader, kr, "t1", secret.PurposeRouter, "r1", "192.0.2.1:443"); !errors.Is(err, secret.ErrNeedsSecret) {
		t.Fatalf("alamat beda harus ErrNeedsSecret, got %v", err)
	}
	// Other tenant / other purpose / other target cannot resolve.
	for _, tc := range []struct {
		tenant  string
		purpose secret.Purpose
		target  string
	}{
		{"t2", secret.PurposeRouter, "r1"},
		{"t1", secret.PurposeOLT, "r1"},
		{"t1", secret.PurposeRouter, "r2"},
	} {
		if _, _, err := secret.Resolve(context.Background(), store.Reader, kr, tc.tenant, tc.purpose, tc.target, "192.0.2.1:8728"); !errors.Is(err, secret.ErrNeedsSecret) {
			t.Fatalf("Resolve %+v harus ErrNeedsSecret, got %v", tc, err)
		}
	}
	// Invalid purpose rejected in code.
	err = store.WithWriteTx(context.Background(), func(tx *sql.Tx) error {
		_, _, err := secret.PutTx(context.Background(), tx, kr, "t1", secret.Purpose("bogus"), "r9", "192.0.2.9:8728", "x", "2026-01-01T00:00:00Z")
		return err
	})
	if err == nil {
		t.Fatal("purpose tidak sah harus ditolak")
	}
	// Schema unique: second row same (tenant,purpose,target) rejected.
	if _, err := store.ExecWrite(context.Background(),
		`INSERT INTO tenant_secrets (id, tenant_id, purpose, target_id, bound_address, key_id, nonce, ciphertext, created_at)
		 VALUES ('sec_dup','t1','router','r1','192.0.2.1:8728',?,x'00',x'00','2026-01-01T00:00:00Z')`, row.KeyID); err == nil {
		t.Fatal("UNIQUE(tenant,purpose,target) harus menolak baris kedua")
	}
	// AAD: moving ciphertext to another row identity fails decryption.
	binding := secret.Binding{ID: row.ID, TenantID: "t1", Purpose: secret.PurposeRouter, TargetID: "r1", BoundAddress: "192.0.2.1:8728", KeyID: row.KeyID}
	if _, err := kr.Decrypt(binding, row.Nonce, row.Ciphertext); err != nil {
		t.Fatalf("Decrypt binding benar: %v", err)
	}
	for _, mutate := range []func(*secret.Binding){
		func(b *secret.Binding) { b.ID = "sec_lain" },
		func(b *secret.Binding) { b.TenantID = "t2" },
		func(b *secret.Binding) { b.Purpose = secret.PurposeOLT },
		func(b *secret.Binding) { b.TargetID = "r2" },
		func(b *secret.Binding) { b.BoundAddress = "192.0.2.2:8728" },
	} {
		b2 := binding
		mutate(&b2)
		if _, err := kr.Decrypt(b2, row.Nonce, row.Ciphertext); !errors.Is(err, secret.ErrDecryptFailed) {
			t.Fatalf("AAD berubah harus gagal dekripsi, got %v", err)
		}
	}
	// Corrupt ciphertext in DB -> ErrDecryptFailed, status perlu_diisi.
	if _, err := store.ExecWrite(context.Background(),
		`UPDATE tenant_secrets SET ciphertext = x'00112233' WHERE id = ?`, row.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := secret.Resolve(context.Background(), store.Reader, kr, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728"); !errors.Is(err, secret.ErrDecryptFailed) {
		t.Fatalf("ciphertext rusak harus ErrDecryptFailed, got %v", err)
	}
	status, _ := secret.Status(context.Background(), store.Reader, kr, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728", true)
	if status != secret.StatusPerluDiisi {
		t.Fatalf("status ciphertext rusak=%q want perlu_diisi", status)
	}
}

// Tes 7/17: rotation, reencrypt skips active, concurrent reencrypt, audit system.
func TestV02ReencryptConcurrentAndRotation(t *testing.T) {
	oldB64, _ := randKeyB64(t)
	newB64, _ := randKeyB64(t)
	oldKR := mustKeyring(t, oldB64)
	bothKR := mustKeyring(t, newB64+","+oldB64)
	store := openStore(t)
	seedTenant(t, store, "t1")
	seedTenant(t, store, "t2")
	for i := 0; i < 3; i++ {
		put(t, store, oldKR, "t1", secret.PurposeRouter, "r"+string(rune('1'+i)), "192.0.2.1:8728", "nilai-t1")
		put(t, store, oldKR, "t2", secret.PurposeOLT, "o"+string(rune('1'+i)), "192.0.2.2:23", "nilai-t2")
	}
	// One row already on active key must be skipped.
	put(t, store, bothKR, "t1", secret.PurposeACS, "a1", "http://192.0.2.3:7557", "nilai-acs")

	var wg sync.WaitGroup
	counts := make([]int, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			counts[i], errs[i] = secret.Reencrypt(context.Background(), store, bothKR)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("reencrypt %d: %v", i, err)
		}
	}
	if counts[0]+counts[1] != 6 {
		t.Fatalf("total reencrypt=%d+%d want 6", counts[0], counts[1])
	}
	var notActive, audits int
	_ = store.Reader.QueryRow(`SELECT COUNT(*) FROM tenant_secrets WHERE key_id <> ?`, bothKR.ActiveID()).Scan(&notActive)
	_ = store.Reader.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action='secret.reencrypted' AND actor_id='system'`).Scan(&audits)
	if notActive != 0 || audits != 6 {
		t.Fatalf("notActive=%d audits=%d want 0/6", notActive, audits)
	}
	// Values intact after reencrypt; second run is a no-op.
	got, _, err := secret.Resolve(context.Background(), store.Reader, bothKR, "t2", secret.PurposeOLT, "o1", "192.0.2.2:23")
	if err != nil || got != "nilai-t2" {
		t.Fatalf("Resolve sesudah reencrypt=%q err=%v", got, err)
	}
	if n, err := secret.Reencrypt(context.Background(), store, bothKR); err != nil || n != 0 {
		t.Fatalf("reencrypt kedua n=%d err=%v want 0", n, err)
	}
	// Rotation keeps id/created_at, sets rotated_at, old value gone.
	before := put(t, store, bothKR, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728", "nilai-baru")
	if before.RotatedAt == "" {
		t.Fatal("rotasi harus mengisi rotated_at")
	}
	got, row, err := secret.Resolve(context.Background(), store.Reader, bothKR, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728")
	if err != nil || got != "nilai-baru" || row.ID != before.ID {
		t.Fatalf("Resolve rotasi=%q row=%+v err=%v", got, row, err)
	}
}

// Tes 11/21 (unit): value validation, normalization, redaction variants.
func TestV02ValidateNormalizeRedact(t *testing.T) {
	if err := secret.ValidateValue(""); err == nil {
		t.Fatal("rahasia kosong harus ditolak")
	}
	if err := secret.ValidateValue(strings.Repeat("a", 1025)); err == nil {
		t.Fatal("rahasia >1024 byte harus ditolak")
	}
	if err := secret.ValidateValue(strings.Repeat("a", 1024)); err != nil {
		t.Fatalf("1024 byte harus sah: %v", err)
	}
	for _, bad := range []string{"a\nb", "a\rb", "a\tb", "a\x00b", "a\x7fb"} {
		if err := secret.ValidateValue(bad); err == nil {
			t.Fatalf("karakter kontrol %q harus ditolak", bad)
		}
	}
	if err := secret.ValidateValue("  spasi tepi dipertahankan  "); err != nil {
		t.Fatalf("spasi tepi harus sah (tanpa trim): %v", err)
	}

	bound, host, err := secret.NormalizeHostPort("  EXAMPLE.Net. ", 8728)
	if err != nil || bound != "example.net:8728" || host != "example.net" {
		t.Fatalf("NormalizeHostPort=%q %q err=%v", bound, host, err)
	}
	bound, host, err = secret.NormalizeHostPort("[2001:db8::1]", 23)
	if err != nil || bound != "[2001:db8::1]:23" || host != "2001:db8::1" {
		t.Fatalf("NormalizeHostPort IPv6=%q %q err=%v", bound, host, err)
	}
	for _, bad := range []struct {
		host string
		port int
	}{
		{"http://192.0.2.1", 8728}, {"192.0.2.1/path", 8728}, {"host name", 8728},
		{"", 8728}, {"192.0.2.1", 0}, {"192.0.2.1", 65536}, {"user@192.0.2.1", 8728},
	} {
		if _, _, err := secret.NormalizeHostPort(bad.host, bad.port); err == nil {
			t.Fatalf("host %q port %d harus ditolak", bad.host, bad.port)
		}
	}

	norm, err := secret.NormalizeBaseURL("HTTP://EXAMPLE.Net:80/acs/")
	if err != nil || norm != "http://example.net/acs" {
		t.Fatalf("NormalizeBaseURL=%q err=%v", norm, err)
	}
	for _, bad := range []string{
		"http://user:pass@192.0.2.1:7557", "http://192.0.2.1:7557/?q=1",
		"http://192.0.2.1:7557/#frag", "ftp://192.0.2.1", "192.0.2.1:7557", "",
	} {
		if _, err := secret.NormalizeBaseURL(bad); err == nil {
			t.Fatalf("base_url %q harus ditolak", bad)
		}
	}
	if masked := secret.MaskBaseURL("http://user:pass@192.0.2.1:7557/acs?x=1"); strings.Contains(masked, "user") || strings.Contains(masked, "pass") {
		t.Fatalf("MaskBaseURL bocor: %q", masked)
	}

	value := "p@ss word/+="
	msg := "plain=" + value +
		" b64=" + base64.StdEncoding.EncodeToString([]byte(value)) +
		" b64raw=" + base64.RawStdEncoding.EncodeToString([]byte(value)) +
		" b64url=" + base64.URLEncoding.EncodeToString([]byte(value)) +
		" query=" + url.QueryEscape(value) +
		" path=" + url.PathEscape(value)
	redacted := secret.Redact(msg, value)
	for _, leak := range []string{value, base64.StdEncoding.EncodeToString([]byte(value)),
		base64.URLEncoding.EncodeToString([]byte(value)), url.QueryEscape(value), url.PathEscape(value)} {
		if strings.Contains(redacted, leak) {
			t.Fatalf("Redact bocor %q dalam %q", leak, redacted)
		}
	}
	// Audit detail JSON must never be needed to carry the value; ensure
	// marshaling a status response shape has no secret field by construction.
	raw, _ := json.Marshal(map[string]string{"secret_status": secret.StatusTerisi})
	if strings.Contains(string(raw), value) {
		t.Fatal("status bocor")
	}
}

// Reencrypt: satu baris rusak tidak menghentikan baris lain; id gagal
// dilaporkan dan galat bukan nil.
func TestV02ReencryptCorruptRowContinues(t *testing.T) {
	oldB64, _ := randKeyB64(t)
	newB64, _ := randKeyB64(t)
	oldKR := mustKeyring(t, oldB64)
	bothKR := mustKeyring(t, newB64+","+oldB64)
	store := openStore(t)
	seedTenant(t, store, "t1")
	var badID string
	for i := 1; i <= 3; i++ {
		row := put(t, store, oldKR, "t1", secret.PurposeRouter, "r"+string(rune('0'+i)), "192.0.2.1:8728", "nilai")
		if i == 2 {
			badID = row.ID
		}
	}
	if _, err := store.ExecWrite(context.Background(), `UPDATE tenant_secrets SET ciphertext=x'00112233' WHERE id=?`, badID); err != nil {
		t.Fatal(err)
	}
	moved, err := secret.Reencrypt(context.Background(), store, bothKR)
	if err == nil || !strings.Contains(err.Error(), badID) {
		t.Fatalf("reencrypt harus gagal menyebut id rusak %s, moved=%d err=%v", badID, moved, err)
	}
	if moved != 2 {
		t.Fatalf("moved=%d want 2", moved)
	}
	var active int
	_ = store.Reader.QueryRow(`SELECT COUNT(*) FROM tenant_secrets WHERE key_id=?`, bothKR.ActiveID()).Scan(&active)
	if active != 2 {
		t.Fatalf("baris kunci aktif=%d want 2", active)
	}
	// Diulang: baris baik sudah aktif, hanya baris rusak yang gagal lagi.
	moved, err = secret.Reencrypt(context.Background(), store, bothKR)
	if moved != 0 || err == nil || !strings.Contains(err.Error(), badID) {
		t.Fatalf("reencrypt ulang moved=%d err=%v", moved, err)
	}
}

// Tes 17: isi ulang ADMIN bersamaan dengan reencrypt, nilai baru bertahan.
func TestV02RefillConcurrentReencrypt(t *testing.T) {
	for round := 0; round < 25; round++ {
		oldB64, _ := randKeyB64(t)
		newB64, _ := randKeyB64(t)
		oldKR := mustKeyring(t, oldB64)
		bothKR := mustKeyring(t, newB64+","+oldB64)
		store := openStore(t)
		seedTenant(t, store, "t1")
		put(t, store, oldKR, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728", "nilai-lama")
		var wg sync.WaitGroup
		errs := make([]error, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, errs[0] = secret.Reencrypt(context.Background(), store, bothKR)
		}()
		go func() {
			defer wg.Done()
			errs[1] = store.WithWriteTx(context.Background(), func(tx *sql.Tx) error {
				_, _, err := secret.PutTx(context.Background(), tx, bothKR, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728", "nilai-baru", "2026-01-02T00:00:00Z")
				return err
			})
		}()
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("putaran %d err[%d]=%v", round, i, err)
			}
		}
		got, row, err := secret.Resolve(context.Background(), store.Reader, bothKR, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728")
		if err != nil || got != "nilai-baru" || row.KeyID != bothKR.ActiveID() {
			t.Fatalf("putaran %d got=%q key=%s err=%v", round, got, row.KeyID, err)
		}
		_ = store.Close()
	}
}

// ForgetKey: hapus baris berkunci hilang + audit system per tenant;
// menolak bila kunci masih di keyring.
func TestV02ForgetKey(t *testing.T) {
	lostB64, _ := randKeyB64(t)
	newB64, _ := randKeyB64(t)
	lostKR := mustKeyring(t, lostB64)
	newKR := mustKeyring(t, newB64)
	store := openStore(t)
	seedTenant(t, store, "t1")
	seedTenant(t, store, "t2")
	put(t, store, lostKR, "t1", secret.PurposeRouter, "r1", "192.0.2.1:8728", "nilai-1")
	put(t, store, lostKR, "t2", secret.PurposeOLT, "o1", "192.0.2.2:23", "nilai-2")
	put(t, store, newKR, "t1", secret.PurposeACS, "a1", "http://192.0.2.3:7557", "nilai-3")
	ctx := context.Background()
	if _, err := secret.ForgetKey(ctx, store, lostKR, lostKR.ActiveID()); err == nil {
		t.Fatal("forget-key harus menolak kunci yang masih di keyring")
	}
	removed, err := secret.ForgetKey(ctx, store, newKR, lostKR.ActiveID())
	if err != nil || removed != 2 {
		t.Fatalf("ForgetKey removed=%d err=%v want 2", removed, err)
	}
	var left, audits int
	_ = store.Reader.QueryRow(`SELECT COUNT(*) FROM tenant_secrets`).Scan(&left)
	_ = store.Reader.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action='secret.forgotten' AND actor_id='system'`).Scan(&audits)
	if left != 1 || audits != 2 {
		t.Fatalf("left=%d audits=%d want 1/2", left, audits)
	}
	if err := secret.ValidateStoredKeys(ctx, store.Reader, newKR); err != nil {
		t.Fatalf("sesudah forget-key server harus bisa hidup: %v", err)
	}
	// Ulangi: tidak ada baris, bukan galat.
	if removed, err := secret.ForgetKey(ctx, store, newKR, lostKR.ActiveID()); err != nil || removed != 0 {
		t.Fatalf("ForgetKey ulang removed=%d err=%v", removed, err)
	}
}
