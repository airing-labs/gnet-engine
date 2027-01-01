# DESIGN-SYSTEM

Panduan tampilan Valreta. UI sekarang satu halaman, `web/src/routes/+page.svelte`, dengan tema gelap.

**Sudah ada** berarti nilainya terbaca di kode. **Rencana** berarti aturan untuk layar baru. Variabel CSS di bawah masih rencana: nilainya sudah dipakai, tetapi masih ditulis langsung di komponen.

## 01 Tipografi

Font: `system-ui, -apple-system, sans-serif`. Tidak ada font yang diunduh.

| Gaya | Ukuran rencana | Dipakai untuk |
|---|---|---|
| H1 | 28 px, tebal 700 | Judul halaman, satu per halaman |
| H2 | 20 px, tebal 700 | Judul kartu |
| H3 | 16 px, tebal 600 | Judul bagian di dalam kartu |
| Angka ringkasan | 20 px, tebal 700 | Nilai KPI (sudah ada, 1.25rem) |
| Body | 16 px, tebal 400 | Teks biasa |
| Tabel | 14 px, tebal 400 | Isi tabel dan daftar (sudah ada, 0.9rem) |
| Keterangan | 13 px, tebal 400 | Teks bantu (sudah ada, 0.82rem) |

Nomor invoice, jumlah uang, dan nilai dBm di tabel memakai `font-variant-numeric: tabular-nums` dan rata kanan.

## 02 Token warna

| Token | Nilai | Dipakai untuk |
|---|---|---|
| `--color-background` | `#0f172a` | Latar halaman dan isi input |
| `--color-surface` | `#1e293b` | Kartu, KPI, tab |
| `--color-border` | `#334155` | Garis kartu dan tabel |
| `--color-border-input` | `#64748b` | Garis input (rencana, kini `#334155`) |
| `--color-text` | `#e2e8f0` | Teks utama |
| `--color-text-muted` | `#94a3b8` | Keterangan |
| `--color-primary` | `#10b981` | Tombol utama |
| `--color-on-primary` | `#052e16` | Teks di tombol utama |
| `--color-secondary` | `#334155` | Tombol biasa, teks `#f8fafc` |
| `--color-accent` | `#0ea5e9` | Tab aktif dan garis fokus |
| `--color-success` | `#064e3b`, teks `#6ee7b7` | Aktif, lunas, berhasil |
| `--color-warning` | `#78350f`, teks `#fcd34d` | Menunggu, perlu diperiksa (rencana) |
| `--color-error` | `#7f1d1d`, teks `#fca5a5` | Terisolir, terlambat, gagal |
| `--color-danger` | `#b91c1c`, teks `#f8fafc` | Tombol aksi berisiko (rencana) |

Kontras teks pada pasangan di atas dihitung dengan rumus WCAG dan semuanya di atas 4,5:1. Yang terendah adalah teks error, 5,28:1. Garis input rencana mencapai 3,07:1 pada `--color-surface`. Garis sekarang 1,41:1, jadi perlu diganti.

## 03 Komponen

| Komponen | Varian atau isi | Aturan |
|---|---|---|
| Button | `primary`, `secondary`, `ghost`, `danger`; ukuran biasa 40 px dan kecil 32 px | Satu `primary` per kartu. Di portal minimal 44 px |
| Input | Label, bantuan, galat | Label selalu terlihat. Placeholder bukan pengganti label |
| Input rahasia | `type="password"`, kosong setelah dikirim | Nilai tersimpan tidak pernah ditampilkan. Tampilkan statusnya saja |
| Card | Judul, isi, aksi | Radius 10 px, garis 1 px, jarak dalam 16 px |
| Badge | Status | Selalu berisi teks, tidak warna saja |
| Table | Kepala, baris, paginasi | Bisa digeser mendatar di layar sempit tanpa menggeser halaman |
| Modal | Judul, akibat, daftar contoh, dua tombol | Hanya untuk konfirmasi berisiko. Esc menutup, fokus kembali ke tombol asal |
| Navigation | Menu desktop dan mobile | Halaman aktif ditandai teks tebal dan `aria-current="page"` |
| Alert | `ok`, `error` | Muncul di dekat aksi yang memicunya |

