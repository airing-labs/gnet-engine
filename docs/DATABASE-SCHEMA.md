# DATABASE-SCHEMA

Database SQLite mode WAL. Skema nyata ada di `internal/db/migrations/`. Bila dokumen ini berbeda dengan migrasi, migrasi yang benar dan dokumen ini diperbaiki dalam PR yang sama.

## 01 Konvensi

- Nama tabel jamak, `snake_case`. Kunci utama `id` bertipe `TEXT`.
- Id dibuat aplikasi: awalan tabel dan 24 digit heksadesimal acak, misalnya `inv_...`.
- Waktu berupa `TEXT` RFC 3339 dalam UTC. Tanggal tagihan berupa `YYYY-MM-DD`.
- Uang berupa `INTEGER` rupiah. Tarif memakai basis poin: 1100 berarti 11%.
- Boolean berupa `INTEGER` 0 atau 1.
- Setiap tabel milik tenant punya `tenant_id`, dan setiap query menyaringnya.
- Migrasi bernomor urut dan berjalan sekali. Migrasi yang sudah dirilis tidak diubah karena checksum-nya diperiksa saat server hidup.

## 02 Tabel

| Tabel | Isi | Awalan id | Migrasi |
|---|---|---|---|
| `tenants` | ISP yang memakai Valreta | bebas | 001 |
| `operators` | Akun staf tenant | bebas | 001 |
| `routers` | Router MikroTik | `rtr` | 001 |
| `plans` | Paket layanan | `pln` | 001 |
| `customers` | Pelanggan | `cst` | 001 |
| `invoices` | Tagihan | `inv` | 001 |
| `credit_notes` | Koreksi tagihan | `cn` | 001 |
| `payment_events` | Kabar pembayaran dari gateway | `pay` | 001 |
| `provisioning_jobs` | Antrean aksi router | `prv` | 001 |
| `notification_jobs` | Antrean WhatsApp | `ntf` | 001 |
| `acs_endpoints` | Alamat GenieACS | `acs` | 002, 004 |
| `cpe_audit_logs` | Riwayat reboot CPE | `aud` | 002 |
| `olt_devices` | OLT | `olt` | 002 |
| `kml_routes` | Rute fiber | `kml` | 002 |
| `audit_logs` | Audit append-only | `aud` | 003 |
| `tenant_secrets` | Kredensial perangkat terenkripsi | `sec` | 004 |
| `schema_migrations` | Versi skema, dibuat kode migrasi | tidak ada | V0.1 |

Tenant dan operator belum bisa dibuat lewat API.

## 03 Kolom

Semua kolom `NOT NULL` kecuali kunci utama, yang selalu diisi aplikasi. Kolom `id` dan `created_at` ada di hampir semua tabel dan tidak diulang penjelasannya.

### `tenants`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `name` | TEXT |  | Nama ISP |
| `slug` | TEXT |  | Dipakai saat masuk |
| `ppn_rate_bps` | INTEGER | `1100` | Tarif PPN untuk invoice baru |
| `isolation_grace_days` | INTEGER | `3` | Masa tenggang isolir, dipakai mulai V3 |
| `created_at` | TEXT |  | Waktu dibuat |

### `operators`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `email` | TEXT |  | Unik dalam satu tenant |
| `password_hash` | TEXT |  | bcrypt |
| `role` | TEXT | `ADMIN` | `ADMIN` atau `OPERATOR` |
| `is_active` | INTEGER | `1` | 0 berarti tidak bisa masuk |
| `created_at` | TEXT |  | Waktu dibuat |

### `routers`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `name` | TEXT |  | Nama tampilan |
| `host` | TEXT |  | Huruf kecil, tanpa port |
| `api_port` | INTEGER | `8728` | Port REST API RouterOS |
| `username` | TEXT |  | Akun API |
| `secret_ref` | TEXT |  | Peninggalan, tidak dibaca lagi |
| `is_active` | INTEGER | `1` | 0 menahan antrean router ini |
| `created_at` | TEXT |  | Waktu dibuat |

