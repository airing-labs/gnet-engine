# API-DOCUMENTATION

Kontrak API yang ada di `main`. Daftar rute sumbernya `internal/httpapi/routes.go`. Rute baru mengubah dokumen ini dalam PR yang sama.

## 01 Ringkasan

| Hal | Nilai |
|---|---|
| Alamat dasar | `/api/v1` pada alamat server |
| Versi | Di alamat. Perubahan yang merusak klien memakai `/api/v2` |
| Format | JSON, kecuali unggah KML (`multipart/form-data`) dan ekspor CSV |
| Autentikasi | `Authorization: Bearer <token>` dari `POST /api/v1/auth/login` |
| Masa token | 24 jam |
| Peran | `ADMIN` dan `OPERATOR` |
| Ukuran isi | Paling besar 1 MiB, unggah KML 5 MB |
| Field tidak dikenal | Ditolak dengan `400`, kecuali pada webhook |

Tenant selalu diambil dari token. Klien tidak pernah mengirim `tenant_id`.

## 02 Endpoint

| Metode | Alamat | Peran | Fungsi |
|---|---|---|---|
| GET | `/healthz` | Publik | Status server dan database |
| POST | `/api/v1/auth/login` | Publik | Masuk |
| POST | `/webhooks/xendit` | Token webhook | Kabar pembayaran |
| GET | `/api/v1/dashboard/summary` | ADMIN, OPERATOR | Angka ringkasan |
| GET | `/api/v1/plans` | ADMIN, OPERATOR | Daftar paket |
| POST | `/api/v1/plans` | ADMIN | Tambah paket |
| GET | `/api/v1/routers` | ADMIN, OPERATOR | Daftar router |
| POST | `/api/v1/routers` | ADMIN | Tambah router |
| PUT | `/api/v1/routers/{id}/secret` | ADMIN | Isi atau ganti kredensial |
| GET | `/api/v1/customers` | ADMIN, OPERATOR | Daftar pelanggan |
| POST | `/api/v1/customers` | ADMIN, OPERATOR | Tambah pelanggan |
| POST | `/api/v1/customers/{id}/isolate` | ADMIN, OPERATOR | Antre isolir |
| POST | `/api/v1/customers/{id}/unisolate` | ADMIN, OPERATOR | Antre buka isolir |
| GET | `/api/v1/customers/{id}/cpe` | ADMIN, OPERATOR | Keadaan CPE |
| POST | `/api/v1/customers/{id}/cpe/reboot` | ADMIN | Reboot CPE, satu kali per 60 detik |
| GET | `/api/v1/customers/{id}/optical` | ADMIN, OPERATOR | Bandingkan redaman CPE dan OLT |
| GET | `/api/v1/invoices` | ADMIN, OPERATOR | Daftar invoice |
| POST | `/api/v1/invoices` | ADMIN, OPERATOR | Terbitkan satu invoice |
| GET | `/api/v1/invoices/export.csv` | ADMIN, OPERATOR | Ekspor pajak, `?month=YYYY-MM` opsional |
| POST | `/api/v1/invoices/{id}/credit-note` | ADMIN | Koreksi invoice |
| GET | `/api/v1/acs/endpoints` | ADMIN, OPERATOR | Daftar GenieACS |
| POST | `/api/v1/acs/endpoints` | ADMIN | Tambah GenieACS |
| PUT | `/api/v1/acs/endpoints/{id}/secret` | ADMIN | Isi atau ganti kredensial |
| GET | `/api/v1/olts` | ADMIN, OPERATOR | Daftar OLT |
| POST | `/api/v1/olts` | ADMIN | Tambah OLT |
| PUT | `/api/v1/olts/{id}/secret` | ADMIN | Isi atau ganti kredensial |
| GET | `/api/v1/olts/{id}/triage` | ADMIN, OPERATOR | Diagnosis OLT |
| POST | `/api/v1/kml/routes` | ADMIN, OPERATOR | Unggah rute KML/KMZ |
| GET | `/api/v1/kml/routes` | ADMIN, OPERATOR | Daftar rute |
| GET | `/api/v1/kml/routes/{id}` | ADMIN, OPERATOR | Detail rute |
| POST | `/api/v1/kml/link-budget` | ADMIN, OPERATOR | Hitung redaman tanpa menyimpan |

