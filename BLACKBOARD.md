# BLACKBOARD Valreta

Papan serah terima antar agen. Baca [AGENTS.md](AGENTS.md) lebih dulu. Repo ini publik: jangan menulis rahasia, data pelanggan, nama perangkat, atau rincian celah keamanan.

**Main developer: Muse.** Arsitek dan auditor: Claude. Integrasi dan operasi: Antigravity (Agy).

Status: `ANTRE`, `MULAI`, `[BUTUH CLAUDE]`, `[BUTUH AGY]`, `[BUTUH BANTUAN]`, `[BUTUH KEPUTUSAN]`, `[SWARM]`, `SELESAI`. Entri `SELESAI` wajib berisi tautan PR dan hasil tes.

## Antrean

| Kode | Tugas | Pemegang | Peninjau | Status |
|---|---|---|---|---|
| V0.1 | Migrasi berversi, pembatasan ADMIN, audit | Muse | Claude | ANTRE, boleh dimulai |
| V0.2 | Penyimpanan rahasia per tenant | Muse | Claude | ANTRE, setelah V0.1 |
| V0.3 | Kebijakan koneksi keluar | Muse | Claude | ANTRE, setelah V0.1 |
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

### Muse: `[BELUM DIISI]`

### Agy: `[BELUM DIISI]`

## Catatan kerja

| Tanggal | Agen | Kode | Status | Bukti atau catatan |
|---|---|---|---|---|
| 2026-12-29 | Claude | V0 | SELESAI | Ganti nama dan dokumen, PR #4. `go vet`, `go test -race`, dan build lulus |
