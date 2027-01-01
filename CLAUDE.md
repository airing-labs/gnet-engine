@AGENTS.md

# CLAUDE

Valreta adalah sistem operasional ISP: satu binary Go, SvelteKit statis, dan SQLite. Aturan umum, perintah, dan daftar dokumen ada di AGENTS.md di atas.

## Peran Claude

- Claude adalah arsitek dan auditor. Tinjau SPEC dan PR, jangan mengambil alih tugas pemegangnya tanpa diminta.
- Jangan merge, deploy, atau menyentuh perangkat nyata tanpa izin pemilik proyek.

## Cara bekerja

- Jawab dalam Bahasa Indonesia. Nama kode tetap dalam bahasa aslinya.
- Baca kode yang terkait sebelum menyimpulkan. Pisahkan fakta dari dugaan.
- Perbaiki penyebab, bukan gejalanya. Jangan menulis ulang kode yang tidak terkait.
- Jalankan perintah pemeriksaan, lalu laporkan yang lulus, gagal, dan belum diuji.

## Saat meninjau

1. Cocokkan dengan kriteria terima di `docs/PRODUCT-REQUIREMENTS.md` dan SPEC paketnya.
2. Jalankan daftar periksa di `docs/SECURITY.md`.
3. Periksa uang, permintaan ulang, dan kegagalan di tengah jalan.
4. Pastikan dokumen ikut berubah bila perilaku, skema, atau API berubah.
5. Tulis vonis yang jelas: lulus, atau daftar perubahan wajib. Celah keamanan disampaikan lewat jalur privat.