Daftar pelanggan, invoice, dan rute KML menerima `limit` (bawaan 50, paling besar 200) dan `offset` (bawaan 0). Daftar lain mengembalikan semua data.

## 03 Permintaan

### Masuk

```json
{ "tenant_slug": "example-isp", "email": "admin@example.net", "password": "..." }
```

### Membuat data

| Endpoint | Wajib | Opsional |
|---|---|---|
| `POST /plans` | `name`, `mikrotik_profile`; `dpp_amount` ≥ 0 (bawaan 0) | `isolir_profile` (`ISOLIR`), `billing_cycle_days` (30) |
| `POST /routers` | `name`, `host`, `username`, `secret` | `api_port` (8728) |
| `POST /olts` | `name`, `vendor` (`ZTE_C320` atau `CDATA`), `host`, `username`, `secret` | `port` (23) |
| `POST /acs/endpoints` | `name`, `base_url`, dan `secret` atau `auth_required: false` | |
| `POST /customers` | `code`, `full_name`, `phone_e164`, `pppoe_username`, `router_id`, `plan_id` | `due_day` 1 sampai 28 (1) |
| `POST /invoices` | `customer_id` | `period_start`, `period_end`, `due_date` sebagai `YYYY-MM-DD` |
| `POST /invoices/{id}/credit-note` | `amount` lebih dari 0, `reason` | |
| `PUT .../secret` | `secret` | |
| `POST /kml/link-budget` | `distance_km` (bawaan 0) | `wavelength_nm` (1310 atau 1550), `splitter_ratio` (`none`, `1:2` sampai `1:64`), `splice_count`, `connector_count` |
| `POST /kml/routes` | berkas `file` | `name`, lalu field yang sama dengan link budget selain `distance_km` |

- `secret` berisi 1 sampai 1024 byte tanpa karakter kontrol. Nilainya hanya bisa ditulis dan tidak pernah dikembalikan.
- Field lama `secret_ref` ditolak dengan `400`.
- Tanpa tanggal, invoice memakai bulan berjalan dalam UTC dan `due_day` pelanggan.

### Contoh

```json
POST /api/v1/customers
{
  "code": "CUST-001",
  "full_name": "Pelanggan Contoh",
  "phone_e164": "628000000000",
  "pppoe_username": "cust001",
  "router_id": "rtr_contoh",
  "plan_id": "pln_contoh",
  "due_day": 10
}
```

### Webhook Xendit

Header `X-Callback-Token` wajib. `X-Callback-Timestamp` opsional, dan bila dikirim harus dalam rentang 5 menit. Isinya `id`, `external_id` (id atau nomor invoice), `status`, `amount`, dan `paid_at`.

Kabar yang sama dijawab `200` dengan `already_processed`. Kontrak ini berubah di V0.4, yaitu syarat S5 di [SECURITY](SECURITY.md).

## 04 Jawaban berhasil

Daftar memakai `items`. Daftar berpaginasi juga mengembalikan `limit` dan `offset`.

```json
200 GET /api/v1/invoices?limit=1
{
  "items": [
    {
      "id": "inv_contoh",
      "customer_id": "cst_contoh",
      "invoice_number": "INV-202701-a1b2c3",
      "period_start": "2027-01-01",
      "period_end": "2027-01-31",
      "due_date": "2027-01-10",
      "dpp_amount": 200000,
      "ppn_rate_bps": 1100,
      "ppn_amount": 22000,
      "total_amount": 222000,
      "status": "UNPAID",
      "payment_url": "",
      "paid_at": "",
      "created_at": "2027-01-01T02:00:00Z"
    }
  ],
  "limit": 1,
  "offset": 0
}
```

