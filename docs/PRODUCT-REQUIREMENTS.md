# PRODUCT-REQUIREMENTS

Valreta adalah sistem operasional untuk ISP kecil dan menengah: pelanggan, tagihan, isolir, dan diagnosis jaringan dalam satu binary yang bisa dipasang sendiri.

Alasan dan prinsipnya ada di [PHILOSOPHY](PHILOSOPHY.md). Langkah pengguna ada di [APP-FLOW](APP-FLOW.md). Urutan kerja dan keputusan terbuka ada di [IMPLEMENTATION-PLAN](IMPLEMENTATION-PLAN.md).

## 01 Ringkasan

**Masalah**

- Tagihan dibuat dan ditagih satu per satu, sehingga ada yang terlambat atau terlewat.
- Isolir dan buka isolir dikerjakan manual di router, jadi pelanggan yang sudah bayar bisa tetap terputus.
- Data pelanggan, pembayaran, dan jaringan tersebar di spreadsheet, chat, dan router.

**Pengguna**

| Pengguna | Kebutuhan utama |
|---|---|
| Admin tagihan | Menerbitkan tagihan sebulan sekali dan melihat yang belum bayar |
| NOC | Tahu apakah pelanggan putus karena tunggakan atau gangguan |
| Pemilik ISP | Melihat pendapatan, tunggakan, dan pelanggan aktif |
| Pelanggan | Melihat tagihan, membayar, dan layanan pulih sendiri |

**Ukuran berhasil**

| Kode | Ukuran | Target |
|---|---|---|
| K1 | Tagihan ganda untuk layanan dan periode yang sama | 0 |
| K2 | Selisih hasil dengan perhitungan manual pada masa uji | Rp0 |
| K3 | Waktu menerbitkan 1.000 tagihan | Di bawah 1 menit |
| K4 | Layanan pulih setelah pembayaran diterima | Di bawah 2 menit untuk 95% kejadian |
| K5 | Pelanggan terisolir padahal lunas atau dikecualikan | 0 |
| K6 | Data tenant lain terlihat | 0 |

Target K3 dan K4 adalah usulan awal, belum diukur.

## 02 Fitur utama

**Sudah ada**

- [x] Pelanggan, paket, dan router per tenant
- [x] Invoice satu per satu dengan PPN, credit note, dan ekspor CSV
- [x] Penerimaan pembayaran Xendit, lalu buka isolir dan kuitansi WhatsApp
- [x] Isolir dan buka isolir manual lewat antrean
- [x] Baca CPE lewat GenieACS, termasuk reboot oleh ADMIN
- [x] Diagnosis OLT, baca saja
- [x] Unggah rute KML/KMZ dan hitung link budget
- [x] Migrasi berversi, audit, dan kredensial perangkat terenkripsi

**Rencana, menurut urutan**

- [ ] F1 Fondasi aman: rahasia, peran, audit, dan migrasi (V0, sebagian selesai)
- [ ] F2 Kontrak layanan: satu pelanggan bisa punya beberapa lokasi dan layanan (V1)
- [ ] F3 Tagihan bulanan otomatis dengan pratinjau dan prorata (V2)
- [ ] F4 Pengingat sebelum dan sesudah jatuh tempo (V2)
- [ ] F5 Isolir otomatis dengan pengecualian janji bayar dan sengketa (V3)
- [ ] F6 Impor mutasi bank dan ekspor XML Coretax (V4)
- [ ] F7 Portal pelanggan (V5)

Tiket, aset jaringan, agen untuk router di balik NAT, voucher hotspot, dan RADIUS menyusul setelah itu.

## 03 Cerita pengguna

- **Admin tagihan (F3):** saya ingin melihat pratinjau sebelum menerbitkan, supaya kesalahan ketahuan sebelum sampai ke pelanggan.
- **Admin tagihan (F4):** saya ingin pengingat terkirim sendiri, supaya tidak menagih lewat chat satu per satu.
- **Admin tagihan (F6):** saya ingin mencocokkan mutasi bank, supaya transfer manual tercatat tanpa mengetik ulang.
- **NOC (F5):** saya ingin tahu alasan pelanggan terputus, supaya tidak mengirim teknisi untuk pelanggan yang terisolir.
- **NOC (sudah ada):** saya ingin membandingkan redaman CPE dan OLT, supaya letak gangguan cepat diketahui.
- **Pemilik ISP (F2):** saya ingin satu pelanggan punya beberapa layanan, supaya kantor dengan dua cabang tidak dicatat sebagai dua orang.
- **Pemilik ISP (F5):** saya ingin isolir otomatis berhenti bila jumlahnya tidak wajar, supaya kesalahan data tidak memutus banyak pelanggan.
- **Pelanggan (F7):** saya ingin membayar dari HP dan layanan pulih sendiri, supaya tidak perlu menghubungi admin.

## 04 Kebutuhan fungsional

