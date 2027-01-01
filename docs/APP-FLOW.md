# APP-FLOW

Langkah pengguna untuk fitur di [PRODUCT-REQUIREMENTS](PRODUCT-REQUIREMENTS.md).

| Alur | Pelaku | Keadaan |
|---|---|---|
| A. Menyiapkan ISP baru | ADMIN | Sudah ada sebagian |
| B. Menambah pelanggan | ADMIN, OPERATOR | Sudah ada, lokasi dan layanan di V1 |
| C. Tagihan bulanan | ADMIN | Rencana V2. Invoice satu per satu sudah ada |
| D. Pengingat | Sistem | Rencana V2 |
| E. Isolir otomatis | Sistem, ADMIN | Rencana V3. Isolir manual sudah ada |
| F. Pembayaran sampai pulih | Pelanggan, sistem | Sudah ada sebagian, dilengkapi di V0.4 dan V3 |
| G. Memeriksa gangguan | NOC | Sudah ada |
| H. Mengoreksi tagihan | ADMIN | Sudah ada lewat API |
| I. Ganti paket dan berhenti | ADMIN | Rencana V1 dan V2 |
| J. Impor mutasi bank | ADMIN | Rencana V4 |
| K. Portal pelanggan | Pelanggan | Rencana V5 |

## A. Menyiapkan ISP baru

1. Operator server membuat tenant dan akun ADMIN pertama. Langkah ini belum punya layar atau API.
2. ADMIN menambah paket: nama, harga sebelum PPN, profil normal, dan profil isolir.
3. ADMIN menambah router beserta kredensialnya. Kredensial hanya bisa ditulis.
4. Bila dipakai, ADMIN menambah GenieACS dan OLT.
5. ADMIN mencoba satu pelanggan uji: isolir, lalu buka isolir, dan melihat hasilnya di router.

**Selesai bila** pelanggan uji berpindah profil dan kembali lagi.

## B. Menambah pelanggan

1. Operator mengisi kode, nama, nomor WhatsApp, akun PPPoE, paket, router, dan tanggal jatuh tempo.
2. Sistem menolak kode atau akun PPPoE yang sudah dipakai di tenant itu.
3. Pelanggan langsung berstatus aktif. Valreta tidak membuat akun PPPoE di router.

**Mulai V1:** satu pelanggan punya lokasi, dan setiap lokasi punya layanan. Impor CSV selalu menampilkan hasil uji coba dulu: baris yang diterima, ditolak, dan alasannya.

## C. Tagihan bulanan

1. Pada hari yang dipilih tenant, sistem membuat **pratinjau**. Belum ada invoice yang terbit.
2. Admin melihat jumlah pelanggan, total, dan daftar yang perlu diperiksa.
3. Admin menekan **Terbitkan**. Sistem membuat invoice di latar belakang.
4. Layar menampilkan hasil: terbit, dilewati, dan gagal, masing-masing dengan alasan.
5. Menekan tombol dua kali atau server mati di tengah jalan tidak membuat tagihan ganda. Proses melanjutkan sisanya.

**Perlu diperiksa** berarti: harga nol, layanan baru dengan prorata, paket yang berubah, atau total yang jauh berbeda dari bulan lalu.

Penerbitan tanpa pratinjau baru boleh dinyalakan setelah dua siklus tanpa selisih.

## D. Pengingat

Jadwal bawaan: 3 hari sebelum jatuh tempo, pada hari jatuh tempo, dan 3 hari sesudahnya.

1. Sistem mencari invoice yang masuk tahapnya hari itu.
2. Pesan dikirim hanya pada jam kirim tenant. Di luar jam itu, pesan menunggu.
3. Sesaat sebelum mengirim, sistem memeriksa lagi apakah invoice sudah lunas.
4. Setiap tahap dikirim sekali per invoice.

Tahap yang terlewat lebih dari sehari tidak disusulkan, supaya pelanggan tidak menerima beberapa pesan sekaligus.

## E. Isolir otomatis

1. Setiap hari sistem mencari layanan dengan tunggakan melewati masa tenggang.
2. Layanan dengan janji bayar, sengketa, atau pengecualian dilewati.
3. Bila jumlahnya melewati batas aman, seluruh proses berhenti dan meminta persetujuan admin.
4. Sisanya masuk antrean isolir. Pelanggan menerima pesan beserta cara membayar.

Setelan awalnya **mode bayangan**: sistem hanya menampilkan siapa yang akan diisolir.

| Pengecualian | Berakhir |
|---|---|
| Janji bayar | Pada tanggal yang dijanjikan |
| Sengketa | Saat admin menutupnya |
| Dikecualikan tetap | Tidak berakhir, alasannya wajib ditulis |

