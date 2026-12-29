# 05 Backend Structure

## Sudah ada

| Package | Isi |
|---|---|
| `internal/httpapi` | Handler HTTP dan middleware |
| `internal/billing` | PPN dan nomor invoice |
| `internal/worker` | Outbox provisioning dan notifikasi |
| `internal/mikrotik`, `internal/notify` | Router dan WhatsApp |
| `internal/genieacs`, `internal/olt`, `internal/kml` | Diagnosis dan peta |
| `internal/db` | SQLite, satu penulis, dan migrasi |

Tabel: `tenants`, `operators`, `routers`, `plans`, `customers`, `invoices`, `credit_notes`, `payment_events`, `provisioning_jobs`, `notification_jobs`, `acs_endpoints`, `cpe_audit_logs`, `olt_devices`, `kml_routes`.

## Yang perlu diperbaiki sebelum menambah fitur

1. Migrasi belum mencatat versi. Semua berkas dijalankan setiap kali server hidup, sehingga `ALTER TABLE` akan gagal pada start kedua.
2. Nomor invoice memakai tiga byte acak. Pada 5.000 invoice sebulan, peluang ada nomor kembar sekitar 50%, dan penerbitannya gagal karena nomor wajib unik. Tagihan massal harus memakai nomor urut per tenant.
3. Periode dan jatuh tempo dihitung dalam UTC. Tagihan harus mengikuti zona waktu tenant.
4. Satu pelanggan hanya punya satu akun PPPoE dan satu paket.

## Rencana package

| Package | Isi | Tahap |
|---|---|---|
| `internal/secret` | Enkripsi dan versi kunci | V0 |
| `internal/audit` | Pencatatan perubahan append-only sejak V0.1: hanya tambah dan baca, ditegakkan trigger database, tanpa CASCADE | V0 |
| `internal/subscriber` | Pelanggan, lokasi, layanan | V1 |
| `internal/billing` (diperluas) | Periode, prorata, penerbitan, pengingat | V2 |
| `internal/isolation` | Aturan isolir dan pengecualian | V3 |
| `internal/tax`, `internal/bankimport` | Coretax dan mutasi | V4 |
| `internal/portal` | API portal | V5 |

## Sketsa tabel V1 sampai V3

Sketsa ini titik awal SPEC Muse, bukan migrasi final. Kunci asing memakai pasangan `(tenant_id, id)` supaya baris tidak bisa menunjuk tenant lain.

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

## Aturan hitung

- Uang disimpan sebagai bilangan bulat rupiah. Tidak ada `float`.
- Prorata: `DPP = bulatkan(harga × hari aktif ÷ hari dalam periode)`, setengah ke atas, lalu PPN lewat `ComputePPN`.
- Harga dan tarif PPN dikunci saat invoice terbit.
- Sisa tagihan = total dikurangi seluruh credit note. Pembayaran dibandingkan dengan sisa ini.
- Layanan diisolir hanya bila sisa tagihan lebih dari nol, lewat masa tenggang, dan tidak ada pengecualian aktif.
- Pembayaran membuka isolir hanya bila statusnya benar-benar berubah menjadi lunas, layanan sedang terisolir karena tunggakan, dan tidak ada tunggakan lain yang memenuhi syarat isolir.
- Pesan dan aksi router dibuat dalam transaksi yang sama dengan perubahan status.

## Rencana API

| Metode dan alamat | Peran | Tahap |
|---|---|---|
| `POST /api/v1/billing/runs` membuat pratinjau | ADMIN | V2 |
| `GET /api/v1/billing/runs/{id}` | ADMIN, OPERATOR | V2 |
| `POST /api/v1/billing/runs/{id}/confirm` | ADMIN | V2 |
| `GET /api/v1/isolation/candidates` | ADMIN, OPERATOR | V3 |
| `POST /api/v1/subscriptions/{id}/holds` | ADMIN | V3 |
| `GET /api/v1/tax/coretax.xml?period=YYYY-MM` | ADMIN | V4 |
| `POST /api/v1/bank-imports` | ADMIN | V4 |

`confirm` aman diulang: panggilan kedua mengembalikan hasil yang sama.

## Catatan Coretax

Rancangan awal: berkas XML faktur massal, satu penjual per berkas, diunggah manual oleh tenant. Format, kode transaksi, dan cara membulatkan DPP nilai lain harus dicocokkan dengan dokumen resmi DJP saat V4 dimulai. Bagian ini belum diverifikasi.
