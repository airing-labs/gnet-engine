# ARCHITECTURE

## 01 Gambaran sistem

Satu proses Go melayani API, halaman web, dan pekerjaan latar. Semua data ada di satu berkas SQLite.

```mermaid
flowchart LR
    B[Browser operator] --> H[httpapi]
    X[Xendit] -->|webhook| H
    H --> D[(SQLite WAL)]
    W[worker, tiap 5 detik] --> D
    W -->|REST| M[Router MikroTik]
    W -->|HTTP| N[Gateway WhatsApp]
    H -->|NBI| G[GenieACS]
    H -->|Telnet, baca saja| O[OLT]
    L[Litestream] --> D
    L --> S[(Penyimpanan S3)]
```

- **API** menulis perubahan dan pekerjaan antrean dalam satu transaksi.
- **Worker** mengambil pekerjaan itu dan menghubungi router atau WhatsApp.
- **Diagnosis** GenieACS dan OLT dibaca langsung saat diminta, tidak lewat antrean.

## 02 Teknologi

| Bagian | Pilihan | Alasan |
|---|---|---|
| Backend | Go 1.25, `net/http` | Sudah dipakai, satu binary |
| Database | SQLite WAL, `modernc.org/sqlite` | Tanpa server terpisah dan tanpa CGO saat build rilis |
| Frontend | SvelteKit 2 dan Svelte 5, statis, ditanam di binary | Sudah dipakai |
| Pekerjaan latar | Outbox di SQLite dan `internal/worker` | Tahan restart, tidak perlu Redis |
| Router | REST API RouterOS lewat `internal/mikrotik` | Sudah dipakai |
| OLT | `github.com/airing-labs/fiberdoctor` | Parser dipakai bersama proyek lain |
| Pembayaran | Xendit lebih dulu, di balik satu antarmuka (V0.4) | Penyedia kedua ditambah saat ada tenant yang butuh |
| WhatsApp | Gateway HTTP lewat `internal/notify` | Sudah dipakai |
| Enkripsi rahasia | `crypto/aes` dan `crypto/cipher`, AES-256-GCM | Standard library cukup |
| XML Coretax | `encoding/xml` (V4) | Standard library cukup |
| Backup | Litestream | Template sudah ada, uji pemulihan belum |

**Ditolak untuk sekarang**

- **Redis atau message broker:** outbox SQLite cukup.
- **ORM:** SQL langsung lebih mudah diaudit.
- **Microservice:** batas modul cukup lewat package Go.
- **Postgres:** ditinjau bila latensi tulis, ukuran data, atau kontrak tenant menuntutnya. Angka pemicunya ditetapkan dari hasil ukur V0.
- **RADIUS buatan sendiri:** menunggu keputusan khusus. Login pelanggan tidak boleh bergantung pada satu server Valreta.

## 03 Perjalanan satu permintaan

**Permintaan operator**

1. `LoggingMiddleware` mencatat metode, alamat, status, dan durasi. Header dan nilai query tidak dicatat.
2. `RequireAuth` memeriksa token dan mengambil `tenant_id` serta peran.
3. `RequireRole` mencocokkan peran dengan `routeTable`, sebelum isi permintaan dibaca.
4. Handler memvalidasi masukan. Field JSON yang tidak dikenal ditolak dan ukurannya dibatasi 1 MiB.
5. Handler membaca lewat koneksi `Reader` atau menulis lewat `WithWriteTx`, selalu dengan `tenant_id` dari token.
6. Aksi penting menulis audit dalam transaksi yang sama.
7. Jawaban dikirim sebagai JSON dengan bentuk di [API-DOCUMENTATION](API-DOCUMENTATION.md).

**Isolir pelanggan**

1. API mengubah status pelanggan dan menambah pekerjaan router serta pesan, dalam satu transaksi.
2. API menjawab `202` dengan `job_id`. Router belum tentu sudah berubah.
3. Worker memeriksa lagi status pelanggan. Pekerjaan yang sudah tidak sesuai ditutup tanpa menghubungi router.
4. Worker membuka kredensial router, mengubah profil PPPoE, lalu memutus sesi aktif.
5. Pekerjaan menjadi `DONE`, atau dijadwalkan ulang bila gagal.

**Pembayaran**

1. Webhook memeriksa token, lalu mencari invoice.
2. Kejadian pembayaran disimpan dengan kunci unik. Kabar yang sama dijawab `already_processed`.
3. Invoice menjadi `PAID`, lalu pekerjaan buka isolir dan kuitansi masuk antrean dalam transaksi yang sama.

## 04 Susunan folder

