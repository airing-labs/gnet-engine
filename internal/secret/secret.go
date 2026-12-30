// Package secret menyimpan kredensial perangkat per tenant, terenkripsi
// AES-256-GCM dengan kunci induk (keyring) dari environment operator.
//
// Setiap rahasia terikat pada satu kegunaan (purpose), satu perangkat
// (target_id), dan satu alamat perangkat ternormalisasi (bound_address).
// Nilai rahasia tidak pernah dikembalikan API, tidak masuk log, dan tidak
// masuk audit; paket ini hanya menyerahkan nilai ke pemanggil internal
// yang akan membuka koneksi perangkat. Lihat docs/specs/V0.2_RAHASIA.md.
package secret

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/airing-labs/valreta/internal/audit"
	"github.com/airing-labs/valreta/internal/auth"
	"github.com/airing-labs/valreta/internal/db"
)

// Purpose adalah kegunaan rahasia; harus cocok dengan jenis perangkat.
type Purpose string

const (
	PurposeRouter Purpose = "router"
	PurposeOLT    Purpose = "olt"
	PurposeACS    Purpose = "acs"
)

// Valid melaporkan apakah purpose salah satu kegunaan yang dikenal.
func (p Purpose) Valid() bool {
	switch p {
	case PurposeRouter, PurposeOLT, PurposeACS:
		return true
	}
	return false
}

// Nilai secret_status perangkat, dihitung saat dibaca dan tidak disimpan.
const (
	StatusTerisi     = "terisi"
	StatusPerluDiisi = "perlu_diisi"
	StatusTidakPerlu = "tidak_perlu"
)

var (
	// ErrNeedsSecret: rahasia belum ada atau bound_address tidak cocok
	// dengan alamat perangkat saat ini. Nilai tidak pernah dikembalikan.
	ErrNeedsSecret = errors.New("secret needs to be filled")
	// ErrDecryptFailed: ciphertext/nonce rusak atau AAD tidak cocok.
	ErrDecryptFailed = errors.New("secret decryption failed")
	// ErrKeyMissing: key_id tersimpan tidak ada di keyring.
	ErrKeyMissing = errors.New("secret key missing from keyring")
)

// Row adalah satu baris tenant_secrets. Nonce dan Ciphertext tidak boleh
// pernah keluar lewat API/log/audit.
type Row struct {
	ID           string
	TenantID     string
	Purpose      Purpose
	TargetID     string
	BoundAddress string
	KeyID        string
	Nonce        []byte
	Ciphertext   []byte
	CreatedAt    string
	RotatedAt    string
}

// Binding adalah identitas baris yang diautentikasi sebagai AAD:
// ciphertext yang dipindah ke baris/tenant/perangkat/alamat/kunci lain
// gagal dibuka.
type Binding struct {
	ID           string
	TenantID     string
	Purpose      Purpose
	TargetID     string
	BoundAddress string
	KeyID        string
}

func (r Row) binding() Binding {
	return Binding{ID: r.ID, TenantID: r.TenantID, Purpose: r.Purpose,
		TargetID: r.TargetID, BoundAddress: r.BoundAddress, KeyID: r.KeyID}
}

func aad(b Binding) []byte {
	// Array JSON [id, tenant_id, purpose, target_id, bound_address, key_id]
	// persis SPEC; marshal []string tidak pernah gagal.
	raw, _ := json.Marshal([]string{b.ID, b.TenantID, string(b.Purpose), b.TargetID, b.BoundAddress, b.KeyID})
	return raw
}

// Keyring adalah daftar kunci induk operator. Kunci pertama aktif
// (enkripsi), semua kunci terdaftar diterima untuk dekripsi. key_id adalah
// sidik jari SHA-256 hex dari byte kunci.
type Keyring struct {
	ids  []string
	keys map[string][]byte
}