### `plans`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `name` | TEXT |  | Nama paket |
| `dpp_amount` | INTEGER |  | Harga sebelum PPN |
| `mikrotik_profile` | TEXT |  | Profil PPPoE normal |
| `isolir_profile` | TEXT | `ISOLIR` | Profil PPPoE saat terisolir |
| `billing_cycle_days` | INTEGER | `30` | Belum dipakai untuk menghitung tagihan |
| `created_at` | TEXT |  | Waktu dibuat |

### `customers`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `code` | TEXT |  | Kode pelanggan |
| `full_name` | TEXT |  | Data pribadi |
| `phone_e164` | TEXT |  | Data pribadi, disamarkan di log |
| `pppoe_username` | TEXT |  | Akun PPPoE |
| `router_id` | TEXT |  | Router layanan |
| `plan_id` | TEXT |  | Paket |
| `status` | TEXT | `ACTIVE` | `ACTIVE`, `ISOLATED`, `SUSPENDED`, `TERMINATED` |
| `due_day` | INTEGER | `1` | Tanggal jatuh tempo, 1 sampai 28 |
| `created_at` | TEXT |  | Waktu dibuat |
| `updated_at` | TEXT |  | Perubahan terakhir |

### `invoices`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `customer_id` | TEXT |  | Pelanggan |
| `invoice_number` | TEXT |  | `INV-YYYYMM-xxxxxx` |
| `period_start` | TEXT |  | Awal periode |
| `period_end` | TEXT |  | Akhir periode |
| `due_date` | TEXT |  | Jatuh tempo |
| `dpp_amount` | INTEGER |  | Dikunci saat terbit |
| `ppn_rate_bps` | INTEGER |  | Salinan tarif saat terbit |
| `ppn_amount` | INTEGER |  | Hasil `ComputePPN` |
| `total_amount` | INTEGER |  | DPP ditambah PPN |
| `status` | TEXT | `UNPAID` | `UNPAID`, `PAID`, `VOID` |
| `payment_url` | TEXT | kosong | Kosong bila belum ada |
| `paid_at` | TEXT | kosong | Kosong bila belum lunas |
| `created_at` | TEXT |  | Waktu dibuat |

### `credit_notes`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `invoice_id` | TEXT |  | Invoice yang dikoreksi |
| `amount` | INTEGER |  | Lebih dari 0, tidak melebihi sisa |
| `reason` | TEXT |  | Wajib diisi |
| `created_by` | TEXT |  | Id operator |
| `created_at` | TEXT |  | Waktu dibuat |

### `payment_events`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `invoice_id` | TEXT |  | Invoice yang dibayar |
| `provider` | TEXT |  | Saat ini `xendit` |
| `external_payment_id` | TEXT |  | Id dari gateway |
| `amount` | INTEGER |  | Jumlah yang dikabarkan |
| `status` | TEXT |  | Status dari gateway |
| `raw_payload_redacted` | TEXT |  | Hanya id, invoice, status, jumlah |
| `received_at` | TEXT |  | Waktu diterima |

### `provisioning_jobs`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `customer_id` | TEXT |  | Pelanggan |
| `router_id` | TEXT |  | Router tujuan |
| `action` | TEXT |  | `ISOLATE` atau `UNISOLATE` |
| `status` | TEXT | `PENDING` | `PENDING`, `RUNNING`, `DONE`, `FAILED`. `RUNNING` belum dipakai |
| `attempts` | INTEGER | `0` | Jumlah percobaan gagal |
| `last_error` | TEXT | kosong | Galat terakhir, rahasia disamarkan |
| `next_run_at` | TEXT |  | Boleh diambil mulai waktu ini |
| `created_at` | TEXT |  | Waktu dibuat |
| `updated_at` | TEXT |  | Perubahan terakhir |

### `notification_jobs`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `customer_id` | TEXT |  | Penerima |
| `channel` | TEXT | `whatsapp` | Saat ini `whatsapp` |
| `template_key` | TEXT |  | Nama templat pesan |
| `payload_json` | TEXT |  | Isi templat, memuat data pribadi |
| `status` | TEXT | `PENDING` | `PENDING`, `SENT`, `FAILED` |
| `attempts` | INTEGER | `0` | Jumlah percobaan gagal |
| `last_error` | TEXT | kosong | Galat terakhir |
| `next_run_at` | TEXT |  | Boleh diambil mulai waktu ini |
| `created_at` | TEXT |  | Waktu dibuat |