| Fitur | Masukan | Keluaran | Aturan |
|---|---|---|---|
| F2 Kontrak layanan | Pelanggan, lokasi, paket, router, akun PPPoE, harga | Layanan dengan status dan tanggal aktif | Akun PPPoE unik per tenant. Perubahan harga berlaku pada periode berikutnya |
| F3 Tagihan bulanan | Periode, daftar layanan aktif, tarif PPN tenant | Pratinjau, lalu invoice bernomor urut | Uang bilangan bulat rupiah. Satu layanan ditagih sekali per periode. Harga dan tarif PPN dikunci saat terbit |
| F4 Pengingat | Invoice belum lunas, jam kirim tenant | Pesan WhatsApp | Tiap tahap sekali per invoice. Status lunas diperiksa lagi sesaat sebelum kirim |
| F5 Isolir otomatis | Sisa tagihan, masa tenggang, daftar pengecualian | Antrean isolir dan pesan ke pelanggan | Hanya bila sisa lebih dari nol, lewat masa tenggang, dan tidak dikecualikan. Berhenti bila melewati batas aman |
| F5 Pemulihan | Pembayaran yang cocok | Antrean buka isolir dan kuitansi | Hanya bila tidak ada tunggakan lain yang memenuhi syarat isolir |
| F6 Mutasi bank | Berkas mutasi | Usulan pasangan pembayaran | Admin mengonfirmasi. Berkas yang sama tidak dicatat dua kali |
| F6 Coretax | Periode | Berkas XML faktur massal | Format dicocokkan dengan dokumen resmi DJP saat V4 |
| F7 Portal | Kode sekali pakai | Tagihan, pembayaran, unduhan invoice | Sesi terpisah dari operator. Tetap bisa dibuka saat terisolir |

Rumus uang dan isolir ada di [ARCHITECTURE](ARCHITECTURE.md#aturan-hitung-dan-isolir).

## 05 Kebutuhan non-fungsional

| Bidang | Syarat |
|---|---|
| Kinerja | K3 dan K4 tercapai dalam batas memori 512 MB dan CPU 15% pada template systemd |
| Keandalan | Pekerjaan latar tahan restart. Router yang mati tidak menghentikan pekerjaan tenant lain |
| Ketepatan | Permintaan ulang tidak menggandakan uang, pesan, atau aksi ke router |
| Keamanan | Syarat S1 sampai S9 di [SECURITY](SECURITY.md) |
| Aksesibilitas | Bisa dipakai dengan keyboard, setiap input punya label, teks memenuhi kontras WCAG AA |
| Ukuran layar | Operator nyaman mulai 360 px. Portal dirancang untuk HP lebih dulu |
| Bahasa | Bahasa Indonesia lebih dulu, teks bisa diterjemahkan |
| Waktu | Periode dan jatuh tempo mengikuti zona waktu tenant |
| Pemasangan | Satu binary tanpa database server atau broker terpisah |

## 06 Kriteria terima

**F1 Fondasi**

- [ ] S1 sampai S7 di [SECURITY](SECURITY.md) lulus dan tinjauan Claude selesai
- [ ] Setiap endpoint punya tes lintas tenant
- [ ] Pemulihan dari backup pernah diuji, bukan hanya dibuat

**F2 Kontrak layanan**

- [ ] Data v0.1.0 pindah tanpa selisih jumlah pelanggan dan invoice
- [ ] Pelanggan dengan dua lokasi punya dua layanan yang ditagih terpisah
- [ ] Impor CSV punya uji coba yang tidak menulis apa pun

**F3 Tagihan bulanan**

- [ ] Menekan **Terbitkan** dua kali menghasilkan jumlah invoice yang sama
- [ ] Proses yang dimatikan di tengah jalan melanjutkan sisanya tanpa tagihan ganda
- [ ] Hasil dua siklus sama dengan perhitungan manual (K2)
- [ ] 1.000 tagihan terbit dalam waktu K3

**F4 Pengingat**

- [ ] Tidak ada tahap yang terkirim dua kali untuk invoice yang sama
- [ ] Invoice yang lunas sebelum jam kirim tidak diingatkan

**F5 Isolir otomatis**

- [ ] Satu siklus mode bayangan tanpa salah sasaran sebelum dinyalakan
- [ ] Janji bayar, sengketa, dan pengecualian dilewati
- [ ] Proses berhenti dan meminta persetujuan bila melewati batas aman
- [ ] Pembayaran memulihkan layanan dalam waktu K4

**F6 Pajak dan bank**

- [ ] Berkas uji diterima Coretax
- [ ] Mengunggah mutasi yang sama dua kali tidak menambah pembayaran

**F7 Portal**

- [ ] S9 lulus
- [ ] Pelanggan terisolir bisa masuk, membayar, dan pulih dari HP

## Di luar cakupan

- Akuntansi umum, penggajian, dan absensi
- Penulisan konfigurasi ke OLT
- Penampungan dana. Setiap tenant memakai akun payment gateway sendiri
- RADIUS buatan sendiri, sampai ada keputusan khusus

## Istilah

| Istilah | Arti |
|---|---|
| Tenant | Satu ISP yang memakai Valreta. Datanya terpisah dari ISP lain |
| Operator | Staf tenant, berperan `ADMIN` atau `OPERATOR` |
| Pelanggan | Orang atau usaha yang berlangganan internet |
| Layanan | Satu sambungan di satu lokasi, dengan satu paket (mulai V1) |
| DPP | Harga sebelum PPN |
| Isolir | Layanan dijeda dengan profil PPPoE khusus, bukan dihapus |
| Masa tenggang | Jarak antara jatuh tempo dan boleh diisolir |
| Credit note | Catatan pengurang tagihan yang sudah terbit |
| Pratinjau | Hasil hitung sebelum tagihan diterbitkan |
| Mode bayangan | Sistem menampilkan calon isolir tanpa mengisolir |
| Batas aman | Jumlah isolir terbanyak sekali jalan tanpa persetujuan |
| Antrean | Pekerjaan untuk router atau WhatsApp yang dicoba sampai berhasil atau batasnya habis |
| CPE, ONU, OLT | Perangkat di rumah pelanggan, penerima optiknya, dan perangkat pusatnya |