// ParseKeyring membaca format VALRETA_SECRET_KEYS: kunci base64 32 byte
// dipisah koma, kunci aktif paling depan. Pesan galat tidak pernah memuat
// nilai kunci.
func ParseKeyring(raw string) (*Keyring, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("keyring is empty")
	}
	parts := strings.Split(raw, ",")
	kr := &Keyring{keys: make(map[string][]byte, len(parts))}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, errors.New("keyring contains an empty key")
		}
		key, err := base64.StdEncoding.DecodeString(part)
		if err != nil {
			return nil, errors.New("keyring key is not valid base64")
		}
		if len(key) != 32 {
			return nil, fmt.Errorf("keyring key must be 32 bytes, got %d", len(key))
		}
		if isExampleKey(key) {
			return nil, errors.New("keyring contains an example key; generate a random 32-byte key")
		}
		sum := sha256.Sum256(key)
		id := hex.EncodeToString(sum[:])
		if _, dup := kr.keys[id]; dup {
			return nil, errors.New("keyring contains a duplicate key")
		}
		kr.ids = append(kr.ids, id)
		kr.keys[id] = key
	}
	return kr, nil
}

// isExampleKey menolak kunci nol dan kunci satu byte berulang, bentuk
// kunci contoh yang lazim ditempel dari dokumentasi.
func isExampleKey(key []byte) bool {
	for _, b := range key[1:] {
		if b != key[0] {
			return false
		}
	}
	return true
}

// ActiveID mengembalikan key_id kunci aktif (pertama), "" bila nil/kosong.
func (kr *Keyring) ActiveID() string {
	if kr == nil || len(kr.ids) == 0 {
		return ""
	}
	return kr.ids[0]
}

// Has melaporkan apakah key_id terdaftar di keyring.
func (kr *Keyring) Has(keyID string) bool {
	if kr == nil {
		return false
	}
	_, ok := kr.keys[keyID]
	return ok
}

