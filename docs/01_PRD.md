# 01 PRD Valreta

Valreta adalah sistem operasional ISP kecil dan menengah: pelanggan, tagihan, isolir, dan diagnosis jaringan dalam satu binary yang bisa dipasang sendiri.

## Masalah

- Tagihan dibuat dan ditagih satu per satu, sehingga ada yang terlambat atau terlewat.
- Isolir dan buka isolir dikerjakan manual di router, jadi pelanggan yang sudah bayar bisa tetap terputus.
- Data pelanggan, pembayaran, dan jaringan tersebar di spreadsheet, chat, dan router.

## Pengguna

| Pengguna | Kebutuhan utama |
|---|---|
| Admin tagihan | Menerbitkan tagihan sebulan sekali, melihat yang belum bayar |
| NOC | Tahu apakah pelanggan putus karena tunggakan atau gangguan |
| Pemilik ISP | Melihat pendapatan, tunggakan, dan pelanggan aktif |
| Pelanggan | Melihat tagihan, membayar, dan layanan pulih sendiri |

## Yang sudah ada

Invoice satu per satu dengan PPN, credit note, ekspor CSV, pembayaran Xendit, isolir manual, buka isolir setelah bayar, notifikasi WhatsApp, baca CPE lewat GenieACS, diagnosis OLT baca saja, dan peta KML.

## Yang dibuat, menurut urutan

1. **Fondasi aman** untuk rahasia, peran, audit, dan migrasi.
2. **Kontrak layanan:** satu pelanggan bisa punya beberapa lokasi dan layanan.
3. **Tagihan bulanan otomatis** dengan pratinjau dan prorata.
4. **Pengingat** sebelum dan sesudah jatuh tempo.
5. **Isolir otomatis** dengan pengecualian janji bayar dan sengketa.
6. **Impor mutasi bank dan ekspor XML Coretax.**
7. **Portal pelanggan.**

Tiket, aset jaringan, agen untuk router di balik NAT, voucher hotspot, dan RADIUS menyusul setelah itu.

## Tidak dibuat

Akuntansi umum, penggajian, absensi, dan penulisan konfigurasi ke OLT. Valreta juga tidak menampung dana: setiap tenant memakai akun payment gateway sendiri.

## Ukuran berhasil

| Kode | Ukuran | Target |
|---|---|---|
| K1 | Tagihan ganda untuk layanan dan periode yang sama | 0 |
| K2 | Selisih hasil dengan perhitungan manual pada masa uji | Rp0 |
| K3 | Waktu menerbitkan 1.000 tagihan | Di bawah 1 menit |
| K4 | Layanan pulih setelah pembayaran diterima | Di bawah 2 menit untuk 95% kejadian |
| K5 | Pelanggan terisolir padahal lunas atau dikecualikan | 0 |
| K6 | Data tenant lain terlihat | 0 |

Target K3 dan K4 adalah usulan awal, belum diukur.