| Endpoint | Jawaban |
|---|---|
| Masuk | `token`, `tenant_id`, `role` |
| Isolir dan buka isolir | `202` dengan `status: "queued"`, `action`, `job_id`, `cust_id` |
| Reboot CPE | `202` dengan `status: "reboot_sent"`, `customer_id`, `device_id` |
| Isi kredensial | `id`, `secret_status`, `secret_rotated_at` |
| Daftar perangkat | Data perangkat, `secret_status` (`terisi`, `perlu_diisi`, `tidak_perlu`), dan `secret_rotated_at` |
| Redaman pelanggan | `diagnosis`, serta `cpe` dan `olt` yang masing-masing punya `status` dan `data` |
| Triage OLT | `read_only`, `summary`, `sop_counts`, `incidents`, `onus` |
| Unggah KML | `201` dengan `route` dan `link_budget` |

- `diagnosis`: `OPTICAL_LOS`, `OPTICAL_CRITICAL`, `OPTICAL_WARNING`, `OPTICAL_HEALTHY`, atau `NO_SIGNAL_DATA`.
- `status` sumber: `ok`, `not_configured`, `needs_secret`, `not_found`, atau `unavailable`.
- Batas redaman terima: −24 dBm ke atas kuat, di antara −27 dan −24 peringatan, −27 ke bawah kritis.
- Batas link budget: di atas 24 dB `WARNING`, di atas 28 dB `CRITICAL`.

`202` berarti diterima, bukan selesai. Status akhir pekerjaan belum bisa dibaca per `job_id`. Yang tersedia baru jumlahnya di ringkasan.

## 05 Kode status

| Kode | Arti |
|---|---|
| 200 | Berhasil |
| 201 | Data dibuat |
| 202 | Masuk antrean atau perintah terkirim |
| 400 | Masukan tidak sah |
| 401 | Token tidak ada, salah, atau kedaluwarsa |
| 403 | Peran tidak boleh, atau router dan paket bukan milik tenant |
| 404 | Tidak ada, atau milik tenant lain |
| 409 | Kode pelanggan atau akun PPPoE sudah dipakai |
| 413 | Berkas melebihi 5 MB |
| 422 | Perangkat belum siap: tidak aktif, belum diatur, atau `needs_secret` |
| 429 | Reboot terlalu sering |
| 500 | Kesalahan server |
| 502 | Perangkat luar gagal menjawab |
| 503 | Database tidak tersedia, perangkat sedang diputus sementara, atau kunci server belum diatur |

## 06 Format galat

Semua galat API memakai satu bentuk:

```json
{ "error": "customer not found" }
```

Teksnya untuk manusia dan bisa berubah. Klien mengambil keputusan dari kode status. Satu pengecualian adalah awalan `needs_secret:` pada `422`.

**Usulan, perlu SPEC:** tambahkan `code` yang tetap, misalnya `{"error": "...", "code": "customer_not_found"}`, dan seragamkan teksnya ke Bahasa Indonesia. Field `error` dipertahankan supaya klien lama tetap jalan.

## Rencana API

| Metode dan alamat | Peran | Tahap |
|---|---|---|
| Field `egress_status` pada daftar perangkat, dan `422` berawalan `alamat_ditolak:` | | V0.3, dalam tinjauan |
| `POST /api/v1/billing/runs` membuat pratinjau | ADMIN | V2 |
| `GET /api/v1/billing/runs/{id}` | ADMIN, OPERATOR | V2 |
| `POST /api/v1/billing/runs/{id}/confirm` | ADMIN | V2 |
| `GET /api/v1/isolation/candidates` | ADMIN, OPERATOR | V3 |
| `POST /api/v1/subscriptions/{id}/holds` | ADMIN | V3 |
| `GET /api/v1/tax/coretax.xml?period=YYYY-MM` | ADMIN | V4 |
| `POST /api/v1/bank-imports` | ADMIN | V4 |

`confirm` aman diulang: panggilan kedua mengembalikan hasil yang sama.

**Coretax.** Rancangan awal: berkas XML faktur massal, satu penjual per berkas, diunggah manual oleh tenant. Format, kode transaksi, dan cara membulatkan DPP nilai lain harus dicocokkan dengan dokumen resmi DJP saat V4 dimulai. Bagian ini belum diverifikasi.
