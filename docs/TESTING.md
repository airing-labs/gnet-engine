# TESTING

## 01 Strategi

| Jenis | Yang diuji | Alat | Keadaan |
|---|---|---|---|
| Unit | Rumus, parser, enkripsi, migrasi | `go test` | Sudah ada |
| Integrasi | API dengan SQLite sementara dan perangkat tiruan | `go test`, `httptest` | Sudah ada |
| Ujung ke ujung | Alur layar utama di browser | Alat dipilih lewat SPEC | Belum ada |
| Lab | Router dan OLT uji | Dikerjakan Agy | Belum ada |

Tes ditulis lebih dulu dan harus gagal sebelum kodenya dibuat. Tes tidak menghubungi perangkat atau layanan nyata, dan memakai data sintetis serta alamat RFC 5737.

## 02 Yang diuji

**Backend, setiap endpoint**

- Berhasil dengan masukan benar
- Ditolak tanpa token, dengan peran yang salah, dan dengan masukan salah
- Tenant A tidak bisa membaca atau mengubah milik tenant B
- Permintaan ulang tidak menggandakan hasil
- Audit tertulis, dan perubahan batal bila audit gagal

**Uang**

- Pembulatan PPN dan prorata, termasuk nilai nol dan nilai tepat di tengah
- Bulan 28, 29, 30, 31 hari, dan pergantian tahun dalam WIB
- Jumlah bayar kurang, lebih, dan ganda

**Pekerjaan latar**

- Gagal lalu dicoba lagi, sampai batas percobaan
- Proses mati di tengah jalan
- Satu tenant yang bermasalah tidak menahan tenant lain

**Frontend**

- Keadaan memuat, kosong, gagal, dan sebagian gagal
- Validasi form dan tombol yang terkunci saat proses berjalan
- Lebar 360 px dan pemakaian dengan keyboard

## 03 Skenario

**Sudah ada**

| Kasus | Hasil yang diharapkan | Tes |
|---|---|---|
| OPERATOR memanggil endpoint ADMIN | `403` | `TestV01OperatorRejectedAdminEndpoints` |
| Rute tulis tanpa peran | Tes gagal | `TestV01AllNonGetRoutesDeclareRoles` |
| Pelanggan dengan router tenant lain | Ditolak | `TestAT07_MultiTenantIsolation` |
| Tarif PPN berubah setelah invoice terbit | Invoice lama tetap | `TestAT02_AT03_TaxSnapshotAndAppendOnlyCreditNote` |
| Webhook yang sama dikirim dua kali | Satu pembayaran | `TestAT04_AT05_XenditWebhookSecurityAndIdempotency` |
| Router gagal | Dicoba lagi, lalu `FAILED` | `TestWorkerOutboxSuccessAndRetryFailure` |
| Kredensial belum siap | Pekerjaan ditahan, tenant lain jalan | `TestV02WorkerHeldDoesNotBlockOtherTenant` |
| Migrasi lama diubah | Server menolak hidup | `TestMigrateChecksumChangedAndNewerVersionRejected` |
| Audit diubah atau dihapus | Ditolak database | `TestAuditAppendOnlyTriggers` |

**Wajib untuk tahap berikutnya**

| Kasus | Hasil yang diharapkan | Tahap |
|---|---|---|
| Kabar pembayaran ganda, terlambat, atau urutannya salah | Status akhir benar, tidak ada uang ganda | V0.4 |
| **Terbitkan** ditekan dua kali | Jumlah invoice tetap (K1) | V2 |
| Server mati di tengah penerbitan | Sisanya dilanjutkan tanpa ganda | V2 |
| Aktif 10 dari 30 hari, harga Rp300.000, tarif 11% | DPP 100.000, PPN 11.000, total 111.000 | V2 |
| Bayar saat isolir masih mengantre | Isolir dibatalkan | V3 |
| Calon isolir melewati batas aman | Semua berhenti, menunggu persetujuan | V3 |
| Pelanggan dengan janji bayar | Tidak terisolir | V3 |

## 04 Hasil yang diperiksa

Setiap tes integrasi memeriksa tiga hal, bukan hanya kode status:

1. Kode status dan isi jawaban, termasuk bentuk galat di [API-DOCUMENTATION](API-DOCUMENTATION.md).
2. Perubahan di database: baris yang bertambah, berubah, dan yang harus tetap.
3. Akibat keluar: pekerjaan antrean, panggilan ke perangkat tiruan, dan catatan audit.

Untuk kasus yang ditolak, tes membuktikan database tidak berubah dan perangkat tidak dihubungi. Tes juga memastikan rahasia tidak muncul di jawaban, log, `last_error`, atau audit.

## 05 Regresi

- Setiap bug yang diperbaiki punya tes yang gagal sebelum perbaikan.
- Migrasi baru diuji di database kosong dan di database versi rilis sebelumnya yang berisi data.
- Tes yang kadang gagal diperbaiki penyebabnya, tidak dilewati.
- Sebelum rilis: masuk, tambah pelanggan, terbitkan invoice, terima pembayaran uji, isolir, dan buka isolir dicoba di lab.

## Perintah

```bash
cd web && npm ci && npm run build && cd ..   # bila web/ berubah
gofmt -l .                                   # harus kosong
go vet ./...
CGO_ENABLED=1 go test -race -count=1 ./...   # butuh gcc
```

Satu package: `go test ./internal/billing/`. Satu tes: `go test -run TestAT07 ./internal/httpapi/`. CI menjalankan build web, vet, tes race, dan build binary pada setiap PR.
