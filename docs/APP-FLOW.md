# APP-FLOW

Langkah pengguna untuk fitur di [PRODUCT-REQUIREMENTS](PRODUCT-REQUIREMENTS.md). Alur A, B, C, E, dan F masih rencana. Alur D sudah ada sebagian: pembayaran Xendit, buka isolir, dan kuitansi.

## A. Tagihan bulanan

1. Pada hari yang dipilih tenant, sistem membuat **pratinjau**. Belum ada invoice yang terbit.
2. Admin melihat jumlah pelanggan, total, dan daftar yang perlu diperiksa.
3. Admin menekan **Terbitkan**. Sistem membuat invoice di latar belakang.
4. Layar menampilkan hasil: terbit, dilewati, dan gagal, masing-masing dengan alasan.
5. Menekan tombol dua kali atau server mati di tengah jalan tidak membuat tagihan ganda. Proses melanjutkan sisanya.

Penerbitan tanpa pratinjau baru boleh dinyalakan setelah dua siklus tanpa selisih.

## B. Pengingat

Jadwal bawaan: 3 hari sebelum jatuh tempo, pada hari jatuh tempo, dan 3 hari sesudahnya. Setiap tahap dikirim sekali per invoice dan hanya pada jam kirim tenant. Sesaat sebelum mengirim, sistem memeriksa lagi apakah invoice sudah lunas.

## C. Isolir otomatis

1. Setiap hari sistem mencari layanan dengan tunggakan melewati masa tenggang.
2. Layanan dengan janji bayar, sengketa, atau pengecualian dilewati.
3. Bila jumlahnya melewati batas aman, seluruh proses berhenti dan meminta persetujuan admin.
4. Sisanya masuk antrean isolir. Pelanggan menerima pesan beserta cara membayar.

Setelan awalnya **mode bayangan**: sistem hanya menampilkan siapa yang akan diisolir.

## D. Pembayaran sampai pulih

1. Gateway mengirim kabar pembayaran ke alamat milik tenant.
2. Sistem memeriksa keaslian, invoice, dan jumlahnya.
3. Bila cocok, invoice menjadi lunas satu kali.
4. Bila tidak ada tunggakan lain yang membuatnya terisolir, layanan dibuka dan kuitansi dikirim.

## E. Impor mutasi bank

Admin mengunggah file. Sistem mengusulkan pasangan berdasarkan nomor invoice, kode pelanggan, lalu jumlah. Admin mengonfirmasi. File yang sama tidak dapat dicatat dua kali.

## F. Portal pelanggan

Pelanggan masuk dengan kode sekali pakai, melihat tagihan, membayar, dan mengunduh invoice. Pelanggan yang terisolir tetap bisa membuka portal.

## Keadaan khusus

| Keadaan | Perilaku |
|---|---|
| Jumlah bayar berbeda dari sisa tagihan | Dicatat sebagai selisih, invoice tidak berubah, admin diberi tahu |
| Bayar ganda | Dicatat untuk ditinjau, tidak hilang |
| Router tidak terjangkau | Antrean mencoba lagi. Layar menulis **Menunggu router**, bukan **Selesai** |
| Pelanggan membayar saat isolir masih mengantre | Isolir dibatalkan |
| Paket berubah di tengah periode | Masa berjalan tidak diubah. Harga baru berlaku pada periode berikutnya |
| Pelanggan aktif di tengah periode | Prorata menurut hari aktif |
