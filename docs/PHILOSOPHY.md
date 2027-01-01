# PHILOSOPHY

Alasan Valreta ada, hal yang dipegang, dan cara memilih bila dua hal baik saling bertentangan. Fitur dan angkanya ada di [PRODUCT-REQUIREMENTS](PRODUCT-REQUIREMENTS.md).

## Arti nama

**Valreta** berasal dari *valo*, cahaya dalam bahasa Finlandia, dan *rete*, jaringan dalam bahasa Latin.

- **Cahaya** adalah sinyal yang berjalan di serat optik. Cahaya juga membuat keadaan terlihat: siapa yang sudah bayar, siapa yang terputus, dan apa sebabnya.
- **Jaringan** adalah kabel, router, dan OLT. Jaringan juga berarti orang yang terhubung lewatnya: pelanggan, admin, NOC, dan pemilik ISP.

Ringkasnya: **membuat jaringan dan usahanya terlihat jelas, lalu bertindak dengan hati-hati.**

## Mengapa dibuat

ISP kecil dan menengah mengurus dua hal yang saling bergantung, yaitu jaringan dan uang. Keduanya sering dicatat di tempat terpisah. Akibatnya paling terasa oleh pelanggan: sudah membayar tetapi masih terputus, atau terputus tanpa tahu sebabnya.

Valreta menyatukan keduanya. Tagihan tahu keadaan layanan, dan layanan tahu keadaan tagihan. Orang yang menjaga jaringan tidak perlu menebak, dan pelanggan tidak perlu meminta haknya dua kali.

## Yang dipegang

Sebagian wujud di bawah sudah ada dan sebagian masih rencana. Tahapnya ada di [IMPLEMENTATION-PLAN](IMPLEMENTATION-PLAN.md).

### 1. Layanan pelanggan lebih penting daripada kecepatan menagih

Memutus orang yang sudah membayar lebih buruk daripada terlambat memutus orang yang belum membayar. Bila data meragukan, sistem tidak memutus.

*Wujudnya:* mode bayangan, batas aman, dan pengecualian pada isolir otomatis.

*Harganya:* sebagian penunggak terputus lebih lambat.

### 2. Uang harus bisa dijelaskan

Setiap rupiah punya asal yang bisa ditelusuri. Tagihan yang sudah terbit tidak diubah diam-diam. Kesalahan diperbaiki dengan catatan baru.

*Wujudnya:* bilangan bulat rupiah, tarif yang dikunci saat terbit, credit note, dan pratinjau.

*Harganya:* koreksi butuh satu langkah tambahan.

### 3. Tampilkan keadaan sebenarnya

"Masuk antrean" tidak ditulis "selesai". "Tidak tahu" tidak ditulis "normal". Layar yang jujur lebih berguna daripada layar yang semuanya hijau.

*Wujudnya:* status **Menunggu router**, sumber diagnosis yang masing-masing punya status, dan alasan pada setiap kegagalan.

*Harganya:* layar kadang menunjukkan hal yang belum beres.

### 4. Otomatis setelah dipercaya

Mesin mengerjakan hal yang berulang. Orang memutuskan hal yang berdampak besar. Otomatisasi mendapat izin setelah hasilnya terbukti, bukan sejak hari pertama.

*Wujudnya:* pratinjau dulu, lalu dua siklus tanpa selisih, baru penerbitan otomatis. Selalu ada saklar mati.

*Harganya:* manfaat penuh baru terasa setelah beberapa siklus.

### 5. Sentuh jaringan sesedikit mungkin

Membaca lebih dulu, menulis hanya bila perlu. Jaringan harus tetap berjalan walaupun Valreta mati.

*Wujudnya:* OLT hanya dibaca, aksi router dibatasi pada isolir dan buka isolir, dan login pelanggan tidak bergantung pada server Valreta.

*Harganya:* sebagian pekerjaan tetap dilakukan lewat alat lain.

### 6. Cukup kecil untuk dipahami

Satu binary, satu database, dan satu server. Seorang teknisi harus bisa memasang, mencadangkan, dan memulihkannya sendiri.

*Wujudnya:* tanpa Redis, tanpa microservice, dan dependensi yang sedikit.

*Harganya:* ada batas ukuran. Batas itu diukur lebih dulu sebelum teknologinya diganti.

### 7. Data milik tenant

Data, uang, dan kredensial adalah milik ISP yang memakainya. Valreta menjaganya, tidak menahannya.

*Wujudnya:* data antar-tenant terpisah, dana langsung masuk ke akun gateway tenant, kredensial tidak bisa dibaca kembali, dan data bisa diekspor.

*Harganya:* kredensial yang hilang harus diisi ulang, karena tidak ada yang bisa melihatnya.

## Bila bertentangan

Yang lebih atas menang:

1. Keamanan data dan pemisahan tenant
2. Kebenaran uang
3. Layanan pelanggan tetap menyala
4. Kejelasan bagi operator
5. Kecepatan dan kenyamanan
6. Kelengkapan fitur

Contoh: server mati di tengah penerbitan. Melanjutkan dengan cepat tetapi berisiko ganda kalah dari memeriksa dulu mana yang sudah terbit, karena nomor 2 di atas nomor 5.

## Cara Valreta berbicara

Seperti rekan NOC yang tenang: singkat, jujur, dan memberi langkah berikutnya.

| Keadaan | Jangan | Tulis |
|---|---|---|
| Router tidak terjangkau | Terjadi kesalahan | Router belum menjawab. Dicoba lagi otomatis |
| Pelanggan menunggak | Layanan diblokir karena menunggak | Layanan dijeda karena tagihan belum lunas. Setelah dibayar, layanan pulih otomatis |
| Aksi besar | Yakin? | Isolir 12 layanan? Tiga contoh teratas ada di bawah |
| Data belum ada | Kosong | Belum ada pelanggan. Tambah atau impor dari CSV |

Pesan ke pelanggan tidak menyalahkan dan tidak mengancam. Nama serta nomor kontak ISP harus tercantum.

## Uji sebelum menambah fitur

Fitur baru dikerjakan bila semua jawabannya ya:

1. Apakah ada pengguna di [PRODUCT-REQUIREMENTS](PRODUCT-REQUIREMENTS.md) yang membutuhkannya sekarang?
2. Apakah akibat terburuknya diketahui dan bisa dihentikan?
3. Apakah hasilnya bisa dijelaskan kepada pelanggan yang bertanya?
4. Apakah aman bila dijalankan dua kali?
5. Apakah satu teknisi masih bisa merawatnya?
