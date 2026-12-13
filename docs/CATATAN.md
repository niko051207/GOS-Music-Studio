# Catatan Pengerjaan dan Keamanan

Bahan presentasi. Setiap PR ikut memperbarui file ini: tambah satu baris di riwayat,
dan tambahkan kontrol keamanan baru kalau ada.

## 1. Alur kerja

Setiap pekerjaan mengikuti alur yang sama, termasuk perubahan dokumen.

```
Issue  ->  Branch dari main  ->  Commit  ->  Pull request (Closes #n)  ->  Review  ->  Merge
```

1. **Issue.** Berisi tujuan, checklist, dan kriteria selesai. Di-assign ke pemiliknya dan masuk project board.
2. **Branch.** Satu issue satu branch: `fitur/<nama>` untuk kode, `docs/<nama>` untuk dokumen.
   Tidak ada commit langsung ke `main`.
3. **Pull request.** Deskripsi berisi apa yang diubah, apa yang sudah dicek, dan `Closes #n`.
4. **Merge.** Setelah merge, issue tertutup otomatis, kartu di board pindah ke Done, dan branch dihapus.

Sebelum PR dibuka: `go vet ./...` dan `go test ./...` harus lolos, lalu aplikasi dijalankan dan dicek di browser.

## 2. Riwayat

| Tanggal | Issue | Branch | PR | Isi |
|---|---|---|---|---|
| 10 Des | — | `main` | — | Dokumen desain awal (commit pertama, sebelum aturan branch dipakai) |
| 12 Des | #10 | `docs/pembagian-tim` | #11 | Pembagian anggota, aturan branch dan PR, jadwal baru |
| 12 Des | #1 | `fitur/kerangka` | #12 | Kerangka Go, koneksi MySQL, fungsi bersama, `schema.sql`, `seed.sql` |
| 12 Des | #13 | `docs/catatan` | #14 | Catatan ini |
| 12 Des | #2 | `fitur/login` | #15 | Register, login, logout, token API, role, CSRF, header keamanan, rate limit |

## 3. Keamanan

| Kontrol | Ancaman yang dicegah | Lokasi | Sejak |
|---|---|---|---|
| Timeout baca header, baca body, tulis, dan idle | Koneksi lambat yang sengaja menahan server (Slowloris) | `main.go`, `http.Server` | #12 |
| Body JSON maksimal 1 MB, lalu semua body termasuk form | Request raksasa yang menghabiskan memori | `render.go` `readJSON`; `middleware.go` `limitBody` | #12, #15 |
| Field JSON yang tidak dikenal ditolak | Mass assignment, misalnya mengirim `"role":"admin"` | `render.go`, `readJSON` | #12 |
| Pesan error umum ke user, detail hanya di log | Bocornya struktur database atau kode lewat pesan error | `render.go`, `serverError` | #12, #15 |
| Folder `/static/` tidak menampilkan daftar isi | Orang luar melihat file apa saja yang ada di server | `main.go`, `staticFiles` | #12 |
| Template memakai `html/template` | XSS: teks dari user di-escape otomatis | `render.go` | #12 |
| Konfigurasi dan password di `.env`, file itu di-`.gitignore` | Password database dan admin ikut ter-upload ke GitHub | `.gitignore`, `.env.example` | #12 |
| Server mendengar di `127.0.0.1` secara default | Aplikasi development terbuka ke jaringan lain | `.env.example`, `ADDR` | #12 |
| Password disimpan sebagai hash bcrypt | Password asli terbaca kalau database bocor | `auth.go`, `register` | #15 |
| Password 8 sampai 72 karakter | Password lemah; bcrypt diam-diam memotong setelah 72 byte | `auth.go`, `validateRegister` | #15 |
| Pesan login sama untuk email tidak terdaftar dan password salah, dan bcrypt tetap dijalankan | Penyerang menebak email mana yang terdaftar, dari pesan maupun dari waktu respons | `auth.go`, `authenticate` | #15 |
| Register selalu membuat role `customer` | User mendaftarkan diri sebagai admin | `auth.go`, `register` | #15 |
| Akun admin dari environment variable, bukan dari kode | Password admin tertulis di GitHub | `auth.go`, `ensureAdmin` | #15 |
| Token session acak 128 bit (`crypto/rand`) | Token ditebak | `auth.go`, `createSession` | #15 |
| Database hanya menyimpan hash SHA-256 token | Isi tabel `sessions` yang bocor dipakai untuk login | `auth.go`, `hashToken` | #15 |
| Session berlaku 24 jam dan dihapus saat logout | Token curian dipakai selamanya | `auth.go`, `createSession`, `logout` | #15 |
| Token baru setiap login | Session fixation | `auth.go`, `startSession` | #15 |
| Cookie `HttpOnly`, `SameSite=Lax`, `Secure` saat HTTPS | Token dicuri lewat JavaScript (XSS) atau ikut terkirim dari situs lain | `auth.go`, `startSession` | #15 |
| Cek CSRF bawaan Go (`http.CrossOriginProtection`) | Situs lain mengirim form POST atas nama user yang sedang login | `main.go`, `routes` | #15 |
| API hanya menerima `Authorization: Bearer`, tidak menerima cookie | CSRF ke API | `middleware.go`, `sessionToken` | #15 |
| `requireLogin` dan `requireAdmin` | Halaman atau API dibuka tanpa login, atau customer membuka fitur admin | `middleware.go` | #15 |
| Login dibatasi 5 percobaan per menit per IP, gabungan web dan API | Menebak password berulang-ulang (brute force) | `auth.go` `registerAuthRoutes`; `middleware.go` `limiter` | #15 |
| IP diambil dari koneksi, bukan header `X-Forwarded-For` | Penyerang memalsukan IP untuk lolos dari rate limit | `middleware.go`, `clientIP` | #15 |
| Header `Content-Security-Policy` | Script dari luar dijalankan di halaman (XSS) | `middleware.go`, `securityHeaders` | #15 |
| Header `X-Frame-Options: DENY` dan `frame-ancestors 'none'` | Halaman dimasukkan ke iframe situs lain (clickjacking) | `middleware.go`, `securityHeaders` | #15 |
| Header `X-Content-Type-Options: nosniff` | Browser salah menebak jenis file lalu menjalankannya | `middleware.go`, `securityHeaders` | #15 |
| Query memakai parameter `?` | SQL injection | semua query di `auth.go` | #15 |

