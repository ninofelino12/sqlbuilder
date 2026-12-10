# SQL Forge

SQL Forge adalah aplikasi web Go untuk membaca metadata skema PostgreSQL, menelusuri tabel, membangun query `SELECT` yang aman, mengekspor dokumentasi skema, dan merender diagram ERD Mermaid.

Semua data diambil langsung dari katalog PostgreSQL (`information_schema` dan `pg_constraint`), sehingga relasi yang ditampilkan adalah hasil klasifikasi constraint asli, bukan tebakan.

## Fitur

- **Query Explorer** (`/`) — pilih skema dan tabel, tambah filter, jalankan query read-only, lalu lihat hasil, SQL yang dihasilkan, dan bind param-nya.
- **REST API read-only** (`POST /api/query`) — query dibangun server-side; identifier divalidasi dan di-quote, semua nilai lewat bind parameter.
- **Metadata per skema** (`GET /api/metadata`) — tabel, kolom, foreign key, dan relasi yang dikelompokkan menjadi one-to-many, many-to-one, one-to-one, dan many-to-many.
- **API one-to-many untuk CRUD** (`GET /api/metadata/one-to-many`) — hanya relasi one-to-many, dikelompokkan per tabel parent, lengkap dengan saran kolom `value`/`label` combobox.
- **Dokumentasi API interaktif** (`/api/docs`) — keterangan pemakaian semua endpoint dengan contoh curl/JavaScript dan contoh respons, masing-masing ada tombol Copy yang menyalin syntax-nya.
- **Cache metadata** — disimpan di memori dengan TTL 5 menit per skema, bisa dipaksa reload dengan tombol *Refresh metadata* atau `?refresh=1`.
- **Export dokumentasi** (`GET /api/metadata/export`) — format Markdown (default), Text, SQL, dan JSON; tanpa `schema` akan menghasilkan indeks semua skema.
- **ERD Mermaid** (`/erd`, `GET /api/metadata/erd`) — diagram dirender di browser, atau diunduh sebagai file `.mmd`.
- **Simpan snapshot ke database** — ERD ke `tools."erd-diagram"` dan metadata ke `tools.metadata`; skema dan tabel dibuat otomatis bila belum ada.
- **Laporan akses halaman ke Discord** — page view `/` dan `/erd` dikirim asinkron ke webhook (opsional).

## Kebutuhan

- Go 1.25 atau lebih baru
- PostgreSQL yang dapat diakses dari mesin ini (mis. Neon, Supabase, atau PostgreSQL lokal)
- Koneksi database dengan hak baca metadata dan, bila ingin memakai tombol simpan, hak `CREATE`/`INSERT` pada skema `tools`

## Mulai cepat

```bash
git clone https://github.com/ninofelino12/sqlbuilder.git
cd sqlbuilder
go build -o sqlforge ./cmd/sqlforge

cat > .env <<'EOF'
DATABASE_URL=postgresql://user:password@host:5432/dbname?sslmode=require
PORT=8080
# Opsional, kosongkan untuk menonaktifkan laporan akses
DISCORD_WEBHOOK_URL=
EOF

./run_server.sh
```

Buka <http://localhost:8080>. Untuk keterangan pemakaian semua endpoint beserta contoh yang siap dicopy, buka <http://localhost:8080/api/docs>.

`.env` dibaca oleh `run_server.sh` secara literal per baris, sehingga karakter `&`, `?`, dan `#` di dalam `DATABASE_URL` tetap menjadi bagian nilai. File ini sudah masuk `.gitignore` — jangan pernah menaruh kredensial di kode atau di file yang ter-commit.

## Konfigurasi

| Variabel | Wajib | Default | Keterangan |
|---|---|---|---|
| `DATABASE_URL` | Ya | — | DSN PostgreSQL, mis. `postgresql://user:pass@host:5432/db?sslmode=require` |
| `PORT` | Tidak | `8080` | Port HTTP server |
| `DISCORD_WEBHOOK_URL` | Tidak | — | Bila diisi, page view `/` dan `/erd` dilaporkan ke webhook Discord |
| `ENABLE_SNAPSHOT_WRITES` | Tidak | `false` | Harus bernilai `true` untuk mengaktifkan endpoint simpan ERD dan metadata |

Bila `DATABASE_URL` kosong, server tetap berjalan dan `/health` tetap merespons, tetapi endpoint yang membutuhkan database akan mengembalikan error.

## Deploy ke Vercel

