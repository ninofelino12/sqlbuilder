# Panduan Pemakaian SQL Forge

Dokumen ini menjelaskan cara memasang, menjalankan, dan memakai SQL Forge: dari konfigurasi koneksi sampai export dokumentasi, simpan snapshot, dan laporan akses Discord.

> Dokumentasi yang sama — keterangan setiap endpoint beserta contoh curl/JavaScript dan contoh respons yang bisa dicopy — tersedia langsung dari server di **`/api/docs`** (dengan tombol Copy pada tiap blok contoh). Bagian 12 di akhir dokumen ini menjelaskan cara mengambilnya dalam format HTML, JSON, atau Markdown apa adanya dari server yang sedang berjalan.

## Daftar isi

1. [Persiapan](#1-persiapan)
2. [Menjalankan server](#2-menjalankan-server)
3. [Query Explorer](#3-query-explorer)
4. [API metadata](#4-api-metadata)
5. [API query read-only](#5-api-query-read-only)
6. [Export dokumentasi](#6-export-dokumentasi)
7. [Diagram ERD](#7-diagram-erd)
8. [Menyimpan snapshot ke skema tools](#8-menyimpan-snapshot-ke-skema-tools)
9. [Laporan akses ke Discord](#9-laporan-akses-ke-discord)
10. [Cache dan refresh](#10-cache-dan-refresh)
11. [Pemecahan masalah](#11-pemecahan-masalah)
12. [Dokumentasi API dari server](#12-dokumentasi-api-dari-server)

---

## 1. Persiapan

Kebutuhan:

- Go 1.25+
- Akses ke PostgreSQL (Neon, Supabase, RDS, atau lokal)
- Role database dengan hak baca katalog; tambahan hak `CREATE`/`INSERT` bila ingin memakai fitur simpan

Ambil koneksi string dari penyedia database Anda. Contoh Neon:

```
postgresql://user:password@ep-xxx-pooler.us-east-1.aws.neon.tech/neondb?sslmode=require
```

Buat file `.env` di root proyek (file ini sudah di-`.gitignore`):

```
DATABASE_URL=postgresql://user:password@host:5432/dbname?sslmode=require
PORT=8080
DISCORD_WEBHOOK_URL=
```

`run_server.sh` membaca file ini baris per baris secara literal, jadi `&` pada query string DSN tidak akan dianggap operator shell. Nilai boleh diapit tanda kutip ganda atau tunggal; tanda kutip tersebut akan dilepas. Baris kosong dan baris berawalan `#` dilewati.

Build binary:

```bash
go build -o sqlforge ./cmd/sqlforge
```

## 2. Menjalankan server

```bash
./run_server.sh
```

Server akan mencetak:

```
starting sqlforge on :8080
```

dan salah satu dari:

```
DISCORD_WEBHOOK_URL not set; page access reports are disabled
page access reports will be sent to Discord
```

Cek kesehatan server:

```bash
curl http://localhost:8080/health
# {"status":"ok","db_url_set":"true"}
```

Bila `DATABASE_URL` tidak diset, `run_server.sh` berhenti dengan pesan `DATABASE_URL is not set`. Bila variabel itu diset tetapi koneksi gagal, server tetap hidup dan endpoint database akan mengembalikan error 500/503.

Hentikan server dengan `Ctrl+C` (atau `pkill -x sqlforge` bila dijalankan di background).

## 3. Query Explorer

Buka <http://localhost:8080>. Halaman ini terdiri dari panel-panel berikut.

### Panel atas

- **Current schema** — daftar skema dari database (selain `pg_catalog`, `information_schema`, `pg_toast*`, `pg_temp*`). Mengganti pilihan akan memuat ulang metadata dan memperbarui semua tautan export.
- **Refresh metadata** — memaksa ambil ulang metadata dari database (`?refresh=1`), melewati cache.
- **Export metadata** — tautan unduh Markdown, Text, SQL, JSON untuk skema aktif, plus tautan *all schemas* (indeks semua skema dalam Markdown).
- **ERD diagram** — membuka `/erd?schema=<skema aktif>`.
- **Save metadata to tools** — menyimpan snapshot metadata skema aktif (lihat [bagian 8](#8-menyimpan-snapshot-ke-skema-tools)).

### Panel query

- **Table** — tabel pada skema aktif (mengikuti cache metadata).
- **+ Add filter** — menambah baris filter: kolom, operator, nilai. Operator yang tersedia: `=`, `!=`, `>`, `>=`, `<`, `<=`, `LIKE`, `ILIKE`, `IN`. Untuk `IN`, pisahkan nilai dengan koma (contoh: `open,paid,pending`).
- **Relations** — daftar foreign key pada skema. Centang untuk menambahkan `LEFT JOIN` ke tabel tujuan; alias join memakai nama tabel tujuan.
- **Limit / Offset** — default `100` dan `0`. Limit `0` berarti tanpa `LIMIT`.
- **Run query** — mengirim permintaan ke `/api/query`.

Nilai filter di halaman ini dikonversi otomatis: angka dikirim sebagai number, `IN` dikirim sebagai array string, selain itu string.

### Panel hasil

- **Relations by type** — jumlah dan daftar relasi one-to-many, many-to-one, one-to-one, many-to-many untuk skema aktif.
- **Results** — tabel hasil query dan jumlah baris.
- **Generated SQL** — SQL yang benar-benar dieksekusi, termasuk `LIMIT`/`OFFSET`.
- **Bind params** — daftar `$1`, `$2`, ... beserta nilainya.

> Catatan: karena query memakai `SELECT *`, mencentang relasi akan menyertakan kolom dari tabel hasil join, sehingga nama kolom yang sama bisa muncul lebih dari sekali. Untuk analisis detail, gunakan respons JSON `/api/query` yang memisahkan `sql`, `bind_params`, `columns`, dan `rows`.

## 4. API metadata

### `GET /api/metadata`

| Parameter | Default | Keterangan |
|---|---|---|
| `schema` | `public` | Skema yang dibaca |
| `refresh` | — | Isi `1` untuk memaksa reload dari database |

```bash
curl 'http://localhost:8080/api/metadata?schema=odoo_store'
```

Contoh respons (dipotong):

```json
{
  "schema": "public",
  "tables": [
    {
      "name": "orders",
      "schema": "public",
      "columns": [
        {"name": "id", "type": "bigint", "not_null": true, "primary_key": true},
        {"name": "status", "type": "text", "not_null": false, "default": "'open'::text"}
      ],
      "foreign_keys": [
        {
          "primary_key_schema": "public",
          "primary_key_table": "customers",
          "primary_key_column": "id",
          "foreign_key_schema": "public",
          "foreign_key_table": "orders",
          "foreign_key_column": "customer_id"
        }
      ]
    }
  ],
  "relations": {
    "one_to_many": [
      {
        "kind": "one_to_many",
        "from_schema": "public",
        "from_table": "customers",
        "from_columns": ["id"],
        "to_schema": "public",
        "to_table": "orders",
        "to_columns": ["customer_id"]
      }
    ],
    "many_to_one": [],
    "one_to_one": [],
    "many_to_many": []
  }
}
```

Kolom `default` hanya muncul bila kolom punya default. Relasi many-to-many diisi saat ada tabel penghubung dengan dua foreign key; `join_table` menyebut tabel perantara tersebut.

Klasifikasi relasi berasal dari constraint asli:

- **one-to-many / many-to-one** — satu foreign key menghasilkan dua entri: sisi parent → child (one-to-many) dan sisi child → parent (many-to-one).
- **one-to-one** — kolom foreign key (atau gabungannya) membentuk unique constraint/unique index, sehingga hubungannya dua arah satu-satu.
- **many-to-many** — ada unique key yang tersusun dari tepat dua kelompok kolom foreign key yang saling lepas; tabel tersebut dianggap tabel join, dan edge one-to-many/many-to-one miliknya tidak ditampilkan.

### `GET /api/metadata/one-to-many`

Endpoint ini hanya mengembalikan relasi **one-to-many**, dikelompokkan per tabel parent, supaya form CRUD bisa langsung memakai combobox untuk memilih baris parent.

| Parameter | Default | Keterangan |
|---|---|---|
| `schema` | `public` | Skema yang dibaca |
| `table` | — | Filter nama tabel; cocok bila tabel tersebut menjadi parent **atau** child |
| `refresh` | — | Isi `1` untuk memaksa reload dari database |

```bash
curl 'http://localhost:8080/api/metadata/one-to-many?schema=public'
curl 'http://localhost:8080/api/metadata/one-to-many?schema=public&table=transaction_items'
```

Contoh respons (dipotong):

```json
{
  "schema": "public",
  "table": "transaction_items",
  "count": 2,
  "tables": [
    {
      "schema": "public",
      "table": "products",
      "primary_key": ["id"],
      "combobox": {"value_column": "id", "label_column": "name"},
      "children": [
        {
          "schema": "public",
          "table": "transaction_items",
          "foreign_key_columns": ["product_id"],
          "parent_columns": ["id"]
        }
      ]
    },
    {
      "schema": "public",
      "table": "transactions",
      "primary_key": ["id"],
      "combobox": {"value_column": "id", "label_column": "invoice_number"},
      "children": [
        {
          "schema": "public",
          "table": "transaction_items",
          "foreign_key_columns": ["transaction_id"],
          "parent_columns": ["id"]
        }
      ]
    }
  ]
}
```

Arti tiap bagian:

- `table` (level atas group) — tabel **parent**, yaitu sisi "one". Satu baris di tabel ini boleh punya banyak baris child.
- `primary_key` — kolom primary key parent. Bila lebih dari satu kolom, combobox tidak bisa memakai satu nilai tunggal; gunakan pasangan kolom tersebut.
- `combobox` — saran kolom untuk `<select>`: `value_column` untuk `value` option, `label_column` untuk teks yang ditampilkan (diambil dari nama kolom yang umum seperti `name`, `title`, `label`, `username`, `email`; bila tidak ada, kolom teks pertama).
- `children[]` — tabel child beserta kolom foreign key yang harus diisi pada form CRUD dan kolom parent yang menjadi rujukannya.
- `count` — jumlah relasi child yang dikembalikan (bukan jumlah tabel).

Alur pemakaian untuk form CRUD tabel child:

1. Panggil endpoint ini dengan `?table=<tabel child>` untuk mendapatkan daftar parent-nya.
2. Untuk tiap group, ambil opsi combobox dari tabel parent dengan `POST /api/query` (read-only) memakai `combobox.value_column` dan `combobox.label_column`.
3. Simpan nilai `combobox.value_column` yang dipilih ke kolom `foreign_key_columns` pada tabel child.

Contoh JavaScript:

```js
const meta = await fetch('/api/metadata/one-to-many?schema=public&table=transaction_items').then(r => r.json());

for (const group of meta.tables) {
  const options = await fetch('/api/query', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ schema: group.schema, table_name: group.table, limit: 100 }),
  }).then(r => r.json());

  const valueIdx = options.columns.indexOf(group.combobox.value_column);
  const labelIdx = options.columns.indexOf(group.combobox.label_column);
  const select = document.createElement('select');
  select.name = group.children[0].foreign_key_columns[0];
  for (const row of options.rows) {
    const opt = document.createElement('option');
    opt.value = row[valueIdx];
    opt.textContent = labelIdx >= 0 ? row[labelIdx] : row[valueIdx];
    select.appendChild(opt);
  }
  document.querySelector('form').appendChild(select);
}
```

Catatan:

- Endpoint ini hanya membaca metadata; ia tidak membuat, mengubah, atau menghapus data. Penulisan (INSERT/UPDATE/DELETE) tetap menjadi tanggung jawab aplikasi CRUD Anda.
- Hanya relasi one-to-many yang ditampilkan. Untuk one-to-one, many-to-one, dan many-to-many gunakan `GET /api/metadata`.
- Tabel join yang terdeteksi many-to-many tidak muncul di sini; relasinya tersedia pada `many_to_many` di `/api/metadata`.
- Bila `schema` tidak ada atau tidak punya relasi, respons berisi `"count": 0` dan `"tables": []` dengan status 200.

### `GET /api/one-to-many/data`

Mengambil baris tabel child untuk satu baris parent. Endpoint ini hanya membaca data: tidak tersedia `POST`, `PUT`, `PATCH`, atau `DELETE`, dan tidak memerlukan Bearer API key. Pemilihan tabel dan foreign key harus cocok dengan relasi one-to-many yang benar-benar tercatat pada metadata database; nilai `parent_id` dikirim sebagai bind parameter, bukan dirangkai ke SQL.

**Perhatian:** tanpa autentikasi, siapa pun yang dapat menjangkau server dan mengetahui ID parent dapat membaca baris child yang diminta. Endpoint ini mengembalikan semua kolom child. CORS untuk browser lintas domain belum dibuka; origin aplikasi perlu ditentukan terlebih dahulu. Pemanggilan server-to-server tidak bergantung pada CORS.

| Parameter | Wajib | Default | Keterangan |
|---|---:|---|---|
| `schema` | Tidak | `public` | Skema tabel child. |
| `parent_schema` | Tidak | Sama dengan `schema` | Skema tabel parent. |
| `parent_table` | Ya | — | Nama persis tabel parent. |
| `child_table` | Ya | — | Nama persis tabel child. |
| `foreign_key` | Ya | — | Nama kolom FK tunggal di child; diperlukan bila ada beberapa relasi menuju parent yang sama. |
| `parent_id` | Ya | — | Nilai parent yang dicari. Foreign key komposit belum didukung oleh endpoint ini. |
| `limit` | Tidak | `100` | Batas 1–500 baris. |
| `offset` | Tidak | `0` | Batas 0–1.000.000. |

Contoh untuk membaca item transaksi dengan `transactions.id = 42`:

```bash
curl 'http://localhost:8080/api/one-to-many/data?schema=public&parent_table=transactions&child_table=transaction_items&foreign_key=transaction_id&parent_id=42&limit=100&offset=0'
```

Contoh JavaScript:

```js
const params = new URLSearchParams({
  schema: 'public',
  parent_table: 'transactions',
  child_table: 'transaction_items',
  foreign_key: 'transaction_id',
  parent_id: '42',
  limit: '100',
  offset: '0',
});
const response = await fetch('https://HOST-SQL-FORGE/api/one-to-many/data?' + params);
if (!response.ok) throw new Error('HTTP ' + response.status);
const result = await response.json();
console.log(result.rows);
```

`count` adalah jumlah baris pada halaman saat ini (bukan total semua halaman). Respons tidak mengembalikan SQL maupun nilai bind. Request selain `GET` ditolak dengan status `405`; relasi yang tidak cocok dengan foreign key terdaftar ditolak dengan status `400`.

## 5. API query read-only

### `POST /api/query`

Body JSON:

| Field | Tipe | Wajib | Keterangan |
|---|---|---|---|
| `table_name` | string | Ya | Tabel yang dibaca |
| `schema` | string | Tidak | Bila kosong, nama tabel dipakai tanpa kualifikasi skema (mengikuti `search_path`) |
| `filters` | array | Tidak | Daftar `{column, op, value}` |
| `relations` | array | Tidak | Daftar `{foreign_key, as}` untuk `LEFT JOIN` |
| `limit` | number | Tidak | `LIMIT` diterapkan bila `limit > 0` |
| `offset` | number | Tidak | Dipakai bersama `limit`; `offset >= 0` |

Contoh:

```bash
curl -X POST 'http://localhost:8080/api/query' \
  -H 'Content-Type: application/json' \
  -d '{
    "schema": "public",
    "table_name": "orders",
    "filters": [
      {"column": "status", "op": "IN", "value": ["open", "paid"]},
      {"column": "created_at", "op": ">=", "value": "2026-01-01"}
    ],
    "relations": [
      {
        "foreign_key": {
          "primary_key_schema": "public",
          "primary_key_table": "customers",
          "primary_key_column": "id",
          "foreign_key_schema": "public",
          "foreign_key_table": "orders",
          "foreign_key_column": "customer_id"
        },
        "as": "customer"
      }
    ],
    "limit": 25,
    "offset": 0
  }'
```

Respons:

```json
{
  "sql": "SELECT * FROM \"public\".\"orders\" AS \"t\"\nLEFT JOIN \"public\".\"customers\" AS \"customer\" ON \"customer\".\"id\" = \"t\".\"customer_id\"\nWHERE \"t\".\"status\" IN ($1, $2)\n  AND \"t\".\"created_at\" >= $3\nLIMIT $4 OFFSET $5",
  "bind_params": ["open", "paid", "2026-01-01", 25, 0],
  "columns": ["id", "customer_id", "status", "created_at"],
  "rows": [[1, 7, "open", "2026-02-03T10:00:00Z"]],
  "total": 1,
  "limit": 25,
  "offset": 0
}
```

Aturan yang perlu diketahui:

- Query hanya `SELECT`. Tidak ada endpoint yang menerima SQL mentah.
- Setiap identifier divalidasi; identifier yang tidak valid dalam `filters`/`relations` dilewati, bukan dieksekusi.
- Operator yang tidak dikenal diganti menjadi `=`.
- `IN` / `NOT IN` dengan daftar kosong menghasilkan klausa `IN (NULL)` yang selalu tidak cocok.
- `total` dihitung dengan `COUNT(*)` memakai filter yang sama, hanya bila `limit > 0` dan `offset >= 0`; bila tidak, nilainya `0`.
- Nilai `null` pada kolom hasil dikembalikan sebagai `null`; nilai `bytea`/`numeric` dikembalikan sebagai string.

## 6. Export dokumentasi

### `GET /api/metadata/export`

| Parameter | Default | Keterangan |
|---|---|---|
| `schema` | — | Tanpa `schema`, yang diekspor adalah indeks semua skema (Markdown) |
| `format` | `markdown` | `markdown`/`md`, `text`/`txt`, `sql`, `json` |
| `download` | — | Isi `1` untuk mengirim header `Content-Disposition` (unduh file) |

Nama file: `<schema>-metadata.<ext>`; untuk indeks semua skema: `all-metadata.<ext>`. Tanpa `schema`, semua format selain `json` mengembalikan indeks Markdown yang sama, sedangkan `json` mengembalikan peta `nama_skema → metadata` secara langsung tanpa header unduhan.

Contoh:

```bash
# Dokumentasi Markdown skema public
curl -OJ 'http://localhost:8080/api/metadata/export?schema=public&format=markdown&download=1'

# Skrip CREATE TABLE sederhana
curl 'http://localhost:8080/api/metadata/export?schema=public&format=sql'

# Metadata JSON mentah, sama seperti /api/metadata
curl 'http://localhost:8080/api/metadata/export?schema=public&format=json'

# Indeks semua skema
curl 'http://localhost:8080/api/metadata/export?format=markdown'
```

Isi tiap format:

- **Markdown** — judul skema, jumlah tabel, bagian *Relations* per kardinalitas, lalu satu bagian per tabel berisi tabel kolom (Column, Type, Nullable, Default) dan daftar foreign key.
- **Text** — ringkasan yang sama dalam teks rata, cocok untuk diff atau lampiran log.
- **SQL** — `CREATE TABLE` per tabel dengan tipe dari katalog, `NOT NULL`, `DEFAULT`, dan `FOREIGN KEY`. Tipe disederhanakan dan skrip tidak membuat index/constraint lain, jadi tinjau dulu sebelum dipakai.
- **JSON** — objek metadata lengkap, satu skema atau peta `nama_skema → metadata` untuk semua skema.

Format yang tidak dikenal menghasilkan `400` dengan pesan `unsupported format; use markdown, text, sql, or json`.

## 7. Diagram ERD

Halaman: <http://localhost:8080/erd?schema=public>

- Diagram dirender di browser oleh Mermaid 10 dari CDN. Bila CDN diblokir, gunakan **Raw Mermaid** atau **Download .mmd**.
- Setiap tabel menjadi entity; kolom diberi penanda `PK` dan `FK`; tipe dipetakan ke token Mermaid yang aman.
- Panah relasi: `||--o{` (one-to-many), `||--||` (one-to-one), `}o--o{` (many-to-many, label berisi tabel join).
- Tombol **Download .mmd** mengunduh teks Mermaid; **Raw Mermaid** menampilkannya sebagai teks biasa.
- Tombol **Save ERD to tools** menyimpan diagram skema aktif ke database.

Endpoint teksnya:

```bash
# Teks Mermaid
curl 'http://localhost:8080/api/metadata/erd?schema=public'

# Unduh file .mmd
curl -OJ 'http://localhost:8080/api/metadata/erd?schema=public&download=1'
```

Gunakan diagram ini di README atau wiki: tempel blok teks ke dalam fence ` ```mermaid `.

## 8. Menyimpan snapshot ke skema tools

Dua tombol di UI menulis snapshot ke skema `tools`. Skema dan tabel dibuat otomatis pada pemakaian pertama (`CREATE SCHEMA IF NOT EXISTS`, `CREATE TABLE IF NOT EXISTS`). Setiap penyimpanan menambah baris baru; tidak ada penimpaan.

### Tabel `tools."erd-diagram"`

```sql
CREATE TABLE tools."erd-diagram" (
    id bigserial PRIMARY KEY,
    schema_name text NOT NULL,
    diagram text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
```

### Tabel `tools.metadata`

```sql
CREATE TABLE tools.metadata (
    id bigserial PRIMARY KEY,
    schema_name text NOT NULL,
    table_count integer NOT NULL DEFAULT 0,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
```

### Endpoint

```bash
# Simpan ERD
curl -X POST 'http://localhost:8080/api/metadata/erd/save?schema=public'
# {"saved":true,"id":1,"schema":"public","table":"\"tools\".\"erd-diagram\""}

# Simpan metadata
curl -X POST 'http://localhost:8080/api/metadata/save?schema=public'
# {"saved":true,"id":1,"schema":"public","table":"\"tools\".\"metadata\"","table_count":17}
```

Keduanya hanya menerima `POST`; method lain menghasilkan `405`. Bila koneksi database tidak tersedia, responsnya `503`.

Membaca kembali snapshot:

```sql
-- Daftar ERD terbaru
SELECT id, schema_name, created_at, length(diagram) AS diagram_size
FROM tools."erd-diagram"
ORDER BY id DESC;

-- Metadata terbaru beserta jumlah tabelnya
SELECT id, schema_name, table_count, created_at,
       jsonb_pretty(payload) AS metadata
FROM tools.metadata
ORDER BY id DESC
LIMIT 1;
```

Snapshot juga bisa diakses lewat Query Explorer: pilih skema `tools`, lalu baca tabel `metadata` atau `erd-diagram`.

Role database perlu izin berikut agar tombol simpan berfungsi:

```sql
GRANT CREATE ON DATABASE nama_database TO nama_role;
GRANT USAGE, CREATE ON SCHEMA tools TO nama_role;
GRANT SELECT, INSERT ON ALL TABLES IN SCHEMA tools TO nama_role;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA tools TO nama_role;
```

## 9. Laporan akses ke Discord

Isi `DISCORD_WEBHOOK_URL` di `.env` untuk mengaktifkan laporan. URL webhook hanya dibaca dari environment dan tidak pernah ditulis ke kode atau respons.

Perilaku:

- Hanya page view `/` dan `/erd` yang dilaporkan; panggilan API, `/health`, dan aset tidak, supaya satu kali buka halaman tidak membanjiri channel.
- Pengiriman berjalan asinkron melalui antrean berkapasitas 100. Saat antrean penuh, event dibuang; saat webhook lambat, request pengguna tidak ikut tertahan (timeout 5 detik).
- Kegagalan pengiriman hanya dicatat di stdout: `discord report failed: ...`. Aplikasi tetap melayani.
- Laporan dikirim sebagai satu embed berjudul **Page access** berisi method + path, halaman, skema (dari query string, bila ada), status, durasi, IP (header `X-Forwarded-For` bila ada, selain itu alamat socket), referer, dan user agent.

Mengosongkan variabel dan me-restart server akan mematikan fitur ini tanpa perubahan kode.

## 10. Cache dan refresh

- Metadata disimpan di memori per skema dengan TTL **5 menit**.
- `?refresh=1` atau tombol **Refresh metadata** memaksa ambil ulang dari katalog.
- Setelah penyimpanan ERD/metadata berhasil, seluruh cache dihapus agar skema `tools` langsung terlihat.
- Cache hilang saat server restart; tidak ada cache bersama antar instance.

Bila skema berubah di database, tunggu TTL habis atau tekan **Refresh metadata** sebelum membaca metadata baru.

## 11. Pemecahan masalah

| Gejala | Penyebab umum | Solusi |
|---|---|---|
| `DATABASE_URL is not set` saat start | `.env` tidak ada atau variabel kosong | Buat `.env` di root proyek atau `export DATABASE_URL=...` sebelum `./run_server.sh` |
| Server start tetapi semua endpoint database error | Koneksi ditolak, SSL wajib, atau IP belum diizinkan | Uji DSN dengan `psql "$DATABASE_URL" -c 'select 1'`; tambahkan `?sslmode=require` |
| `503 database not configured` | `DATABASE_URL` kosong saat proses start | Isi `DATABASE_URL` lalu restart |
| Metadata error di explorer | Skema tidak ada atau role tidak punya hak baca | Pastikan nama skema benar dan role punya `USAGE` pada skema tersebut |
| Hasil query kosong padahal data ada | Filter `IN` kosong, operator tidak cocok tipe, atau limit/offset salah | Lihat panel *Generated SQL* dan *Bind params*, lalu sesuaikan filter |
| Nama kolom ganda di Results | `SELECT *` dengan relasi join | Gunakan respons JSON, atau jalankan tanpa centang relasi |
| Diagram ERD kosong | CDN Mermaid diblokir atau skema tanpa tabel | Buka **Raw Mermaid**/**Download .mmd**, atau pilih skema lain |
| `Save failed: permission denied for schema tools` | Role tidak boleh membuat/menulis skema `tools` | Jalankan `GRANT` pada [bagian 8](#8-menyimpan-snapshot-ke-skema-tools) |
| `405 method not allowed` saat simpan | Endpoint simpan dipanggil dengan `GET` | Gunakan `curl -X POST` |
| Laporan Discord tidak muncul | `DISCORD_WEBHOOK_URL` kosong atau webhook tidak valid | Cek log start; cari `discord report failed` di stdout; uji URL webhook |
| Perubahan skema tidak terlihat | Cache 5 menit masih berlaku | Tekan **Refresh metadata** atau tambahkan `?refresh=1` |

Log server ditulis ke stderr (log Go) dan stdout (log laporan Discord). Saat dijalankan background, periksa file log proses yang dipakai.

## 12. Dokumentasi API dari server

Bila server sedang berjalan, keterangan pemakaian semua endpoint tersedia langsung di endpoint berikut — contohnya selalu memakai base URL server yang sedang Anda akses, jadi bisa dicopy lalu langsung dijalankan.

| Format | Contoh |
|---|---|
| Halaman HTML dengan tombol **Copy** di setiap blok contoh | `GET /api/docs` (buka di browser) |
| JSON terstruktur (method, parameter, contoh request & respons per endpoint) | `GET /api/docs?format=json` |
| Markdown (siap ditempel ke README/wiki) | `GET /api/docs?format=markdown` |

```bash
# Halaman HTML interaktif: setiap blok contoh punya tombol Copy
open http://localhost:8080/api/docs

# JSON terstruktur semua endpoint
curl 'http://localhost:8080/api/docs?format=json'

# Markdown: simpan sebagai file dokumentasi API
curl 'http://localhost:8080/api/docs?format=markdown' -o api-docs.md
```

Setiap endpoint di halaman tersebut berisi: keterangan fungsi, tabel parameter (nama, posisi query/body, wajib atau tidak, default, arti), contoh pemakaian dengan `curl` dan JavaScript `fetch`, serta contoh respons. Halaman juga mencantumkan daftar endpoint di bagian atas dan konvensi umum (bentuk error `{"error":"pesan"}`, kode status, cache metadata).
