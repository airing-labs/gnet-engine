# IMPLEMENTATION-PLAN

Muse mengerjakan tahap ini berurutan. Tahap berikutnya dimulai setelah syarat lulus tahap sebelumnya terbukti.

## Tahap

| Tahap | Isi | Syarat lulus |
|---|---|---|
| **V0 Fondasi** | V0.1 migrasi berversi, pembatasan ADMIN, audit · V0.2 penyimpanan rahasia · V0.3 kebijakan koneksi keluar · V0.4 pembayaran per tenant · V0.5 matriks peran dan sesi · V0.6 tes isolasi tenant untuk semua endpoint dan uji pemulihan backup | S1 sampai S7 di [Security](SECURITY.md) lulus, tinjauan Claude selesai |
| **V1 Kontrak layanan** | Lokasi, layanan, impor CSV dengan uji coba tanpa menulis | Data v0.1.0 pindah tanpa selisih |
| **V2 Tagihan** | Nomor urut, prorata, pratinjau, penerbitan, pengingat | K1, K2, K3 |
| **V3 Isolir otomatis** | Mode bayangan, pengecualian, batas aman, pembukaan | K4, K5, dan satu siklus bayangan tanpa salah sasaran |
| **V4 Pajak dan bank** | XML Coretax, impor mutasi | Berkas uji diterima Coretax |
| **V5 Portal** | Masuk, tagihan, bayar, unduh | S9 dan uji di HP |

V0.2, V0.3, dan V0.4 boleh di-merge terpisah, tetapi dirilis bersama.

Sesudah V5: tiket dan work order, aset jaringan, agen untuk router di balik NAT, voucher, RADIUS. Bila tenant pertama memiliki router di balik NAT, agen dikerjakan sebelum V3.

## Pecahan paket V1 sampai V5

Usulan pembagian supaya satu PR tetap kecil. SPEC tiap paket boleh mengubahnya.

| Paket | Isi | Bukti selesai |
|---|---|---|
| V1.1 | Tabel lokasi dan layanan, pindahkan data pelanggan lama | Jumlah pelanggan, paket, dan akun PPPoE sama sebelum dan sesudah |
| V1.2 | API dan layar `/customers` | Satu pelanggan dengan dua lokasi berjalan |
| V1.3 | Impor CSV dengan uji coba | Uji coba tidak mengubah database |
| V2.1 | Zona waktu tenant dan nomor invoice berurut | Dua penerbitan bersamaan tidak menghasilkan nomor ganda |
| V2.2 | Periode dan prorata | Tabel contoh 28 sampai 31 hari lulus |
| V2.3 | Pratinjau dan penerbitan | K1 dan K3, termasuk proses yang dimatikan di tengah |
| V2.4 | Pengingat | Tiap tahap sekali, invoice lunas dilewati |
| V3.1 | Calon isolir dan pengecualian | Daftar cocok dengan perhitungan manual |
| V3.2 | Mode bayangan satu siklus | Tidak ada salah sasaran |
| V3.3 | Isolir nyata, batas aman, dan saklar mati | Berhenti saat melewati batas |
| V3.4 | Pemulihan setelah bayar | K4 dan K5 |
| V4.1 | Ekspor XML Coretax | Berkas uji diterima Coretax |
| V4.2 | Impor mutasi bank | Berkas yang sama tidak tercatat dua kali |
| V5.1 | Masuk dengan kode sekali pakai | S9 |
| V5.2 | Tagihan, bayar, dan unduh | Uji di HP oleh pelanggan terisolir |

## Risiko utama

| Risiko | Akibat | Pencegahan |
|---|---|---|
| Data pelanggan lama tidak rapi | Salah tagih saat V2 | Uji coba impor, pratinjau, dan dua siklus perbandingan manual |
| Aturan isolir salah | Pelanggan yang sudah bayar terputus | Mode bayangan, batas aman, saklar mati |
| Gateway atau WhatsApp berubah | Pembayaran atau pesan berhenti | Satu antarmuka per penyedia dan tes di sandbox |
| Format Coretax berubah | Ekspor ditolak | Cocokkan dengan dokumen resmi saat V4 dimulai |
| Satu server mati | Operasional berhenti sementara | Backup yang pernah dipulihkan, dan jaringan tetap jalan tanpa Valreta |

## Paket pertama: V0.1 (selesai)

Sudah di `main`, beserta V0.2. Status paket lain ada di [BLACKBOARD](../BLACKBOARD.md).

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

Langkahnya ada di [DEPLOYMENT](DEPLOYMENT.md#rollback). Penerbitan dan isolir otomatis punya saklar mati per tenant.

## Keputusan yang sudah diambil

| Kode | Keputusan | Tanggal |
|---|---|---|
| B1 | Tagihan dan isolir (V1 sampai V3) dikerjakan sebelum tiket | 1 Januari 2027 |

## Keputusan terbuka untuk pemilik proyek

| Kode | Pertanyaan | Usulan |
|---|---|---|
| B2 | Berapa hari masa tenggang bawaan | 3 hari, sama dengan nilai bawaan di skema sekarang |
| B3 | Bila beberapa tagihan menunggak, apakah membayar satu langsung membuka layanan | Tidak, hanya bila sisanya tidak memenuhi syarat isolir |
| B4 | Batas aman isolir sekali jalan | 5% pelanggan aktif, minimal 10 |
| B5 | Pelanggan berhenti di tengah periode, apakah sisa harinya dikembalikan | Tidak otomatis. Admin bisa memberi credit note |
| B6 | Kapan isolir otomatis dijalankan | Hari kerja pada jam kantor tenant, supaya ada yang membantu pelanggan |

B5 perlu dijawab sebelum V2. Sisanya sebelum V3. V0 dan V1 tidak menunggu keputusan ini.
