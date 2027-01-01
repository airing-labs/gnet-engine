# Dokumen Valreta

Susunannya mengikuti panduan *10 Markdown Files Every AI Developer Should Know*. Baca dari atas.

| Urutan | Dokumen | Menjawab |
|---|---|---|
| 0 | [PHILOSOPHY](PHILOSOPHY.md) | Arti nama, prinsip, dan cara memilih (pelengkap) |
| 1 | [PRODUCT-REQUIREMENTS](PRODUCT-REQUIREMENTS.md) | Untuk siapa, apa yang dibuat, dan kapan dianggap selesai |
| 2 | [APP-FLOW](APP-FLOW.md) | Langkah pengguna dan keadaan khusus (pelengkap) |
| 3 | [DESIGN-SYSTEM](DESIGN-SYSTEM.md) | Warna, komponen, halaman, dan teks layar |
| 4 | [ARCHITECTURE](ARCHITECTURE.md) | Bagian sistem, aturan modul, dan rumus uang |
| 5 | [DATABASE-SCHEMA](DATABASE-SCHEMA.md) | Tabel, relasi, dan perilaku hapus |
| 6 | [API-DOCUMENTATION](API-DOCUMENTATION.md) | Endpoint, permintaan, jawaban, dan galat |
| 7 | [SECURITY](SECURITY.md) | Syarat keamanan dan daftar periksa |
| 8 | [TESTING](TESTING.md) | Yang diuji dan hasil yang diharapkan |
| 9 | [DEPLOYMENT](DEPLOYMENT.md) | Konfigurasi, rilis, dan rollback |
| 10 | [IMPLEMENTATION-PLAN](IMPLEMENTATION-PLAN.md) | Urutan kerja dan keputusan terbuka (pelengkap) |

Dua berkas lain ada di root: [AGENTS.md](../AGENTS.md) untuk semua agen dan [CLAUDE.md](../CLAUDE.md) untuk Claude. Status kerja ada di [BLACKBOARD.md](../BLACKBOARD.md). SPEC tiap paket ada di [`specs/`](specs/).

## Aturan

- Bila dua dokumen bertentangan, urutan yang lebih kecil menang sampai Claude merapikannya. Untuk hal yang sudah ada, kode dan migrasi yang benar.
- Dokumen diperbarui dalam PR yang sama dengan kodenya.
- **Sudah ada** berarti terbaca di kode `main`. **Rencana** berarti belum dibuat.

## Nama lama

| Lama | Sekarang |
|---|---|
| `01_PRD` | PRODUCT-REQUIREMENTS |
| `02_APP_FLOW` | APP-FLOW |
| `03_TECH_STACK` | ARCHITECTURE bagian 02 |
| `04_FRONTEND_GUIDELINES` | DESIGN-SYSTEM |
| `05_BACKEND_STRUCTURE` | ARCHITECTURE, DATABASE-SCHEMA, dan API-DOCUMENTATION |
| `06_SECURITY` | SECURITY |
| `07_IMPLEMENTATION_PLAN` | IMPLEMENTATION-PLAN |

`06_SECURITY.md` dan `07_IMPLEMENTATION_PLAN.md` tinggal penunjuk, supaya tautan di papan dan PR yang sedang berjalan tidak putus. Keduanya diarsipkan setelah semua tautan diperbarui.
