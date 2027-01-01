# Peran agen dan aturan kerja Valreta

Valreta adalah pilot dengan **Codex sebagai main worker** coding dan implementasi selama kuotanya cukup, **Muse sebagai koordinator, auditor, dan main developer penanggung jawab** SPEC serta PR, Claude sebagai peninjau, dan Antigravity (Agy) untuk integrasi dan operasi. Resource Codex dipakai semaksimal mungkin selama masa gratisnya, dengan pengecekan kuota berkala dan handover tiap selesai progress agar agen lain bisa melanjutkan tanpa mengulang bila kuota habis.

## Peran

| Pihak | Tanggung jawab | Tidak dilakukan |
|---|---|---|
| **Codex**, main worker | Coding dan implementasi di branch `codex/<kode>-<topik>`: tes gagal dulu, kode, UI, dokumen turunan; cek dan catat kuota; handover tiap selesai progress | Merge ke `main`, deploy, uji lab, menyentuh perangkat nyata, rahasia, repo privat |
| **Muse**, koordinator, auditor, main developer penanggung jawab | Memecah dan mendelegasikan tugas, menulis SPEC, meninjau hasil Codex, menjaga [BLACKBOARD](BLACKBOARD.md) dan PR, melanjutkan pekerjaan bila kuota Codex habis | Merge ke `main`, deploy, menyentuh perangkat nyata |
| **Claude**, arsitek dan auditor | Meninjau SPEC dan PR, menjawab soal arsitektur, keamanan, dan uang | Mengambil alih tugas Muse tanpa diminta |
| **Agy**, integrasi dan operasi | Merge setelah syarat terpenuhi, rilis, uji di lab, deploy | Mengubah desain saat merge |
| **Pemilik proyek** | Prioritas, keputusan bisnis, izin produksi | |

## Alur satu tugas

1. Muse mengambil tugas teratas di BLACKBOARD, menulis `MULAI`, lalu mendelegasikan implementasi ke Codex di branch `codex/<kode>-<topik>` selama kuota Codex cukup; bila tidak, Muse mengerjakan sendiri di branch `muse/<kode>-<topik>`. Satu paket satu pemegang aktif.
2. SPEC singkat ditulis lebih dulu bila tugas menyentuh skema, keamanan, uang, atau API publik. Claude meninjaunya sebelum kode ditulis.
3. Pemegang paket (Codex sebagai main worker, atau Muse) menulis tes yang gagal, lalu kode, lalu membuka PR. Satu PR untuk satu tugas. Muse meninjau hasil Codex sebelum PR ditandai siap ditinjau Claude.
4. Claude meninjau PR yang masuk daftar wajib di bawah. Agy boleh meninjau PR lain.
5. Agy melakukan merge setelah CI hijau dan tinjauan wajib selesai.
6. Muse menulis `SELESAI` beserta bukti: tautan PR dan hasil tes.

## Kuota Codex dan handover

- Codex mengecek dan mencatat kuotanya di awal tiap sesi, berkala selama kerja panjang, dan di akhir sesi. Catatan masuk BLACKBOARD atau PR: sisa kuota atau batas yang terlihat, dan jam pengecekan. Jangan mengarang angka kuota; bila tidak terlihat, tulis tidak terlihat.
- Bila kuota menipis atau habis, Codex berhenti di titik aman: push pekerjaan yang ada, jangan meninggalkan perubahan setengah jadi tanpa catatan.
- Setiap selesai satu progress, Codex menulis handover di BLACKBOARD atau PR berisi: status, branch dan commit atau PR, tes yang dijalankan beserta hasilnya, sisa pekerjaan, blocker, dan langkah berikutnya. Handover harus cukup agar Muse, Agy, atau Claude bisa melanjutkan tanpa mengulang pekerjaan.
- Muse membaca handover terakhir sebelum mengambil alih, dan mencatat pengambilalihan itu di BLACKBOARD.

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

## Code Review Rules

- Isolasi tenant: setiap query dan operasi terikat `tenant_id`; akses lintas tenant ditolak dan dites.
- Tidak ada rahasia di log, respons API, pesan galat, audit, atau contoh konfigurasi.
- Uang memakai integer rupiah, tanpa float; pembulatan ditulis eksplisit.
- Migrasi lama tidak diubah; perubahan skema lewat migrasi baru.

## Perintah pemeriksaan

```bash
cd web && npm ci && npm run build && cd ..   # bila web/ berubah
gofmt -l .                                   # harus kosong
go vet ./...
CGO_ENABLED=1 go test -race -count=1 ./...
```