Button, Input, Card, Badge, Table, dan Alert sudah ada sebagai kelas CSS. Modal dan Navigation masih rencana.

### Teks status

| Data | Teks | Warna |
|---|---|---|
| Invoice `UNPAID`, belum jatuh tempo | Belum dibayar | warning |
| Invoice `UNPAID`, lewat jatuh tempo | Terlambat N hari | error |
| Invoice `PAID` | Lunas | success |
| Invoice `VOID` | Dibatalkan | secondary |
| Pelanggan `ACTIVE` | Aktif | success |
| Pelanggan `ISOLATED` | Terisolir | error |
| Pelanggan `SUSPENDED` | Ditangguhkan | warning |
| Pelanggan `TERMINATED` | Berhenti | secondary |
| Antrean router `PENDING` | Menunggu router | warning |
| Antrean router `FAILED` | Gagal, perlu tindakan | error |
| Kredensial `terisi` | Kredensial terisi | success |
| Kredensial `perlu_diisi` | Kredensial perlu diisi ulang | error |
| Kredensial `tidak_perlu` | Tanpa autentikasi | secondary |

Teks kredensial sudah ada. Status pelanggan dan invoice di layar sekarang masih memakai kode aslinya.

## 04 Tata letak

- Jarak: 4, 8, 16, 24, 32 px. Nilai lama seperti 10, 12, dan 14 px diganti saat bagiannya dipindah.
- Lebar isi: paling besar 1080 px, di tengah.
- Grid: `repeat(auto-fit, minmax(290px, 1fr))` untuk kartu dan `minmax(180px, 1fr)` untuk isian.

| Lebar layar | Susunan |
|---|---|
| 360 sampai 639 px | Satu kolom, menu di dalam tombol |
| 640 sampai 1023 px | Dua kolom untuk kartu dan isian |
| 1024 px ke atas | Menu samping atau atas, tabel penuh |

### Halaman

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

Setiap fitur baru dibuat sebagai route sendiri, lalu bagian lama dipindah bertahap.

## 05 Keadaan interaksi

| Keadaan | Aturan |
|---|---|
| Hover | Latar berubah satu tingkat. Tidak ada informasi yang hanya muncul saat hover |
| Fokus | Garis 2 px `--color-accent`, jarak 2 px, selalu terlihat saat memakai keyboard |
| Nonaktif | Tidak bisa diklik, dan alasannya tertulis di dekat tombol |
| Memuat | Tombol dikunci dan teksnya berubah, misalnya **Menerbitkan...** |
| Kosong | Jelaskan isinya dan beri satu tombol untuk mulai |
| Gagal | Sebut yang terjadi dan langkah berikutnya. Isian tidak hilang |
| Sebagian gagal | Tulis jumlah berhasil, dilewati, dan gagal beserta alasannya |
| Dalam antrean | Tulis **Menunggu router**, bukan **Selesai** |

### Teks dan format

Nada bicara dan contohnya ada di [PHILOSOPHY](PHILOSOPHY.md#cara-valreta-berbicara).

- Rupiah ditulis `Rp1.250.000`, tanggal `29 Des 2026`. Waktu memakai zona waktu tenant.
- Tombol menyebut akibatnya: **Terbitkan 312 tagihan**, bukan **Proses**.
- Aksi yang mengenai banyak pelanggan menampilkan jumlah dan contoh daftarnya sebelum dikonfirmasi.
- Daftar panjang memakai paginasi dari server.
- Teks dikumpulkan di satu berkas agar bisa diterjemahkan.

## Aturan untuk agen

- Pakai token di atas. Jangan menulis kode warna langsung di komponen baru.
- Pakai komponen yang ada sebelum membuat yang baru.
- Jangan menambah library UI, font, atau ikon tanpa persetujuan di SPEC.
- Setiap layar baru punya keadaan memuat, kosong, dan gagal.
- Periksa di 360 px dan 1280 px, lalu coba semua aksi dengan keyboard.
