# 07 Implementation Plan

Muse mengerjakan tahap ini berurutan. Tahap berikutnya dimulai setelah syarat lulus tahap sebelumnya terbukti.

## Tahap

| Tahap | Isi | Syarat lulus |
|---|---|---|
| **V0 Fondasi** | V0.1 migrasi berversi, pembatasan ADMIN, audit · V0.2 penyimpanan rahasia · V0.3 kebijakan koneksi keluar · V0.4 pembayaran per tenant · V0.5 matriks peran dan sesi · V0.6 tes isolasi tenant untuk semua endpoint dan uji pemulihan backup | S1 sampai S7 di [Security](06_SECURITY.md) lulus, tinjauan Claude selesai |
| **V1 Kontrak layanan** | Lokasi, layanan, impor CSV dengan uji coba tanpa menulis | Data v0.1.0 pindah tanpa selisih |
| **V2 Tagihan** | Nomor urut, prorata, pratinjau, penerbitan, pengingat | K1, K2, K3 |
| **V3 Isolir otomatis** | Mode bayangan, pengecualian, batas aman, pembukaan | K4, K5, dan satu siklus bayangan tanpa salah sasaran |
| **V4 Pajak dan bank** | XML Coretax, impor mutasi | Berkas uji diterima Coretax |
| **V5 Portal** | Masuk, tagihan, bayar, unduh | S9 dan uji di HP |

V0.2, V0.3, dan V0.4 boleh di-merge terpisah, tetapi dirilis bersama.

Sesudah V5: tiket dan work order, aset jaringan, agen untuk router di balik NAT, voucher, RADIUS. Bila tenant pertama memiliki router di balik NAT, agen dikerjakan sebelum V3.

## Paket pertama: V0.1

Dikerjakan Muse di branch `muse/v0.1-fondasi`.

1. Tabel `schema_migrations` berisi versi, checksum, dan waktu. Setiap migrasi berjalan dalam satu transaksi.
2. Database v0.1.0 yang sudah berisi data dikenali sebagai versi 2 tanpa kehilangan data.
3. Server menolak hidup bila checksum migrasi lama berubah.
4. Middleware peran untuk endpoint perangkat dan pengaturan.
5. Tabel `audit_logs` yang hanya bisa ditambah dan tidak ikut terhapus bersama pelanggan.

Tes wajib: start dua kali, start di database lama, migrasi gagal di tengah, checksum migrasi lama berubah ditolak, tes lintas tenant, `OPERATOR` ditolak, dan catatan audit tertulis.

## Uji lintas tahap

- Pembayaran diuji di sandbox penyedia, termasuk kabar ganda, terlambat, dan berurutan salah.
- Penerbitan diuji dengan proses yang dimatikan di tengah jalan.
- Router diuji dengan server tiruan, lalu router lab oleh Agy.
- Batas bulan diuji: 28, 29, 30, 31 hari, dan pergantian tahun dalam WIB.

## Rollback

Sebelum migrasi, database dicadangkan dan binary lama disimpan. Rollback berarti memasang keduanya kembali. Penerbitan dan isolir otomatis punya saklar mati per tenant.

## Keputusan terbuka untuk pemilik proyek

| Kode | Pertanyaan | Usulan |
|---|---|---|
| B1 | Apakah tagihan dikerjakan sebelum tiket? Roadmap lama menaruh tiket lebih dulu | Ya, V1 sampai V3 lebih dulu |
| B2 | Berapa hari masa tenggang bawaan | 3 hari, sama dengan nilai bawaan di skema sekarang |
| B3 | Bila beberapa tagihan menunggak, apakah membayar satu langsung membuka layanan | Tidak, hanya bila sisanya tidak memenuhi syarat isolir |
| B4 | Batas aman isolir sekali jalan | 5% pelanggan aktif, minimal 10 |

B1 perlu dijawab sebelum V1. Sisanya sebelum V3. V0 tidak menunggu keputusan ini.