Rencana yang belum dikerjakan (lihat `docs/DESAIN.md` bagian 7 sampai 9):
cek pemilik data, validasi input fitur, anti bentrok booking dengan transaksi, timeout API eksternal.

### Alur login

```
Browser                         Server                              Database
POST /login (email, password) -> rate limit, cek CSRF
                                 cari user, bandingkan bcrypt     -> users
                                 buat token acak, simpan hash-nya -> sessions
                              <- Set-Cookie: session=<token> (HttpOnly)
GET /halaman (cookie)         -> hash token, cari session aktif   -> sessions JOIN users
                                 simpan user di context request
                                 requireLogin / requireAdmin
```

API sama, hanya token didapat dari `POST /api/login` dan dikirim lewat header `Authorization: Bearer <token>`.

## 4. Pertanyaan yang mungkin muncul

**Kenapa tidak pakai framework?**
`net/http` di Go sudah mendukung route dengan method dan parameter (`GET /rooms/{id}`).
Lebih sedikit dependensi berarti lebih sedikit kode pihak ketiga yang perlu dipercaya.

**Kenapa token di database di-hash, padahal token sudah acak?**
Kalau isi tabel `sessions` bocor, penyerang hanya mendapat hash. Hash tidak bisa dipakai
sebagai cookie, jadi tidak bisa dipakai untuk login.

**Kenapa SHA-256 untuk token, tapi bcrypt untuk password?**
Password dibuat manusia dan mudah ditebak, jadi butuh hash yang sengaja lambat (bcrypt).
Token berisi 128 bit acak yang mustahil ditebak, jadi hash cepat sudah cukup.

**Kenapa API tidak menerima cookie?**
Browser mengirim cookie secara otomatis, termasuk dari situs lain, dan itulah yang membuat CSRF
mungkin terjadi. Header `Authorization` harus diisi sengaja oleh pemanggil.

**Kenapa file dipisah per anggota?**
Supaya tiga orang bisa bekerja paralel tanpa sering konflik saat merge.
File bersama hanya diubah satu orang.

**Kenapa seed memakai `CURDATE()`?**
Supaya data contoh selalu punya satu booking yang sudah lewat dan satu yang mendatang,
kapan pun database diimpor ulang.
