# DEPLOYMENT

Rilis dan pemasangan dikerjakan Agy setelah izin pemilik proyek. Agen lain tidak menyentuh server produksi.

## 01 Lingkungan

| Lingkungan | Tujuan | Data |
|---|---|---|
| Lokal | Menulis kode dan tes | Sintetis |
| Lab | Uji router, OLT, dan upgrade dari versi lama | Sintetis, perangkat uji |
| Produksi | Pengguna nyata | Nyata, tidak disalin ke lingkungan lain |

Template produksi: satu server Linux, systemd, satu berkas SQLite, dan Litestream untuk backup.

## 02 Konfigurasi

| Variabel | Bawaan | Keterangan |
|---|---|---|
| `VALRETA_ENV` | `development` | Isi `production` di server. Ini mengaktifkan pemeriksaan rahasia wajib |
| `VALRETA_ADDR` | `:8088` | Di produksi pakai `127.0.0.1:8088` di belakang reverse proxy |
| `VALRETA_DB_PATH` | `./valreta.db` | Di produksi `/var/lib/valreta/valreta.db` |
| `VALRETA_JWT_SECRET` | | Wajib di produksi, minimal 32 karakter acak |
| `VALRETA_SECRET_KEYS` | | Wajib di produksi. Kunci base64 32 byte, yang aktif paling depan |
| `VALRETA_XENDIT_CALLBACK_TOKEN` | | Kosong berarti webhook menolak semua kabar. Minimal 16 karakter |
| `VALRETA_WA_API_URL` | `https://api.fonnte.com` | Gateway WhatsApp |
| `VALRETA_WA_API_TOKEN` | | Kosong berarti pesan gagal terkirim. Minimal 16 karakter |
| `VALRETA_MIKROTIK_SCHEME` | `https` | `http` hanya untuk lab |
| `VALRETA_DISABLE_WORKERS` | `0` | `1` menghentikan antrean router dan WhatsApp |

- Contoh ada di [`deploy/env.example`](../deploy/env.example). Salin ke `/etc/valreta/env` dengan izin `0600`.
- Kredensial Litestream ada di berkas terpisah, [`deploy/litestream.env.example`](../deploy/litestream.env.example).
- Nilai contoh, kosong, atau terlalu pendek membuat server menolak hidup.
- Variabel lama `GNET_*` juga ditolak.
- Rahasia disimpan di luar kode. Buat dengan `openssl rand -base64 32`.

## 03 Build

```bash
cd web && npm ci && npm run build && cd ..
go vet ./...
CGO_ENABLED=1 go test -race -count=1 ./...
make build-linux          # menghasilkan valreta-linux-amd64
sha256sum valreta-linux-amd64
```

Frontend dibangun lebih dulu karena ditanam di binary.

## 04 Alur rilis

1. PR ditinjau dan di-merge setelah CI hijau.
2. Agy membangun binary dari commit di `main` dan mencatat checksum-nya.
3. Binary diuji di lab, termasuk upgrade dari versi produksi saat ini.
4. Pemilik proyek memberi izin produksi, lengkap dengan jam dan langkah rollback.
5. Simpan binary lama, database, berkas env, dan cadangan kunci.
6. Hentikan layanan, ganti binary, lalu hidupkan layanan.
7. Lakukan pemeriksaan di bagian 06.

Catatan upgrade per versi ada di [CHANGELOG](../CHANGELOG.md). V0.2, V0.3, dan V0.4 dirilis bersama.

## 05 Migrasi database

Migrasi berjalan sendiri saat server hidup. Karena itu backup dibuat **sebelum** binary baru dijalankan.

```bash
make backup DB_PATH=/var/lib/valreta/valreta.db
make restore-test          # memeriksa keutuhan berkas backup terakhir
```

- `make restore-test` hanya memeriksa keutuhan berkas. Sebelum upgrade besar, pulihkan backup di lab dan jalankan binary di atasnya.
- Setiap migrasi berjalan dalam satu transaksi. Bila gagal, perubahannya dibatalkan dan server tidak hidup.
- Server menolak database yang lebih baru daripada binary.
- Tidak ada migrasi turun otomatis.

**Putaran kunci:** taruh kunci baru di depan, pertahankan kunci lama, mulai ulang, lalu jalankan `valreta secret reencrypt`. Kunci lama dibuang setelah proses selesai dan backup lama kedaluwarsa. Bila kunci hilang selamanya, `valreta secret forget-key <key_id>` menghapus kredensial terkait agar ADMIN bisa mengisinya lagi.

## 06 Setelah rilis

- [ ] `systemctl status valreta` aktif dan tidak berulang kali mulai ulang
- [ ] `curl -fsS http://127.0.0.1:8088/healthz` menjawab `{"journal_mode":"wal","status":"ok"}`
- [ ] Masuk dengan akun uji dan ringkasan tampil
- [ ] Jumlah pelanggan dan invoice sama dengan sebelum rilis
- [ ] Antrean gagal tidak bertambah
- [ ] Semua perangkat berstatus kredensial terisi, atau ADMIN sudah diberi tahu
- [ ] Litestream mengirim backup baru
- [ ] Log dipantau 30 menit dengan `journalctl -u valreta -f`

## Rollback

Lakukan bila pemeriksaan di atas gagal dan tidak bisa diperbaiki dengan cepat.

1. Hentikan layanan.
2. Simpan database yang bermasalah beserta berkas `-wal` dan `-shm` untuk diperiksa.
3. Pulihkan binary lama, database sebelum migrasi, dan env lama bersama-sama.
4. Hidupkan layanan dan ulangi pemeriksaan.
5. Catat data yang masuk setelah backup dibuat, terutama pembayaran, lalu cocokkan dengan gateway.

Jangan menjalankan binary lama di atas database yang sudah dimigrasikan. Mulai V2, penerbitan dan isolir otomatis punya saklar mati per tenant, sehingga bisa dihentikan tanpa rollback.
