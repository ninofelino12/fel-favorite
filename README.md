# Favorit — CRUD Link (Go + Neon + Vercel)

Aplikasi ini menyediakan dashboard browser berbahasa Indonesia dan REST API Go untuk mengelola tautan favorit. Backend menggunakan satu Vercel Go Function yang stateless; data disimpan pada Neon PostgreSQL di `tools.favorite_links`. Aplikasi **tidak menjalankan migrasi otomatis** dan tidak mengubah skema database.

## Struktur

- `api/links.go` — API CRUD, validasi URL, autentikasi bearer token, dan akses PostgreSQL melalui GORM.
- `public/index.html` — dashboard pencarian, filter, tambah, ubah, tandai favorit, dan hapus.
- `vercel.json` — pengaturan durasi fungsi Go.

## Persyaratan database

Gunakan proyek Neon **odoo-db**, branch **main**, database **neondb**. Skema yang diharapkan telah dibuat sebelumnya:

- `tools.favorite_links`
- `tools.link_categories`
- `tools.link_tags`
- `tools.favorite_link_tags`

Model Go membaca dan menulis hanya `tools.favorite_links`. Kategori opsional bisa diisi menggunakan ID kategori yang sudah ada. Tabel tag belum dikelola oleh endpoint aplikasi ini.

## Environment variables

Wajib disetel secara terpisah di development lokal dan setiap environment Vercel (Preview/Production):

- `DATABASE_URL` — connection string Neon; gunakan connection string pooled (`-pooler`) dan `sslmode=require` bila tersedia. Jangan commit nilainya.
- `API_TOKEN` — rahasia acak yang panjang. Semua endpoint CRUD memerlukan `Authorization: Bearer <API_TOKEN>`.

Salin `.env.example` ke `.env` untuk pengembangan lokal, lalu isi hanya di mesin lokal. File `.env` sudah diabaikan Git. Jangan menggunakan placeholder contoh sebagai kredensial produksi.

## Endpoint

Semua endpoint berada di `/api/links` dan memerlukan bearer token.

| Metode | URL | Fungsi |
|---|---|---|
| `GET` | `/api/links?limit=50&offset=0` | Daftar tautan; `limit` maksimum 100 |
| `GET` | `/api/links?id=12` | Baca satu tautan |
| `GET` | `/api/links?q=docs&is_favorite=true&category_id=2` | Cari/filter |
| `POST` | `/api/links` | Buat tautan |
| `PUT` atau `PATCH` | `/api/links?id=12` | Ubah field yang dikirim saja |
| `DELETE` | `/api/links?id=12` | Hapus tautan |

Contoh pembuatan:

```sh
curl -X POST "$APP_URL/api/links" \
  -H "Authorization: Bearer $API_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"url":"https://go.dev","title":"Go","description":"Dokumentasi Go","is_favorite":true}'
```

URL hanya menerima skema `http`/`https`. Field update yang didukung: `url`, `title`, `description`, `notes`, `category_id`, `is_favorite`, dan `position`. `category_id: null` melepaskan kategori.

## Deploy ke Vercel

1. Push folder ini ke repository Git yang Anda kendalikan, lalu impor repository sebagai proyek Vercel **atau** gunakan `vercel` CLI dari direktori ini setelah login.
2. Di Project Settings → Environment Variables, set `DATABASE_URL` dan `API_TOKEN` untuk environment yang diperlukan. Gunakan kredensial database least-privilege bila memungkinkan.
3. Deploy, lalu buka URL proyek. Masukkan nilai `API_TOKEN` lewat tombol **Atur token**; dashboard menyimpan token hanya di `sessionStorage` sesi tab tersebut.
4. Verifikasi `GET /api/links` dengan token dan pastikan respons sukses.

Pada sesi ini kode disiapkan secara lokal, tetapi tidak dideploy: akses Vercel untuk scope team saat ini belum tersedia, dan tidak ada kredensial Vercel yang dimasukkan ke source. Environment database/API token juga belum dikonfigurasi di project Vercel.

## Uji lokal

```sh
cp .env.example .env
# Isi DATABASE_URL dan API_TOKEN di .env (jangan commit file ini)
go mod tidy
go test ./...
go vet ./...
go build ./...
```

Jalankan lokal melalui Vercel CLI (`vercel dev`) atau `go run` dengan wrapper HTTP lokal yang memanggil handler. File `api/links.go` merupakan Vercel Function, bukan server Go persisten. Koneksi pool dibuat sekali per function instance dan dibatasi agar sesuai dengan sifat serverless.

## Catatan keamanan

- Jangan publikasikan endpoint sebelum kedua environment variable dikonfigurasi; tanpa `API_TOKEN`, permintaan ditolak.
- Dashboard tidak memiliki sistem akun/otorisasi per pengguna; siapa pun yang memiliki token dapat mengelola semua tautan dalam tabel ini. Jangan membagikan token.
- Simpan token di sesi tab saja dan hindari memakai dashboard pada perangkat bersama.
- Tidak ada Firebase, Gemini, sinkronisasi realtime, atau pengelolaan tag karena tidak dibutuhkan oleh CRUD ini.