### `acs_endpoints`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `name` | TEXT |  | Nama tampilan |
| `base_url` | TEXT |  | `http` atau `https`, tanpa akun di dalamnya |
| `secret_ref` | TEXT | kosong | Peninggalan, tidak dibaca lagi |
| `is_active` | INTEGER | `1` | Yang terbaru dan aktif yang dipakai |
| `created_at` | TEXT |  | Waktu dibuat |
| `auth_required` | INTEGER | `1` | 0 berarti ACS tanpa autentikasi |

### `cpe_audit_logs`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `customer_id` | TEXT |  | Pelanggan |
| `device_id` | TEXT |  | Id perangkat di GenieACS |
| `action` | TEXT |  | `REBOOT` |
| `actor_id` | TEXT |  | Id operator |
| `result` | TEXT |  | `SUCCESS` atau `FAILED` |
| `created_at` | TEXT |  | Waktu dibuat |

### `olt_devices`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `name` | TEXT |  | Nama tampilan |
| `vendor` | TEXT |  | `ZTE_C320` atau `CDATA` |
| `host` | TEXT |  | Huruf kecil, tanpa port |
| `port` | INTEGER | `23` | Port telnet |
| `username` | TEXT |  | Akun baca saja |
| `secret_ref` | TEXT |  | Peninggalan, tidak dibaca lagi |
| `is_active` | INTEGER | `1` | 0 berarti tidak dihubungi |
| `created_at` | TEXT |  | Waktu dibuat |

### `kml_routes`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `name` | TEXT |  | Nama rute |
| `wavelength_nm` | INTEGER |  | 1310 atau 1550 |
| `distance_km` | REAL |  | Panjang rute |
| `total_loss_db` | REAL |  | Hasil link budget |
| `geojson_summary` | TEXT |  | Ringkasan jalur |
| `created_at` | TEXT |  | Waktu dibuat |

### `audit_logs`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Tanpa kunci asing, supaya catatan tetap ada |
| `actor_id` | TEXT | kosong | Id operator atau `system` |
| `actor_role` | TEXT | kosong | Peran saat itu |
| `action` | TEXT |  | Misalnya `router.created` |
| `entity_type` | TEXT | kosong | Jenis objek |
| `entity_id` | TEXT | kosong | Id objek |
| `detail_json` | TEXT | `{}` | Hanya kolom dalam allowlist |
| `created_at` | TEXT |  | Waktu dibuat |

### `tenant_secrets`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `id` | TEXT |  | Kunci utama |
| `tenant_id` | TEXT |  | Pemilik data |
| `purpose` | TEXT |  | `router`, `olt`, atau `acs` |
| `target_id` | TEXT |  | Id perangkat |
| `bound_address` | TEXT |  | Alamat yang terikat dengan kredensial |
| `key_id` | TEXT |  | Sidik kunci yang dipakai |
| `nonce` | BLOB |  | Nonce AES-GCM |
| `ciphertext` | BLOB |  | Kredensial terenkripsi |
| `created_at` | TEXT |  | Waktu dibuat |
| `rotated_at` | TEXT | kosong | Kosong bila belum pernah diganti |

### `schema_migrations`

| Kolom | Tipe | Bawaan | Keterangan |
|---|---|---|---|
| `version` | INTEGER |  | Kunci utama, nomor migrasi |
| `name` | TEXT |  | Nama berkas |
| `checksum` | TEXT |  | SHA-256 isi berkas |
| `applied_at` | TEXT |  | Waktu dijalankan |

## 04 Relasi

```mermaid
erDiagram
    tenants ||--o{ operators : punya
    tenants ||--o{ routers : punya
    tenants ||--o{ plans : punya
    tenants ||--o{ customers : punya
    tenants ||--o{ olt_devices : punya
    tenants ||--o{ acs_endpoints : punya
    tenants ||--o{ tenant_secrets : punya
    routers ||--o{ customers : melayani
    plans ||--o{ customers : dipakai
    customers ||--o{ invoices : ditagih
    invoices ||--o{ credit_notes : dikoreksi
    invoices ||--o{ payment_events : dibayar
    customers ||--o{ provisioning_jobs : antre
    customers ||--o{ notification_jobs : antre
    customers ||--o{ cpe_audit_logs : tercatat
```