```text
cmd/valreta/        titik masuk server dan perintah secret
internal/
  httpapi/          rute, middleware, dan handler
  auth/             kata sandi, token, dan pembuat id
  config/           pembacaan dan pemeriksaan VALRETA_*
  db/               koneksi SQLite dan migrations/
  audit/            catatan append-only dengan allowlist
  secret/           enkripsi kredensial dan putaran kunci
  billing/          PPN dan nomor invoice
  worker/           antrean router dan WhatsApp
  circuit/          pemutus arus per perangkat
  mikrotik/ notify/ genieacs/ olt/    penghubung ke luar
  kml/              rute fiber dan link budget
  web/dist/         hasil build frontend yang ditanam
web/src/            sumber SvelteKit
deploy/             systemd, Litestream, dan contoh env
docs/               dokumen ini, dan specs/ per paket
```

**Rencana package**

| Package | Isi | Tahap |
|---|---|---|
| `internal/egress` | Pemeriksaan alamat tujuan koneksi keluar | V0.3, dalam tinjauan |
| `internal/subscriber` | Pelanggan, lokasi, layanan | V1 |
| `internal/billing` (diperluas) | Periode, prorata, penerbitan, pengingat | V2 |
| `internal/isolation` | Aturan isolir dan pengecualian | V3 |
| `internal/tax`, `internal/bankimport` | Coretax dan mutasi | V4 |
| `internal/portal` | API portal | V5 |

## 05 Aturan ketergantungan

1. `web/` hanya berbicara lewat API. Tidak ada aturan uang di frontend.
2. Rumus uang hanya di `internal/billing`. Handler dan worker memanggilnya, tidak menulis ulang.
3. `internal/billing` dan `internal/kml` tidak mengimpor `httpapi`, `db`, atau penghubung luar.
4. Penghubung luar (`mikrotik`, `notify`, `genieacs`, `olt`) tidak mengakses database. Kredensial diberikan pemanggil.
5. Semua penulisan database lewat `Store.WithWriteTx` atau `Store.ExecWrite`.
6. Kredensial hanya dibuka oleh `internal/secret`, sesaat sebelum dipakai.
7. Rute baru didaftarkan di `routeTable` beserta perannya. Tes menolak rute tulis tanpa peran.
8. Integrasi OLT hanya membaca.

### Aturan hitung dan isolir

Berlaku untuk V2 dan seterusnya, kecuali PPN dan penguncian tarif yang sudah ada.

- Uang disimpan sebagai bilangan bulat rupiah. Tidak ada `float`.
- PPN: `(DPP × tarif_bps + 5000) ÷ 10000`, dibulatkan setengah ke atas, lewat `ComputePPN`.
- Prorata: `DPP = bulatkan(harga × hari aktif ÷ hari dalam periode)`, setengah ke atas, lalu PPN.
- Harga dan tarif PPN dikunci saat invoice terbit.
- Sisa tagihan = total dikurangi seluruh credit note. Pembayaran dibandingkan dengan sisa ini.
- Layanan diisolir hanya bila sisa tagihan lebih dari nol, lewat masa tenggang, dan tidak ada pengecualian aktif.
- Pembayaran membuka isolir hanya bila statusnya benar-benar berubah menjadi lunas, layanan sedang terisolir karena tunggakan, dan tidak ada tunggakan lain yang memenuhi syarat isolir.
- Pesan dan aksi router dibuat dalam transaksi yang sama dengan perubahan status.

Contoh: harga Rp300.000, aktif 10 dari 30 hari, tarif 11%. DPP Rp100.000, PPN Rp11.000, total Rp111.000.

## 06 Penanganan kegagalan

| Kegagalan | Perilaku |
|---|---|
| Router atau WhatsApp gagal | Dicoba sampai 5 kali. Jeda 20, 40, 80, lalu 160 detik. Setelah itu `FAILED` |
| Kredensial router belum siap | Pekerjaan ditahan tanpa mengurangi jatah percobaan |
| Kredensial tidak bisa dibuka | Ditunda 5 menit, tercatat di log, koneksi tidak dibuka |
| Perangkat gagal 3 kali berturut-turut | Panggilan berikutnya langsung ditolak selama 30 detik |
| GenieACS lambat | Batas 5 detik. Permintaan yang sama digabung dan hasilnya disimpan 30 detik |
| OLT lambat | Batas 10 detik |
| Satu sumber diagnosis mati | Sumber lain tetap ditampilkan dengan status masing-masing |
| Klien putus saat reboot CPE | Perintah dan auditnya tetap diselesaikan |
| Konfigurasi, migrasi, atau kunci salah | Server menolak hidup dan menyebut nama pengaturannya |
| Server dimatikan | Diberi 10 detik untuk menyelesaikan permintaan. Antrean dilanjutkan saat hidup lagi |

Worker memakai model minimal sekali. Aksi ke router harus aman bila dijalankan dua kali. Pesan WhatsApp bisa terkirim dua kali bila server mati tepat setelah mengirim dan sebelum mencatat hasilnya.

## Batas sumber daya

Template systemd membatasi memori 512 MB dan CPU 15%. Uji K3 di [PRODUCT-REQUIREMENTS](PRODUCT-REQUIREMENTS.md) dijalankan dalam batas itu. Valreta berjalan sebagai satu proses per database, tidak sebagai beberapa salinan.