## F. Pembayaran sampai pulih

1. Gateway mengirim kabar pembayaran ke alamat milik tenant.
2. Sistem memeriksa keaslian, invoice, dan jumlahnya.
3. Bila cocok, invoice menjadi lunas satu kali.
4. Bila tidak ada tunggakan lain yang membuatnya terisolir, layanan dibuka dan kuitansi dikirim.

**Selesai bila** router sudah mengembalikan profil normal, bukan saat kabar pembayaran diterima.

## G. Memeriksa gangguan

1. NOC mencari pelanggan dan melihat statusnya. Bila terisolir, penyebabnya tunggakan, bukan jaringan.
2. Bila aktif, NOC menekan **Optik**. Sistem membandingkan redaman dari CPE dan OLT.
3. NOC membaca hasilnya:

| Hasil | Arti | Langkah berikutnya |
|---|---|---|
| `OPTICAL_LOS` | Cahaya hilang | Jalankan triage OLT. Satu ONU menunjuk ke kabel rumah, banyak ONU menunjuk ke jalur bersama |
| `OPTICAL_CRITICAL` | Redaman −27 dBm atau lebih buruk | Jadwalkan teknisi |
| `OPTICAL_WARNING` | Redaman mendekati batas | Pantau, periksa sambungan |
| `OPTICAL_HEALTHY` | Jalur optik baik | Periksa PPPoE, Wi-Fi, atau perangkat pelanggan |
| `NO_SIGNAL_DATA` | Belum ada data | Periksa status tiap sumber |

4. Bila perlu, ADMIN me-reboot CPE. Perintah dibatasi sekali per 60 detik dan dicatat.

Satu sumber yang mati tidak menutup hasil sumber lain.

## H. Mengoreksi tagihan

1. ADMIN memilih invoice, mengisi jumlah dan alasan, lalu membuat credit note.
2. Jumlahnya tidak boleh melebihi sisa invoice. Invoice aslinya tidak berubah.
3. Credit note masuk audit beserta id operatornya.

## I. Ganti paket dan berhenti

- **Ganti paket:** harga baru berlaku pada periode berikutnya. Profil di router berubah saat paket berubah.
- **Berhenti:** admin mengisi tanggal akhir. Layanan tidak ditagih lagi setelah tanggal itu. Riwayat dan tagihan lama tetap tersimpan.
- **Tunggakan saat berhenti:** tetap tercatat dan bisa dibayar. Pembayarannya tidak menghidupkan layanan.

Aturan uang untuk berhenti di tengah periode menunggu keputusan B5 di [IMPLEMENTATION-PLAN](IMPLEMENTATION-PLAN.md#keputusan-terbuka-untuk-pemilik-proyek).

## J. Impor mutasi bank

1. Admin mengunggah file. File yang sama tidak dapat dicatat dua kali.
2. Sistem mengusulkan pasangan berdasarkan nomor invoice, kode pelanggan, lalu jumlah.
3. Admin mengonfirmasi. Tidak ada pembayaran yang dicatat dari usulan saja.
4. Baris tanpa pasangan tetap terlihat sampai dicocokkan atau ditandai bukan pembayaran pelanggan.

## K. Portal pelanggan

1. Pelanggan memasukkan kode pelanggan atau nomor WhatsApp, lalu menerima kode sekali pakai.
2. Jawabannya sama untuk nomor yang terdaftar dan tidak terdaftar.
3. Pelanggan melihat tagihan, membayar, dan mengunduh invoice.
4. Pelanggan yang terisolir tetap bisa membuka portal dan halaman pembayaran.

## Keadaan khusus

| Keadaan | Perilaku |
|---|---|
| Jumlah bayar berbeda dari sisa tagihan | Dicatat sebagai selisih, invoice tidak berubah, admin diberi tahu |
| Bayar ganda | Dicatat untuk ditinjau, tidak hilang |
| Router tidak terjangkau | Antrean mencoba lagi. Layar menulis **Menunggu router**, bukan **Selesai** |
| Pelanggan membayar saat isolir masih mengantre | Isolir dibatalkan |
| Paket berubah di tengah periode | Masa berjalan tidak diubah. Harga baru berlaku pada periode berikutnya |
| Pelanggan aktif di tengah periode | Prorata menurut hari aktif |
| Nomor WhatsApp salah | Pesan berstatus gagal. Tagihan tetap berlaku |
| Gateway pembayaran mati | Pelanggan diberi tahu di halaman bayar. Isolir otomatis ditunda admin lewat saklar |

Kolom **Perilaku** adalah tujuan akhir. Yang sudah berjalan sekarang hanya percobaan ulang router dan status pesan gagal.
