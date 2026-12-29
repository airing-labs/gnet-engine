# 04 Frontend Guidelines

UI sekarang satu halaman, `web/src/routes/+page.svelte`. Setiap fitur baru dibuat sebagai route sendiri, lalu bagian lama dipindah bertahap.

## Route

| Route | Isi | Tahap |
|---|---|---|
| `/` | Ringkasan: tagihan bulan ini, tunggakan, antrean gagal | V2 |
| `/customers` | Pelanggan, lokasi, dan layanan | V1 |
| `/billing/runs` | Pratinjau dan penerbitan bulanan | V2 |
| `/billing/invoices` | Daftar dan detail invoice | V2 |
| `/billing/isolation` | Calon isolir, pengecualian, dan riwayat | V3 |
| `/billing/bank-import` | Cocokkan mutasi | V4 |
| `/settings` | Perangkat, pembayaran, pengingat, operator | V0 dan seterusnya |
| `/portal` | Portal pelanggan, sesi terpisah dari operator | V5 |

## Aturan layar

- Bahasa Indonesia lebih dulu. Teks dikumpulkan di satu berkas agar bisa diterjemahkan.
- Rupiah ditulis `Rp1.250.000`, tanggal `29 Des 2026`. Waktu memakai zona waktu tenant.
- Tombol menyebut akibatnya: **Terbitkan 312 tagihan**, bukan **Proses**.
- Aksi yang mengenai banyak pelanggan menampilkan jumlah dan contoh daftarnya sebelum dikonfirmasi.
- Status memakai teks dan warna, tidak warna saja.
- Daftar panjang memakai paginasi dari server.
- Setiap halaman punya keadaan memuat, kosong, dan gagal. Pesan gagal menyebut langkah berikutnya.
- Antrean yang belum selesai tidak ditulis berhasil.

## Status invoice di layar

| Data | Teks |
|---|---|
| `UNPAID`, belum jatuh tempo | Belum dibayar |
| `UNPAID`, lewat jatuh tempo | Terlambat N hari |
| `PAID` | Lunas |
| `VOID` | Dibatalkan |

## Ukuran layar

Halaman operator nyaman dipakai mulai 360 px. Portal dirancang untuk HP lebih dulu. Fokus keyboard terlihat dan setiap input punya label.
