# 03 Tech Stack

Pertahankan yang ada. Versi berikutnya tidak membutuhkan teknologi server baru.

| Bagian | Pilihan | Alasan |
|---|---|---|
| Backend | Go, `net/http` | Sudah dipakai, satu binary |
| Database | SQLite WAL, `modernc.org/sqlite` | Tanpa server terpisah dan tanpa CGO saat build rilis |
| Frontend | SvelteKit statis, ditanam di binary | Sudah dipakai |
| Pekerjaan latar | Outbox di SQLite dan `internal/worker` | Tahan restart, tidak perlu Redis |
| Router | REST API RouterOS lewat `internal/mikrotik` | Sudah dipakai |
| Pembayaran | Xendit lebih dulu, di balik satu antarmuka | Penyedia kedua ditambah saat ada tenant yang butuh |
| WhatsApp | Gateway HTTP lewat `internal/notify` | Sudah dipakai |
| Enkripsi rahasia | `crypto/aes` dan `crypto/cipher`, AES-256-GCM | Standard library cukup |
| XML Coretax | `encoding/xml` | Standard library cukup |
| Backup | Litestream | Template sudah ada, uji pemulihan belum |

## Ditolak untuk sekarang

- **Redis atau message broker:** outbox SQLite cukup.
- **ORM:** SQL langsung lebih mudah diaudit.
- **Microservice:** batas modul cukup lewat package Go.
- **Postgres:** ditinjau bila latensi tulis, ukuran data, atau kontrak tenant menuntutnya. Angka pemicunya ditetapkan dari hasil ukur V0.
- **RADIUS buatan sendiri:** menunggu keputusan khusus. Login pelanggan tidak boleh bergantung pada satu server Valreta.

## Batas sumber daya

Template systemd membatasi memori 512 MB dan CPU 15%. Uji K3 di [PRD](01_PRD.md) dijalankan dalam batas itu.