`tenant_secrets.target_id` menunjuk router, OLT, atau ACS menurut `purpose`. Hubungan ini dijaga kode, bukan kunci asing.

## 05 Batasan dan indeks

**Unik**

| Tabel | Kolom | Mencegah |
|---|---|---|
| `tenants` | `slug` | Dua ISP dengan alamat masuk yang sama |
| `operators` | `tenant_id, email` | Akun ganda |
| `customers` | `tenant_id, code` | Kode pelanggan ganda |
| `customers` | `tenant_id, pppoe_username` | Satu akun PPPoE untuk dua pelanggan |
| `invoices` | `tenant_id, invoice_number` | Nomor invoice ganda |
| `payment_events` | `provider, external_payment_id` | Pembayaran yang sama diproses dua kali |
| `tenant_secrets` | `tenant_id, purpose, target_id` | Dua kredensial untuk satu perangkat |

**Indeks**

| Indeks | Query yang dibantu |
|---|---|
| `idx_customers_tenant_status` | Ringkasan dan daftar pelanggan |
| `idx_invoices_tenant_status` | Ringkasan dan daftar tagihan |
| `idx_prov_jobs_status_next`, `idx_notif_jobs_status_next` | Worker mengambil pekerjaan yang sudah waktunya |
| `idx_acs_endpoints_tenant`, `idx_olt_devices_tenant` | Perangkat aktif milik tenant |
| `idx_cpe_audit_tenant_cust`, `idx_kml_routes_tenant` | Riwayat dan daftar rute |
| `idx_audit_logs_tenant_time`, `idx_audit_logs_entity` | Menelusuri audit |
| `idx_tenant_secrets_tenant` | Mencari kredensial tenant |

Batasan `CHECK` menjaga nilai status, jumlah uang yang tidak negatif, `due_day`, vendor OLT, dan panjang gelombang.

## 06 Integritas data

| Saat dihapus | Yang terjadi |
|---|---|
| Tenant | Data miliknya ikut terhapus, kecuali `audit_logs`. Bisa tertahan oleh relasi antartabel |
| Router atau paket yang masih dipakai | Ditolak database |
| Pelanggan yang punya invoice atau antrean | Ditolak database |
| Pelanggan tanpa invoice dan antrean | Terhapus bersama `cpe_audit_logs` miliknya |
| Invoice yang punya credit note atau pembayaran | Ditolak database |
| Baris `audit_logs` | Ditolak trigger, begitu juga perubahan dan penggantian |

- API belum menyediakan penghapusan apa pun. Pelanggan yang berhenti memakai status `TERMINATED`, bukan dihapus.
- Data keuangan tidak diubah setelah terbit, selain status dan waktu lunas. Koreksi memakai `credit_notes`.
- Kolom kosong memakai teks kosong, bukan `NULL`. Tabel baru boleh memakai `NULL` bila artinya berbeda dari kosong, misalnya `active_until` yang belum ditentukan.
- Semua penulisan melewati satu koneksi penulis, jadi transaksi tidak saling mendahului.

## Yang perlu diperbaiki sebelum V2

1. Nomor invoice memakai tiga byte acak. Pada 5.000 invoice sebulan, peluang ada nomor kembar sekitar 50%, dan penerbitannya gagal karena nomor wajib unik. Tagihan massal harus memakai nomor urut per tenant.
2. Periode dan jatuh tempo dihitung dalam UTC. Tagihan harus mengikuti zona waktu tenant.
3. Satu pelanggan hanya punya satu akun PPPoE dan satu paket.

## Sketsa tabel V1 sampai V3

Sketsa ini titik awal SPEC, bukan migrasi final. Kunci asing memakai pasangan `(tenant_id, id)` supaya baris tidak bisa menunjuk tenant lain.