func (kr *Keyring) gcm(keyID string) (cipher.AEAD, error) {
	key, ok := kr.keys[keyID]
	if !ok {
		return nil, fmt.Errorf("%w: key_id %s", ErrKeyMissing, keyID)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// encrypt mengenkripsi value dengan kunci aktif dan nonce acak baru untuk
// binding yang KeyID-nya harus sudah kunci aktif.
func (kr *Keyring) encrypt(b Binding, value string) (nonce, ciphertext []byte, err error) {
	gcm, err := kr.gcm(b.KeyID)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("secret nonce: %w", err)
	}
	return nonce, gcm.Seal(nil, nonce, []byte(value), aad(b)), nil
}

// Decrypt membuka ciphertext untuk binding persis barisnya. Kegagalan
// apa pun (nonce/ciphertext rusak, AAD beda) menjadi ErrDecryptFailed
// tanpa rincian; kunci yang tidak terdaftar menjadi ErrKeyMissing.
func (kr *Keyring) Decrypt(b Binding, nonce, ciphertext []byte) (string, error) {
	if kr == nil {
		return "", ErrKeyMissing
	}
	gcm, err := kr.gcm(b.KeyID)
	if err != nil {
		return "", err
	}
	if len(nonce) != gcm.NonceSize() {
		return "", ErrDecryptFailed
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, aad(b))
	if err != nil {
		return "", ErrDecryptFailed
	}
	return string(plain), nil
}

// Querier dipenuhi *sql.DB (store.Reader) dan *sql.Tx.
type Querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

const rowColumns = `id, tenant_id, purpose, target_id, bound_address, key_id, nonce, ciphertext, created_at, rotated_at`

func scanRow(row *sql.Row) (Row, error) {
	var r Row
	var purpose string
	err := row.Scan(&r.ID, &r.TenantID, &purpose, &r.TargetID, &r.BoundAddress,
		&r.KeyID, &r.Nonce, &r.Ciphertext, &r.CreatedAt, &r.RotatedAt)
	r.Purpose = Purpose(purpose)
	return r, err
}

func lookup(ctx context.Context, q Querier, tenantID string, purpose Purpose, targetID string) (Row, error) {
	return scanRow(q.QueryRowContext(ctx,
		`SELECT `+rowColumns+` FROM tenant_secrets WHERE tenant_id = ? AND purpose = ? AND target_id = ?`,
		tenantID, string(purpose), targetID))
}

// PutTx mengisi atau mengganti (rotasi) rahasia satu perangkat di dalam tx
// pemanggil, terikat ke boundAddress saat ini dan kunci aktif. Baris yang
// sudah ada mempertahankan id dan created_at, rotated_at diisi now.
// rotated=true berarti baris lama diganti (audit secret.rotated),
// false berarti baris baru (audit secret.created); audit ditulis
// pemanggil dalam tx yang sama.
func PutTx(ctx context.Context, tx *sql.Tx, kr *Keyring, tenantID string, purpose Purpose, targetID, boundAddress, value, now string) (Row, bool, error) {
	if !purpose.Valid() {
		return Row{}, false, fmt.Errorf("invalid secret purpose %q", string(purpose))
	}
	if tenantID == "" || targetID == "" || boundAddress == "" {
		return Row{}, false, errors.New("secret tenant, target, and bound address are required")
	}
	if err := ValidateValue(value); err != nil {
		return Row{}, false, err
	}
	if kr == nil || kr.ActiveID() == "" {
		return Row{}, false, ErrKeyMissing
	}

	existing, err := lookup(ctx, tx, tenantID, purpose, targetID)
	rotated := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Row{}, false, fmt.Errorf("lookup secret: %w", err)
	}

	row := Row{
		TenantID:     tenantID,
		Purpose:      purpose,
		TargetID:     targetID,
		BoundAddress: boundAddress,
		KeyID:        kr.ActiveID(),
		CreatedAt:    now,
	}
	if !rotated {
		row.ID = auth.NewID("sec")
	} else {
		row.ID = existing.ID
		row.CreatedAt = existing.CreatedAt
		row.RotatedAt = now
	}
	nonce, ciphertext, err := kr.encrypt(row.binding(), value)
	if err != nil {
		return Row{}, false, err
	}
	row.Nonce, row.Ciphertext = nonce, ciphertext

	if !rotated {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenant_secrets (id, tenant_id, purpose, target_id, bound_address, key_id, nonce, ciphertext, created_at, rotated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.ID, row.TenantID, string(row.Purpose), row.TargetID, row.BoundAddress,
			row.KeyID, row.Nonce, row.Ciphertext, row.CreatedAt, row.RotatedAt)
	} else {
		_, err = tx.ExecContext(ctx, `
			UPDATE tenant_secrets
			SET bound_address = ?, key_id = ?, nonce = ?, ciphertext = ?, rotated_at = ?
			WHERE id = ?`,
			row.BoundAddress, row.KeyID, row.Nonce, row.Ciphertext, row.RotatedAt, row.ID)
	}
	if err != nil {
		return Row{}, false, fmt.Errorf("store secret: %w", err)
	}
	return row, rotated, nil
}

// Resolve mengambil nilai rahasia untuk koneksi perangkat. boundAddress
// adalah alamat perangkat saat ini yang sudah ternormalisasi; bila baris
// tidak ada atau ikatannya berbeda, hasilnya ErrNeedsSecret dan nilai
// tidak dikembalikan. Row tetap dikembalikan bila barisnya ada (untuk
// rotated_at), termasuk saat galat.
func Resolve(ctx context.Context, q Querier, kr *Keyring, tenantID string, purpose Purpose, targetID, boundAddress string) (string, Row, error) {
	if !purpose.Valid() {
		return "", Row{}, fmt.Errorf("invalid secret purpose %q", string(purpose))
	}
	row, err := lookup(ctx, q, tenantID, purpose, targetID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", Row{}, ErrNeedsSecret
	}
	if err != nil {
		return "", Row{}, fmt.Errorf("lookup secret: %w", err)
	}
	if row.BoundAddress != boundAddress {
		return "", row, ErrNeedsSecret
	}
	value, err := kr.Decrypt(row.binding(), row.Nonce, row.Ciphertext)
	if err != nil {
		return "", row, err
	}
	return value, row, nil
}

