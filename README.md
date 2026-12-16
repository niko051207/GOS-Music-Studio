# GOS Music Studio

Web booking ruangan studio musik. Proyek akhir Pemrograman Web, Go dan MySQL.

- [Dokumen desain](docs/DESAIN.md): cakupan, database, route, aturan, cara kerja tim.
- [Catatan pengerjaan dan keamanan](docs/CATATAN.md): riwayat PR dan kontrol keamanan. Perbarui di setiap PR.
- [Issue](https://github.com/niko051207/GOS-Music-Studio/issues): daftar pekerjaan per anggota.

## Menjalankan

Butuh Go 1.25 atau lebih baru, dan MySQL 8 (misalnya dari Laragon) yang sudah berjalan.

1. Buat database dan isi data contoh. `schema.sql` menghapus data lama.

   ```
   mysql -u root < schema.sql
   mysql -u root gos_studio < seed.sql
   ```

   Di PowerShell, `<` tidak bisa dipakai. Gunakan:

   ```powershell
   Get-Content schema.sql | mysql -u root
   Get-Content seed.sql | mysql -u root gos_studio
   ```

   Kalau database lama ingin dipertahankan, jangan jalankan `schema.sql`. Tambahkan kolom persetujuan sekali saja:

   ```
   mysql -u root gos_studio -e "source migrasi-persetujuan.sql"
   ```

2. Salin `.env.example` menjadi `.env`, lalu sesuaikan `DB_DSN` kalau user atau password MySQL berbeda.

3. Jalankan, lalu buka http://127.0.0.1:8080

   ```
   go run .
   ```

## Akun demo

| Role | Email | Password |
|---|---|---|
| Customer | budi@gos.test | customer123 |
| Admin | sesuai `ADMIN_EMAIL` di `.env` | sesuai `ADMIN_PASSWORD` |

## Struktur

| File | Isi | Pemilik |
|---|---|---|
| `main.go` | konfigurasi, koneksi database, daftar route | bersama |
| `render.go` | `render`, `readJSON`, `writeJSON`, `writeError` | bersama |
| `auth.go` | login, register, session, akun admin | bersama |
| `middleware.go` | `currentUser`, `requireLogin`, `requireAdmin`, `rateLimit`, header keamanan | bersama |
| `rooms.go` | ruangan | Anggota 1 |
| `bookings.go` | booking | Anggota 2 |
| `bookings_approval.go` | persetujuan booking oleh admin | Anggota 2 |
| `bookings_api.go` | API booking | Anggota 2 |
| `schedule.go` | pilihan tanggal dan jam di form booking | Anggota 2 |
| `stageplot.go` | denah alat ruangan | bersama |
| `placeholder.go` | halaman kosong untuk tombol yang belum ada fiturnya | bersama |
| `dashboard.go` | dashboard, ulasan, dan cuaca | Anggota 3 |
| `dashboard_api.go` | API dashboard dan ulasan | Anggota 3 |
| `templates/` | `layout.html` dan satu file per halaman | sesuai fitur |
| `static/style.css` | tampilan | bersama |
| `schema.sql`, `seed.sql` | tabel dan data contoh | bersama |

Halaman baru: buat `templates/<nama>.html` berisi `{{define "content"}} ... {{end}}`,
lalu panggil `render(w, r, "<nama>", data)`. Di template, data ada di `.Data` dan user yang login di `.User`.

## Test

```
go test ./...
go vet ./...
```

Test API booking dan ulasan butuh MySQL dan dilewati kalau `TEST_DB_DSN` kosong. Data test dihapus setelah selesai.
Di PowerShell:

```
$env:TEST_DB_DSN = "root:@tcp(127.0.0.1:3306)/gos_studio?parseTime=true&loc=Asia%2FJakarta"
go test -count=1 -v -run "BookingAPI|Review" .
```