```sql
CREATE UNIQUE INDEX ux_customers_tenant_id ON customers(tenant_id, id);
CREATE UNIQUE INDEX ux_plans_tenant_id     ON plans(tenant_id, id);
CREATE UNIQUE INDEX ux_routers_tenant_id   ON routers(tenant_id, id);
CREATE UNIQUE INDEX ux_invoices_tenant_id  ON invoices(tenant_id, id);

CREATE TABLE service_locations (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    customer_id TEXT NOT NULL,
    home_id TEXT NOT NULL,
    address TEXT NOT NULL,
    created_at TEXT NOT NULL,
    UNIQUE(tenant_id, id),
    UNIQUE(tenant_id, home_id),
    FOREIGN KEY (tenant_id, customer_id) REFERENCES customers(tenant_id, id)
);

CREATE TABLE subscriptions (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    location_id TEXT NOT NULL,
    plan_id TEXT NOT NULL,
    router_id TEXT,
    pppoe_username TEXT,
    price_dpp INTEGER NOT NULL CHECK(price_dpp >= 0),
    status TEXT NOT NULL CHECK(status IN ('PENDING','ACTIVE','ISOLATED','ENDED')),
    active_from TEXT,
    active_until TEXT,
    created_at TEXT NOT NULL,
    UNIQUE(tenant_id, id),
    UNIQUE(tenant_id, pppoe_username),
    FOREIGN KEY (tenant_id, location_id) REFERENCES service_locations(tenant_id, id),
    FOREIGN KEY (tenant_id, plan_id) REFERENCES plans(tenant_id, id),
    FOREIGN KEY (tenant_id, router_id) REFERENCES routers(tenant_id, id)
);

CREATE TABLE invoice_counters (
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    period TEXT NOT NULL,
    last_number INTEGER NOT NULL,
    PRIMARY KEY (tenant_id, period)
);

CREATE TABLE billing_runs (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    period_start TEXT NOT NULL,
    period_end TEXT NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('PREVIEW','CONFIRMED','DONE','CANCELLED')),
    confirmed_by TEXT,
    created_at TEXT NOT NULL,
    UNIQUE(tenant_id, id)
);

CREATE TABLE billing_run_items (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    run_id TEXT NOT NULL,
    subscription_id TEXT NOT NULL,
    dpp_amount INTEGER NOT NULL CHECK(dpp_amount >= 0),
    active_days INTEGER NOT NULL,
    result TEXT NOT NULL CHECK(result IN ('READY','ISSUED','SKIPPED','FAILED')),
    reason TEXT NOT NULL DEFAULT '',
    invoice_id TEXT,
    UNIQUE(run_id, subscription_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES billing_runs(tenant_id, id),
    FOREIGN KEY (tenant_id, subscription_id) REFERENCES subscriptions(tenant_id, id),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices(tenant_id, id)
);

-- Kunci anti tagihan ganda. Baris ini ditulis dalam transaksi yang sama dengan invoice.
CREATE TABLE billed_periods (
    tenant_id TEXT NOT NULL,
    subscription_id TEXT NOT NULL,
    period_start TEXT NOT NULL,
    invoice_id TEXT NOT NULL,
    PRIMARY KEY (tenant_id, subscription_id, period_start),
    FOREIGN KEY (tenant_id, subscription_id) REFERENCES subscriptions(tenant_id, id),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices(tenant_id, id)
);

CREATE TABLE reminder_log (
    tenant_id TEXT NOT NULL,
    invoice_id TEXT NOT NULL,
    stage TEXT NOT NULL,
    queued_at TEXT NOT NULL,
    PRIMARY KEY (tenant_id, invoice_id, stage),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices(tenant_id, id)
);

CREATE TABLE isolation_holds (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    subscription_id TEXT NOT NULL,
    reason TEXT NOT NULL CHECK(reason IN ('PROMISE','DISPUTE','EXEMPT')),
    until TEXT,
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL,
    FOREIGN KEY (tenant_id, subscription_id) REFERENCES subscriptions(tenant_id, id)
);
```

Bila invoice dibatalkan dan perlu diterbitkan ulang, baris `billed_periods` diarahkan ke invoice pengganti dalam satu transaksi dan dicatat di audit.
