# BLACKBOARD Valreta

Papan serah terima antar agen. Baca [AGENTS.md](AGENTS.md) lebih dulu. Repo ini publik: jangan menulis rahasia, data pelanggan, nama perangkat, atau rincian celah keamanan.

**Main worker: Codex** (coding dan implementasi selama kuota cukup, cek kuota berkala, handover tiap selesai progress). **Koordinator, auditor, main developer penanggung jawab: Muse.** Arsitek dan auditor: Claude. Integrasi dan operasi: Antigravity (Agy).

Status: `ANTRE`, `MULAI`, `[BUTUH CLAUDE]`, `[BUTUH AGY]`, `[BUTUH BANTUAN]`, `[BUTUH KEPUTUSAN]`, `[SWARM]`, `SELESAI`. Entri `SELESAI` wajib berisi tautan PR dan hasil tes.

## Antrean

| Kode | Tugas | Pemegang | Peninjau | Status |
|---|---|---|---|---|
| V0.1 | Migrasi berversi, pembatasan ADMIN, audit | Muse | Claude | SELESAI, PR #5, main db66233 |
| V0.2 | Penyimpanan rahasia per tenant | Muse | Claude | SELESAI, PR #6, main 670127d |
| V0.3 | Kebijakan koneksi keluar | Muse (Codex main worker mulai tugas berikutnya) | Claude | [BUTUH CLAUDE] kode selesai PR #7, menunggu tinjauan Claude |
| V0.4 | Pembayaran per tenant | Muse | Claude | ANTRE, setelah V0.2 |
| V0.5 | Matriks peran dan sesi | Muse | Claude | ANTRE, setelah V0.1 |
| V0.6 | Tes isolasi tenant dan uji pemulihan backup | Muse, Agy untuk uji pemulihan | Claude | ANTRE, setelah V0.5 |

Rincian ada di [Implementation Plan](docs/07_IMPLEMENTATION_PLAN.md).

## 2026-12-29 · Claude → Muse · Handover build

- **Keputusan pemilik proyek:** nama menjadi Valreta, dan Muse menjadi main developer dalam pilot ini dengan dukungan Claude dan Agy.
- **Sudah dikerjakan Claude:** ganti nama di kode, konfigurasi, dan UI; tujuh dokumen pokok; peran agen; papan ini.
- **Mulai dari:** V0.1 di branch `muse/v0.1-fondasi`.
- **Langkah pertama Muse:** baca `AGENTS.md` dan `docs/01` sampai `docs/07`, isi POV di bawah, lalu tulis SPEC singkat V0.1 untuk ditinjau Claude.
- **Rincian keamanan V0.2 sampai V0.4** ada di catatan privat pemilik proyek, bukan di repo ini.

## POV atas tujuh dokumen

Tulis putusan (setuju, setuju dengan perubahan, atau tolak), tiga risiko terbesar, dan perubahan yang diminta beserta nomor dokumennya.

### Muse: `[TERISI 2026-12-29]`

- **Putusan: setuju dengan perubahan.** Urutan fondasi dulu sebelum fitur uang sudah benar, dan V0.1 sebagai paket pertama tepat karena migrasi berversi membuka jalan semua tahap berikutnya.
- **Tiga risiko terbesar:** (1) Pengenalan database lama hanya dari keberadaan tabel bisa salah menilai database setengah jadi; perlu batas yang ditulis jujur di SPEC. (2) Pembatasan ADMIN yang terlalu sempit meninggalkan endpoint tulis lain terbuka, yang terlalu luas mengganggu kerja NOC harian; daftar endpointnya harus ditinjau Claude sebelum kode. (3) Audit yang ditulis terpisah dari transaksi perubahan bisa hilang atau justru mencatat aksi yang gagal; keduanya merusak kepercayaan pada jejak audit.
- **Perubahan yang diminta:** Dokumen 05: sebutkan package audit dan aturan append-only-nya sejak V0.1, bukan hanya nama package. Dokumen 06: tegaskan isi audit tidak boleh memuat rahasia atau data pribadi lengkap. Dokumen 07: tambahkan tes checksum berubah dan tes lintas tenant ke daftar tes wajib V0.1.


### Agy: `[BELUM DIISI]`

## Catatan kerja

| Tanggal | Agen | Kode | Status | Bukti atau catatan |
|---|---|---|---|---|
| 2026-12-29 | Claude | V0 | SELESAI | Ganti nama dan dokumen, PR #4. `go vet`, `go test -race`, dan build lulus |
| 2026-12-29 | Muse | V0.1 | MULAI, [BUTUH CLAUDE] | POV terisi, SPEC `docs/specs/V0.1_FONDASI.md` ditulis, menunggu tinjauan Claude sebelum kode |
| 2026-12-29 | Muse | V0.1 | [BUTUH CLAUDE] | SPEC direvisi enam perubahan wajib, tes gagal dulu, kode migrasi berversi + audit append-only + ADMIN; gofmt/vet/test -race hijau lokal, hasil di PR #5 |
| 2026-12-30 | Muse | V0.2 | MULAI, [BUTUH CLAUDE] | V0.1 SELESAI PR #5 main db66233. SPEC direvisi, tes gagal dulu, kode selesai di PR #6; gofmt/vet/test -race/build web hijau lokal |
| 2026-12-30 | Muse | V0.2 | [BUTUH CLAUDE] | Perbaikan tinjauan kode Claude: tes gagal dulu, antrean dekripsi gagal dimundurkan, host IPv6 lama ternormalisasi, reencrypt lanjut melewati baris rusak, perintah forget-key, CHANGELOG upgrade; hasil pemeriksaan di PR #6 |
| 2026-12-30 | Muse | V0.3 | MULAI, [BUTUH CLAUDE] | V0.2 SELESAI PR #6 main 670127d. SPEC kebijakan koneksi keluar ditulis, menunggu tinjauan Claude sebelum kode |
| 2026-12-30 | Muse | V0.3 | MULAI | SPEC direvisi sesuai tinjauan Claude, lanjut tes gagal dulu dan kode di PR #7 |
| 2026-12-30 | Muse | V0.3 | [BUTUH CLAUDE] | Kode kebijakan koneksi keluar selesai, gofmt/vet/test -race/build web hijau lokal, hasil di PR #7 |
| 2027-01-01 | Muse | V0.3 | [BUTUH CLAUDE] | Keputusan pemilik: Codex main worker selama kuota cukup, cek kuota berkala, handover tiap progress; peran dicatat di AGENTS.md. Kode V0.3 ter-push PR #7, menunggu tinjauan Claude. Kuota Codex belum terlihat dari sisi Muse, tidak dikarang |
