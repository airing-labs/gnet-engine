-- V0.2: penyimpanan rahasia per tenant (SPEC docs/specs/V0.2_RAHASIA.md).
-- Migrasi 001-003 tidak diubah. Selain menambah tabel dan kolom, migrasi
-- ini menormalkan host perangkat lama (di bawah). Kolom secret_ref lama
-- tetap ada di skema tetapi tidak lagi dibaca kode.

CREATE TABLE tenant_secrets (
    id            TEXT PRIMARY KEY,
    tenant_id     TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    purpose       TEXT NOT NULL,
    target_id     TEXT NOT NULL,
    bound_address TEXT NOT NULL,
    key_id        TEXT NOT NULL,
    nonce         BLOB NOT NULL,
    ciphertext    BLOB NOT NULL,
    created_at    TEXT NOT NULL,
    rotated_at    TEXT NOT NULL DEFAULT '',
    UNIQUE(tenant_id, purpose, target_id)
);
CREATE INDEX idx_tenant_secrets_tenant ON tenant_secrets(tenant_id);

ALTER TABLE acs_endpoints ADD COLUMN auth_required INTEGER NOT NULL DEFAULT 1;
-- ACS lama tanpa rujukan dan tanpa userinfo di base_url tidak memerlukan
-- autentikasi; yang base_url-nya memuat userinfo tetap auth_required = 1
-- (perlu_diisi sampai kredensial diisi ulang dan userinfo dibersihkan).
UPDATE acs_endpoints SET auth_required = 0
WHERE secret_ref = '' AND base_url NOT GLOB '*://*@*';

-- Host perangkat lama dinormalisasi (huruf kecil, tanpa spasi tepi, tanpa
-- titik akhir, IPv6 tanpa kurung siku) supaya bound_address rahasia yang
-- diisi ulang cocok dengan alamat perangkat saat ini.
UPDATE routers SET host = CASE
    WHEN substr(trim(host), 1, 1) = '[' AND substr(trim(host), -1) = ']'
        THEN lower(substr(trim(host), 2, length(trim(host)) - 2))
    ELSE rtrim(lower(trim(host)), '.')
END;
UPDATE olt_devices SET host = CASE
    WHEN substr(trim(host), 1, 1) = '[' AND substr(trim(host), -1) = ']'
        THEN lower(substr(trim(host), 2, length(trim(host)) - 2))
    ELSE rtrim(lower(trim(host)), '.')
END;
