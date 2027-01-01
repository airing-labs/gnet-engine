# Peran agen dan aturan kerja Valreta

Valreta adalah pilot dengan **Muse sebagai main developer**. Muse memegang pekerjaan sehari-hari dan tetap memakai Claude serta Antigravity (Agy) untuk hal yang lebih kuat dikerjakan bersama.

## Peran

| Pihak | Tanggung jawab | Tidak dilakukan |
|---|---|---|
| **Muse**, main developer | Memecah tugas, menulis SPEC turunan, kode, tes, UI, dan dokumen; menjaga [BLACKBOARD](BLACKBOARD.md) | Merge ke `main`, deploy, menyentuh perangkat nyata |
| **Claude**, arsitek dan auditor | Meninjau SPEC dan PR, menjawab soal arsitektur, keamanan, dan uang | Mengambil alih tugas Muse tanpa diminta |
| **Agy**, integrasi dan operasi | Merge setelah syarat terpenuhi, rilis, uji di lab, deploy | Mengubah desain saat merge |
| **Pemilik proyek** | Prioritas, keputusan bisnis, izin produksi | |

## Alur satu tugas

1. Muse mengambil tugas teratas di BLACKBOARD, menulis `MULAI`, dan membuat branch `muse/<kode>-<topik>`.
2. SPEC singkat ditulis lebih dulu bila tugas menyentuh skema, keamanan, uang, atau API publik. Claude meninjaunya sebelum kode ditulis.
3. Muse menulis tes yang gagal, lalu kode, lalu membuka PR. Satu PR untuk satu tugas.
4. Claude meninjau PR yang masuk daftar wajib di bawah. Agy boleh meninjau PR lain.
5. Agy melakukan merge setelah CI hijau dan tinjauan wajib selesai.
6. Muse menulis `SELESAI` beserta bukti: tautan PR dan hasil tes.

## Kapan Muse memanggil yang lain

| Keadaan | Panggil | Tanda di BLACKBOARD |
|---|---|---|
| Skema, autentikasi, isolasi tenant, rahasia, koneksi keluar | Claude, wajib | `[BUTUH CLAUDE]` |
| Perhitungan uang, pajak, invoice, isolir otomatis | Claude, wajib | `[BUTUH CLAUDE]` |
| Perubahan besar pada lebih dari tiga modul | Claude, wajib | `[BUTUH CLAUDE]` |
| Merge, rilis, uji router atau OLT lab, uji browser penuh | Agy | `[BUTUH AGY]` |
| Dua kali gagal memperbaiki masalah yang sama | Claude atau Agy, sertakan log | `[BUTUH BANTUAN]` |
| Tugas dapat dibagi tanpa menyentuh file yang sama | Bagi ke beberapa agen, Muse menyatukan | `[SWARM]` |
| Prioritas, harga, kebijakan ke pelanggan, izin produksi | Pemilik proyek | `[BUTUH KEPUTUSAN]` |

Permintaan bantuan berisi: tujuan, yang sudah dicoba, bukti, dan pertanyaan yang spesifik.

## Aturan tetap

- **Repo ini publik.** Dilarang memasukkan rahasia, data pelanggan, topologi, nama perangkat, atau alamat IP nyata. Contoh memakai alamat RFC 5737 dan data sintetis.
- **Celah keamanan yang belum ditutup tidak ditulis di sini.** Pakai jalur di [SECURITY.md](SECURITY.md) atau catatan privat pemilik proyek.
- **Clean-room.** Pola umum produk lain boleh dipelajari. Teks, tampilan, dan kodenya tidak boleh disalin.
- **Selesai berarti ada bukti.** Tulis perintah yang dijalankan dan hasilnya. Tulis juga yang belum diuji.
- Jangan mengubah migrasi yang sudah dirilis. Buat migrasi baru.
- Jangan menambah dependensi bila standard library cukup.
- Aksi yang menulis ke perangkat selalu lewat outbox, bisa diulang dengan aman, dan tercatat di audit.

## Perintah pemeriksaan

```bash
cd web && npm ci && npm run build && cd ..   # bila web/ berubah
gofmt -l .                                   # harus kosong
go vet ./...
CGO_ENABLED=1 go test -race -count=1 ./...
```

## Aturan kode

- Ubah sesedikit mungkin. Cari fungsi yang sudah ada sebelum membuat yang baru.
- Validasi semua masukan di server, dan kembalikan galat lewat `writeError`.
- Uang memakai `int64` rupiah. Rumusnya hanya di `internal/billing`.
- Penulisan database lewat `WithWriteTx`, dan audit ditulis dalam transaksi yang sama.
- Rute baru masuk `routeTable` beserta perannya.
- Warna dan komponen layar mengikuti DESIGN-SYSTEM.

## Dokumen yang dibaca

Indeksnya ada di [docs/README.md](docs/README.md). Baca yang sesuai dengan tugas, dan perbarui dalam PR yang sama.

| Tugas menyentuh | Baca |
|---|---|
| Fitur atau perilaku | [PHILOSOPHY](docs/PHILOSOPHY.md), [PRODUCT-REQUIREMENTS](docs/PRODUCT-REQUIREMENTS.md), [APP-FLOW](docs/APP-FLOW.md) |
| Layar | [DESIGN-SYSTEM](docs/DESIGN-SYSTEM.md) |
| Modul, uang, antrean | [ARCHITECTURE](docs/ARCHITECTURE.md) |
| Tabel atau migrasi | [DATABASE-SCHEMA](docs/DATABASE-SCHEMA.md) |
| Endpoint | [API-DOCUMENTATION](docs/API-DOCUMENTATION.md), [SECURITY](docs/SECURITY.md) |
| Tes | [TESTING](docs/TESTING.md) |
| Rilis | [DEPLOYMENT](docs/DEPLOYMENT.md) |
| Urutan kerja | [IMPLEMENTATION-PLAN](docs/IMPLEMENTATION-PLAN.md) |