Repo ini memakai Go runtime Vercel dengan server `net/http` yang mendengarkan port dari environment `PORT`. Entrypoint Vercel ada di `cmd/server/main.go`, salah satu path yang dikenali builder Go. File `vercel.json` menetapkan framework `go` dan build command yang menghasilkan executable `sqlforge` di root proyek. Hubungkan repo `ninofelino12/sqlbuilder` ke Vercel; Go runtime akan membaca versi dari directive `go` di `go.mod`.

Tambahkan `DATABASE_URL` pada Vercel Project Settings → Environment Variables hanya setelah memilih database. `DISCORD_WEBHOOK_URL` bersifat opsional. Jangan commit nilai secret. Tanpa `DATABASE_URL`, halaman dan health check tetap berjalan, sedangkan endpoint database tidak berfungsi. **Aplikasi belum memiliki autentikasi/otorisasi; jangan hubungkan database berisi data sensitif atau membuka deployment publik dengan akses database sebelum menambahkan kontrol akses.** Endpoint snapshot mati secara default dan tetap memerlukan database yang punya izin tulis bila `ENABLE_SNAPSHOT_WRITES=true`.

## Endpoint

| Method | Path | Fungsi |
|---|---|---|
| GET | `/health` | Status server dan apakah `DATABASE_URL` terisi |
| GET | `/` | Halaman Query Explorer |
| GET | `/erd` | Halaman diagram ERD |
| GET | `/api/metadata` | Metadata satu skema (`?schema=`, `?refresh=1`) |
| GET | `/api/metadata/one-to-many` | Hanya relasi one-to-many, dikelompokkan per parent + saran kolom combobox (`?schema=`, `?table=`, `?refresh=1`) |
| GET | `/api/metadata/export` | Export dokumentasi (`?schema=`, `?format=`, `?download=1`) |
| GET | `/api/metadata/erd` | Teks Mermaid ERD (`?schema=`, `?download=1`) |
| POST | `/api/metadata/erd/save` | Simpan ERD ke `tools."erd-diagram"` (`?schema=`) |
| POST | `/api/metadata/save` | Simpan metadata ke `tools.metadata` (`?schema=`) |
| POST | `/api/query` | Jalankan query read-only yang dibangun server |
| GET | `/api/docs` | Dokumentasi semua endpoint + contoh yang bisa dicopy (`?format=json|markdown`) |

Contoh singkat:

```bash
curl 'http://localhost:8080/api/metadata?schema=public'
curl 'http://localhost:8080/api/metadata/one-to-many?schema=public&table=orders'
curl 'http://localhost:8080/api/metadata/export?schema=public&format=markdown&download=1' -O
curl -X POST 'http://localhost:8080/api/metadata/save?schema=public'
curl -X POST 'http://localhost:8080/api/query' \
  -H 'Content-Type: application/json' \
  -d '{"schema":"public","table_name":"orders","limit":10}'
```

Panduan pemakaian lengkap ada di [docs/pemakaian.md](docs/pemakaian.md). Dokumentasi API yang sama juga bisa dibuka langsung dari server di `/api/docs` (HTML, `?format=json`, atau `?format=markdown`).

## Struktur proyek

```
cmd/sqlforge/main.go     entrypoint: koneksi DB, routing, middleware laporan akses
internal/db/             loader metadata + cache, klasifikasi relasi, builder query
internal/handler/        HTTP handler, halaman explorer/ERD, export, simpan snapshot
run_server.sh            memuat .env lalu menjalankan ./sqlforge
push.sh                  commit + push dengan pesan kustom atau --dry-run
docs/                    dokumentasi pemakaian
```

## Keamanan

- Endpoint query menjalankan `SELECT` dalam transaksi PostgreSQL read-only dengan timeout 15 detik; tidak ada endpoint yang menerima SQL mentah dari klien.
- Setiap identifier (skema, tabel, kolom, alias) divalidasi lalu di-quote; nilai selalu dikirim sebagai bind parameter (`$1`, `$2`, ...).
- Query hanya boleh memakai tabel, kolom, dan foreign key yang tercatat di metadata. Pagination dibatasi maksimal 500 baris per halaman, dengan batas body 1 MiB.
- Endpoint simpan snapshot mati secara default; aktifkan hanya dengan `ENABLE_SNAPSHOT_WRITES=true`. Endpoint tersebut hanya menulis ke skema `tools` dengan pernyataan tetap dan parameter terikat.
- `DISCORD_WEBHOOK_URL` dan `DATABASE_URL` hanya dibaca dari environment, tidak pernah ditulis ke log atau respon.

## Pengembangan

```bash
go build -o sqlforge ./cmd/sqlforge   # build
go vet ./...                          # lint
gofmt -w cmd internal                 # format
```

## Lisensi

Belum ditentukan.