// Status menghitung secret_status dan secret_rotated_at untuk daftar
// perangkat. required=false (ACS auth_required=0) selalu tidak_perlu.
// Keberhasilan dekripsi ikut diperiksa; nilainya tidak pernah keluar.
func Status(ctx context.Context, q Querier, kr *Keyring, tenantID string, purpose Purpose, targetID, boundAddress string, required bool) (string, string) {
	row, err := lookup(ctx, q, tenantID, purpose, targetID)
	if err != nil {
		if !required {
			return StatusTidakPerlu, ""
		}
		return StatusPerluDiisi, ""
	}
	if !required {
		return StatusTidakPerlu, row.RotatedAt
	}
	if row.BoundAddress != boundAddress {
		return StatusPerluDiisi, row.RotatedAt
	}
	if _, err := kr.Decrypt(row.binding(), row.Nonce, row.Ciphertext); err != nil {
		return StatusPerluDiisi, row.RotatedAt
	}
	return StatusTerisi, row.RotatedAt
}

// ValidateStoredKeys memeriksa setiap key_id tersimpan ada di keyring.
// Dipanggil saat start: kunci hilang/salah berarti server menolak hidup
// dan menyebut key_id yang hilang; database tidak diubah.
func ValidateStoredKeys(ctx context.Context, q Querier, kr *Keyring) error {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT key_id FROM tenant_secrets`)
	if err != nil {
		return fmt.Errorf("read stored secret key ids: %w", err)
	}
	defer rows.Close()
	var missing []string
	for rows.Next() {
		var keyID string
		if err := rows.Scan(&keyID); err != nil {
			return err
		}
		if !kr.Has(keyID) {
			missing = append(missing, keyID)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		var cmds []string
		for _, id := range missing {
			cmds = append(cmds, "valreta secret forget-key "+id)
		}
		return fmt.Errorf("%w: key_id %s not in VALRETA_SECRET_KEYS; restore the keyring from operator backup, set VALRETA_SECRET_KEYS (development uses a random per-process keyring, so a restart hits this too), or permanently forget the stored secrets with: %s, then refill device credentials",
			ErrKeyMissing, strings.Join(missing, ", "), strings.Join(cmds, "; "))
	}
	return nil
}

// Reencrypt menulis ulang baris yang belum memakai kunci aktif, satu
// transaksi tulis per baris: baris dibaca ulang di dalam transaksi dan
// dilewati bila sudah berpindah, sehingga dua proses bersamaan aman.
// Setiap baris tercatat di audit tenant-nya, aktor system, aksi
// secret.reencrypted, detail hanya purpose/target_id/key_id (allowlist
// audit). Mengembalikan jumlah baris yang benar-benar dipindah.
func Reencrypt(ctx context.Context, store *db.Store, kr *Keyring) (int, error) {
	if kr == nil || kr.ActiveID() == "" {
		return 0, ErrKeyMissing
	}
	rows, err := store.Reader.QueryContext(ctx,
		`SELECT id FROM tenant_secrets WHERE key_id <> ? ORDER BY id`, kr.ActiveID())
	if err != nil {
		return 0, fmt.Errorf("list secrets to reencrypt: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	moved := 0
	var failed []string
	for _, id := range ids {
		didMove := false
		err := store.WithWriteTx(ctx, func(tx *sql.Tx) error {
			row, err := scanRow(tx.QueryRowContext(ctx,
				`SELECT `+rowColumns+` FROM tenant_secrets WHERE id = ?`, id))
			if errors.Is(err, sql.ErrNoRows) {
				return nil // baris hilang di tengah jalan; lewati
			}
			if err != nil {
				return err
			}
			if row.KeyID == kr.ActiveID() {
				return nil // sudah dipindah proses lain
			}
			value, err := kr.Decrypt(row.binding(), row.Nonce, row.Ciphertext)
			if err != nil {
				return err
			}
			next := row
			next.KeyID = kr.ActiveID()
			nonce, ciphertext, err := kr.encrypt(next.binding(), value)
			if err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx, `
				UPDATE tenant_secrets SET key_id = ?, nonce = ?, ciphertext = ?
				WHERE id = ? AND key_id = ?`,
				next.KeyID, nonce, ciphertext, row.ID, row.KeyID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return nil
			}
			if err := audit.Record(ctx, tx, audit.Entry{
				TenantID:   row.TenantID,
				ActorID:    "system",
				ActorRole:  "system",
				Action:     "secret.reencrypted",
				EntityType: "tenant_secret",
				EntityID:   row.TargetID,
				Detail: map[string]any{
					"purpose":   string(row.Purpose),
					"target_id": row.TargetID,
					"key_id":    next.KeyID,
				},
			}); err != nil {
				return err
			}
			didMove = true
			return nil
		})
		if err != nil {
			// Satu baris rusak tidak menghentikan baris lain; id-nya
			// dilaporkan di akhir supaya kunci lama tidak terkunci.
			failed = append(failed, id)
			continue
		}
		if didMove {
			moved++
		}
	}
	if len(failed) > 0 {
		sort.Strings(failed)
		return moved, fmt.Errorf("reencrypt failed for secret id(s) %s; other rows were moved, fix or forget the failed rows and run again",
			strings.Join(failed, ", "))
	}
	return moved, nil
}

// ForgetKey menghapus semua baris rahasia yang memakai keyID, untuk
// pemulihan bila kunci itu hilang permanen: server menolak hidup dan
// API isi ulang tidak bisa dipakai sebelum barisnya dibuang. Menolak
// bila keyID masih ada di keyring. Setiap baris tercatat di audit
// tenant-nya, aktor system, aksi secret.forgotten, dalam transaksi
// yang sama dengan penghapusannya. Mengembalikan jumlah baris terhapus;
// tidak ada baris bukan galat.
func ForgetKey(ctx context.Context, store *db.Store, kr *Keyring, keyID string) (int, error) {
	if strings.TrimSpace(keyID) == "" {
		return 0, errors.New("forget-key requires a key_id")
	}
	if kr.Has(keyID) {
		return 0, fmt.Errorf("key_id %s is still in VALRETA_SECRET_KEYS; remove it from the keyring first if it is truly lost", keyID)
	}
	rows, err := store.Reader.QueryContext(ctx,
		`SELECT id, tenant_id, purpose, target_id FROM tenant_secrets WHERE key_id = ? ORDER BY id`, keyID)
	if err != nil {
		return 0, fmt.Errorf("list secrets to forget: %w", err)
	}
	type victim struct{ id, tenantID, purpose, targetID string }
	var victims []victim
	for rows.Next() {
		var v victim
		if err := rows.Scan(&v.id, &v.tenantID, &v.purpose, &v.targetID); err != nil {
			_ = rows.Close()
			return 0, err
		}
		victims = append(victims, v)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	removed := 0
	for _, v := range victims {
		didRemove := false
		err := store.WithWriteTx(ctx, func(tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx,
				`DELETE FROM tenant_secrets WHERE id = ? AND key_id = ?`, v.id, keyID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return nil
			}
			if err := audit.Record(ctx, tx, audit.Entry{
				TenantID:   v.tenantID,
				ActorID:    "system",
				ActorRole:  "system",
				Action:     "secret.forgotten",
				EntityType: "tenant_secret",
				EntityID:   v.targetID,
				Detail: map[string]any{
					"purpose":   v.purpose,
					"target_id": v.targetID,
					"key_id":    keyID,
				},
			}); err != nil {
				return err
			}
			didRemove = true
			return nil
		})
		if err != nil {
			return removed, fmt.Errorf("forget secret %s: %w", v.id, err)
		}
		if didRemove {
			removed++
		}
	}
	return removed, nil
}
