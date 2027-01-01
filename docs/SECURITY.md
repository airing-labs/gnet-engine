# SECURITY

Syarat keamanan Valreta dan cara memenuhinya. Valreta belum boleh dipakai sebagai layanan bersama banyak tenant sebelum V0 selesai dan ditinjau.

Repo ini publik. Rincian temuan keamanan yang belum ditutup tidak ditulis di sini.

**Yang dilindungi:** uang dan status tagihan, kredensial router serta payment gateway, data pribadi pelanggan, dan kendali atas layanan pelanggan.

## Syarat wajib

| Kode | Syarat | Tahap |
|---|---|---|
| S1 | Server menolak hidup bila rahasia wajib kosong atau masih nilai contoh | V0.2, di `main` |
| S2 | Rahasia tenant tersimpan terenkripsi, hanya bisa ditulis, dan terikat ke satu kegunaan serta satu perangkat | V0.2, di `main` |
| S3 | Perangkat, rahasia, dan pengaturan pembayaran hanya bisa diubah `ADMIN` | V0.1 untuk perangkat, V0.4 untuk pembayaran |
| S4 | Alamat tujuan koneksi keluar diperiksa setelah resolusi DNS | V0.3, dalam tinjauan |
| S5 | Kabar pembayaran diverifikasi per tenant, lalu dicocokkan dengan invoice dan sisa tagihannya | V0.4 |
| S6 | Semua perubahan penting masuk audit yang hanya bisa ditambah; isi audit memakai allowlist per aksi, tanpa rahasia, token, kata sandi, atau data pribadi lengkap | V0 |
| S7 | Setiap endpoint punya tes tenant A tidak dapat membaca atau mengubah milik tenant B | V0 dan seterusnya |
| S8 | Isolir massal punya mode bayangan, batas jumlah, dan tombol berhenti | V3 |
| S9 | Sesi portal terpisah dari operator, dengan kode sekali pakai yang dibatasi | V5 |

## 01 Autentikasi

- Operator masuk dengan slug tenant, email, dan kata sandi. Kata sandi disimpan sebagai hash bcrypt.
- Galat masuk selalu sama, sehingga tidak menyebut bagian mana yang salah.
- Token ditandatangani HS256 dan berlaku 24 jam. Kuncinya minimal 32 karakter.
- Akun yang dinonaktifkan tidak bisa masuk.
- Aturan sesi dan matriks peran disempurnakan di V0.5.
- Portal pelanggan memakai kode sekali pakai dan sesi sendiri (V5).

## 02 Otorisasi

- Peran tiap rute ditulis di `routeTable`. Peran yang tidak dikenal ditolak.
- `tenant_id` hanya diambil dari token, tidak pernah dari isi permintaan.
- Setiap query menyaring `tenant_id`. Data milik tenant lain dijawab `404`.
- Relasi dalam permintaan, misalnya `router_id`, diperiksa kepemilikannya.

| Aksi | ADMIN | OPERATOR |
|---|---|---|
| Lihat data tenant sendiri | Ya | Ya |
| Tambah pelanggan, terbitkan invoice, isolir, unggah KML | Ya | Ya |
| Tambah paket, router, OLT, dan GenieACS | Ya | Tidak |
| Isi atau ganti kredensial | Ya | Tidak |
| Credit note dan reboot CPE | Ya | Tidak |

## 03 Perlindungan data

- Kredensial perangkat dienkripsi AES-256-GCM dan terikat ke tenant, perangkat, kegunaan, dan alamatnya. Bila alamat berubah, kredensial harus diisi ulang.
- Kunci induk ada di `VALRETA_SECRET_KEYS`, di luar database. Cadangannya disimpan terpisah dari cadangan database.
- Log tidak memuat nomor telepon lengkap, token, isi pesan, atau badan webhook mentah.
- NPWP dan NIK hanya disimpan bila tenant memakai ekspor pajak. Tampilannya disamarkan.
- Lalu lintas browser memakai HTTPS lewat reverse proxy. Lihat [DEPLOYMENT](DEPLOYMENT.md).
- Masa simpan data ditetapkan bersama pemilik proyek dan penasihat hukum sebelum tenant luar pertama.

## 04 Keamanan masukan

- Isi permintaan divalidasi di server, walaupun frontend sudah memeriksanya.
- SQL selalu memakai parameter. Masukan tidak disambung ke teks query.
- Field JSON yang tidak dikenal ditolak. Ukuran isi dibatasi 1 MiB.
- Berkas KML/KMZ dibatasi 5 MB, dan ukuran hasil ekstraknya juga dibatasi.
- Alamat perangkat dinormalkan sebelum disimpan. Alamat GenieACS tidak boleh memuat akun.
- Teks dari pelanggan atau perangkat ditampilkan sebagai teks, bukan HTML.

## 05 Keamanan API

- Webhook memakai token yang dibandingkan dengan waktu tetap.
- Id kejadian pembayaran unik, sehingga kabar yang sama tidak diproses dua kali.
- Pesan galat tidak memuat rahasia, SQL, atau jawaban mentah perangkat.
- Integrasi OLT hanya membaca. Penulisan ke router lewat antrean.
- Reboot CPE dibatasi sekali per 60 detik untuk tiap pelanggan dan dicatat di audit.
- Dependensi baru butuh alasan di PR.

## 06 Melaporkan celah

Pakai GitHub Security Advisory privat sesuai [SECURITY.md di root](../SECURITY.md). Jangan membuka issue publik.

## Daftar periksa PR

- [ ] Query menyaring `tenant_id`, dan ada tes lintas tenant.
- [ ] Peran yang boleh mengakses sudah diuji, termasuk yang ditolak.
- [ ] Tidak ada rahasia di log, pesan galat, tes, atau contoh.
- [ ] Permintaan ulang tidak menggandakan uang, pesan, atau aksi ke router.
- [ ] Migrasi diuji di database baru dan database v0.1.0 yang berisi data.
- [ ] Tidak ada data nyata di kode, tangkapan layar, atau deskripsi PR.
