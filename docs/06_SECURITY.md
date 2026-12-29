# 06 Security

Valreta belum boleh dipakai sebagai layanan bersama banyak tenant sebelum V0 selesai dan ditinjau. Rincian temuan keamanan tidak ditulis di repo publik ini. Laporkan lewat [SECURITY.md](../SECURITY.md).

## Yang dilindungi

Uang dan status tagihan, kredensial router serta payment gateway, data pribadi pelanggan, dan kendali atas layanan pelanggan.

## Syarat wajib

| Kode | Syarat | Tahap |
|---|---|---|
| S1 | Server menolak hidup bila rahasia wajib kosong atau masih nilai contoh | V0 |
| S2 | Rahasia tenant tersimpan terenkripsi, hanya bisa ditulis, dan terikat ke satu kegunaan serta satu perangkat | V0 |
| S3 | Perangkat, rahasia, dan pengaturan pembayaran hanya bisa diubah `ADMIN` | V0 |
| S4 | Alamat tujuan koneksi keluar diperiksa setelah resolusi DNS | V0 |
| S5 | Kabar pembayaran diverifikasi per tenant, lalu dicocokkan dengan invoice dan sisa tagihannya | V0 |
| S6 | Semua perubahan penting masuk audit yang hanya bisa ditambah; isi audit memakai allowlist per aksi, tanpa rahasia, token, kata sandi, atau data pribadi lengkap | V0 |
| S7 | Setiap endpoint punya tes tenant A tidak dapat membaca atau mengubah milik tenant B | V0 dan seterusnya |
| S8 | Isolir massal punya mode bayangan, batas jumlah, dan tombol berhenti | V3 |
| S9 | Sesi portal terpisah dari operator, dengan kode sekali pakai yang dibatasi | V5 |

## Data pribadi

- Log tidak memuat nomor telepon lengkap, token, isi pesan, atau badan webhook mentah.
- NPWP dan NIK hanya disimpan bila tenant memakai ekspor pajak. Tampilannya disamarkan.
- Masa simpan data ditetapkan bersama pemilik proyek dan penasihat hukum sebelum tenant luar pertama.

## Daftar periksa PR

- [ ] Query menyaring `tenant_id`, dan ada tes lintas tenant.
- [ ] Peran yang boleh mengakses sudah diuji, termasuk yang ditolak.
- [ ] Tidak ada rahasia di log, pesan galat, tes, atau contoh.
- [ ] Permintaan ulang tidak menggandakan uang, pesan, atau aksi ke router.
- [ ] Migrasi diuji di database baru dan database v0.1.0 yang berisi data.
- [ ] Tidak ada data nyata di kode, tangkapan layar, atau deskripsi PR.
