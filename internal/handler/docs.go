package handler

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strings"
)

// apiParam describes one query parameter or request-body field.
type apiParam struct {
	Name        string `json:"name"`
	In          string `json:"in"` // "query" or "body"
	Required    bool   `json:"required"`
	Default     string `json:"default,omitempty"`
	Description string `json:"description"`
}

// apiExample is one copy-pasteable usage snippet.
type apiExample struct {
	Title    string `json:"title"`
	Language string `json:"language"` // bash, javascript, json, text, ...
	Code     string `json:"code"`
}

// apiEndpoint documents one route served by this server.
type apiEndpoint struct {
	Method          string       `json:"method"`
	Path            string       `json:"path"`
	Title           string       `json:"title"`
	Description     string       `json:"description"`
	Params          []apiParam   `json:"parameters"`
	RequestExamples []apiExample `json:"request_examples"`
	Response        *apiExample  `json:"response_example,omitempty"`
}

// defaultBaseURL is replaced with the actual request origin at render time,
// so every example can be copied and run as-is against this server.
const defaultBaseURL = "http://localhost:8080"

// APIDocs serves usage documentation for every endpoint: description,
// parameters, copyable examples (curl / fetch), and a response sample.
// GET /api/docs                HTML page (default)
// GET /api/docs?format=json     structured JSON
// GET /api/docs?format=markdown Markdown text
func (s *Service) APIDocs(w http.ResponseWriter, r *http.Request) {
	base := requestBase(r)
	endpoints := apiEndpoints(base)

	switch strings.ToLower(r.URL.Query().Get("format")) {
	case "json":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"base_url":  base,
			"endpoints": endpoints,
		})
		return
	case "markdown", "md":
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Write([]byte(buildAPIDocsMarkdown(base, endpoints)))
		return
	}

	data := struct {
		BaseURL   string
		Endpoints []apiEndpoint
	}{
		BaseURL:   base,
		Endpoints: endpoints,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := docsTemplate.ExecuteTemplate(w, "docs", data); err != nil {
		http.Error(w, "failed to render API docs", http.StatusInternalServerError)
	}
}

// requestBase returns the origin of this request (scheme + host).
func requestBase(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
		scheme = strings.ToLower(proto)
	}
	return scheme + "://" + r.Host
}

// substituteBase swaps the placeholder base URL in every example for the
// real origin of the current request.
func substituteBase(endpoints []apiEndpoint, base string) []apiEndpoint {
	out := make([]apiEndpoint, len(endpoints))
	for i, ep := range endpoints {
		out[i] = ep
		sub := func(code string) string { return strings.ReplaceAll(code, defaultBaseURL, base) }
		for j := range out[i].RequestExamples {
			out[i].RequestExamples[j].Code = sub(out[i].RequestExamples[j].Code)
		}
		if out[i].Response != nil {
			resp := *ep.Response
			resp.Code = sub(resp.Code)
			out[i].Response = &resp
		}
	}
	return out
}

func bash(title, code string) apiExample {
	return apiExample{Title: title, Language: "bash", Code: code}
}
func js(title, code string) apiExample {
	return apiExample{Title: title, Language: "javascript", Code: code}
}
func sample(lang, code string) *apiExample {
	return &apiExample{Title: "Contoh respons", Language: lang, Code: code}
}

// apiEndpoints is the single source of truth for the docs page. The examples
// use defaultBaseURL as a placeholder; APIDocs replaces it with the real
// origin so the snippets work when copied verbatim.
func apiEndpoints(base string) []apiEndpoint {
	endpoints := []apiEndpoint{
		{
			Method:      "GET",
			Path:        "/health",
			Title:       "Status server",
			Description: "Cek apakah server hidup dan apakah DATABASE_URL terisi. Endpoint ini satu-satunya yang tetap merespons walau database belum dikonfigurasi.",
			RequestExamples: []apiExample{
				bash("curl", "curl '"+defaultBaseURL+"/health'"),
				js("JavaScript (fetch)", "const res = await fetch('"+defaultBaseURL+"/health');\nconst data = await res.json();\nconsole.log(data); // { status: 'ok', db_url_set: 'true' }"),
			},
			Response: sample("json", `{
  "status": "ok",
  "db_url_set": "true"
}`),
		},
		{
			Method:      "GET",
			Path:        "/api/metadata",
			Title:       "Metadata satu skema",
			Description: "Kembalikan tabel, kolom, foreign key, dan relasi satu skema PostgreSQL. Relasi dikelompokkan menjadi one_to_many, many_to_one, one_to_one, dan many_to_many. Hasil di-cache di memori 5 menit per skema; pakai refresh=1 untuk memaksa baca ulang katalog.",
			Params: []apiParam{
				{Name: "schema", In: "query", Default: "public", Description: "Skema yang dibaca dari PostgreSQL."},
				{Name: "refresh", In: "query", Default: "0", Description: "Isi 1 untuk melewati cache dan memuat metadata ulang dari katalog."},
			},
			RequestExamples: []apiExample{
				bash("curl", "curl '"+defaultBaseURL+"/api/metadata?schema=public'"),
				bash("curl, paksa reload cache", "curl '"+defaultBaseURL+"/api/metadata?schema=public&refresh=1'"),
				js("JavaScript (fetch)", "const res = await fetch('"+defaultBaseURL+"/api/metadata?schema=public');\nconst meta = await res.json();\nconst tables = meta.tables.map(function (t) { return t.name; });\nconsole.log(tables);"),
			},
			Response: sample("json", `{
  "schema": "public",
  "tables": [
    {
      "name": "users",
      "schema": "public",
      "columns": [
        { "name": "id", "type": "bigint", "not_null": true, "primary_key": true },
        { "name": "username", "type": "character varying", "not_null": true, "primary_key": false }
      ],
      "foreign_keys": []
    }
  ],
  "relations": {
    "one_to_many": [
      {
        "kind": "one_to_many",
        "from_schema": "public",
        "from_table": "users",
        "from_columns": ["id"],
        "to_schema": "public",
        "to_table": "orders",
        "to_columns": ["user_id"]
      }
    ],
    "many_to_one": [ "..." ],
    "one_to_one": [],
    "many_to_many": []
  }
}`),
		},
		{
			Method:      "GET",
			Path:        "/api/metadata/one-to-many",
			Title:       "Relasi one-to-many untuk combobox CRUD",
			Description: "Hanya relasi one-to-many, dikelompokkan per tabel parent (sisi \"one\"). Setiap grup membawa saran kolom combobox: value_column adalah primary key parent pertama, label_column dipilih dari nama kolom yang lazim untuk label (name, title, username, email, code, ...) atau kolom char/text pertama. Filter table mencocokkan parent ATAU child, jadi ?table=<tabel child> langsung memberi daftar parent untuk form tabel child.",
			Params: []apiParam{
				{Name: "schema", In: "query", Default: "public", Description: "Skema yang dibaca."},
				{Name: "table", In: "query", Description: "Filter: hanya grup yang tabel parent atau child-nya cocok (tidak case-sensitive). Kosong = semua relasi one-to-many."},
				{Name: "refresh", In: "query", Default: "0", Description: "Isi 1 untuk melewati cache metadata."},
			},
			RequestExamples: []apiExample{
				bash("curl, semua relasi one-to-many", "curl '"+defaultBaseURL+"/api/metadata/one-to-many?schema=public'"),
				bash("curl, fokus satu tabel child", "curl '"+defaultBaseURL+"/api/metadata/one-to-many?schema=public&table=transaction_items'"),
				js("JavaScript: isi combobox dari endpoint ini", `// 1) Cari parent untuk form tabel child (transaction_items)
const relRes = await fetch('`+defaultBaseURL+`/api/metadata/one-to-many?schema=public&table=transaction_items');
const rel = await relRes.json();
const group = rel.tables[0]; // satu grup = satu combobox

// 2) Ambil baris parent lewat POST /api/query
const optRes = await fetch('`+defaultBaseURL+`/api/query', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({
    schema: 'public',
    table_name: group.table,
    limit: 100
  })
});
const opts = await optRes.json();

// 3) Isi <select> dengan value_column / label_column
const selectEl = document.getElementById('parentSelect');
const valueIdx = opts.columns.indexOf(group.combobox.value_column);
const labelIdx = opts.columns.indexOf(group.combobox.label_column);
opts.rows.forEach(function (row) {
  const option = document.createElement('option');
  option.value = row[valueIdx];
  option.textContent = row[labelIdx];
  selectEl.appendChild(option);
});`),
			},
			Response: sample("json", `{
	"schema": "public",
	"table": "transaction_items",
  "count": 2,
  "tables": [
    {
      "schema": "public",
      "table": "products",
      "primary_key": ["id"],
      "combobox": { "value_column": "id", "label_column": "name" },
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
      "combobox": { "value_column": "id", "label_column": "invoice_number" },
      "children": [
        {
          "schema": "public",
          "table": "transaction_items",
          "foreign_key_columns": ["transaction_id"],
          "parent_columns": ["id"]
        }
      ]
	}
}
}`),
		},
		{
			Method:      "GET",
			Path:        "/api/one-to-many/data",
			Title:       "Baca baris child berdasarkan parent",
			Description: "Mengembalikan baris child untuk satu parent melalui relasi one-to-many yang cocok dengan foreign key nyata pada metadata database. Endpoint hanya menerima GET, tidak memakai Bearer API key, tidak menerima SQL mentah, dan tidak dapat membuat, mengubah, atau menghapus data. Karena tidak ada autentikasi, pemanggil mana pun yang dapat menjangkau server bisa membaca baris yang diminta; CORS browser lintas domain belum diaktifkan sampai origin diberikan.",
			Params: []apiParam{
				{Name: "schema", In: "query", Default: "public", Description: "Skema tabel child."},
				{Name: "parent_schema", In: "query", Default: "schema", Description: "Skema tabel parent; default mengikuti schema."},
				{Name: "parent_table", In: "query", Required: true, Description: "Nama persis tabel parent."},
				{Name: "child_table", In: "query", Required: true, Description: "Nama persis tabel child."},
				{Name: "foreign_key", In: "query", Required: true, Description: "Nama kolom FK tunggal di tabel child yang menunjuk ke parent; wajib untuk membedakan relasi yang punya beberapa FK ke parent yang sama."},
				{Name: "parent_id", In: "query", Required: true, Description: "Nilai kolom parent yang direferensikan. Nilai dikirim sebagai bind parameter."},
				{Name: "limit", In: "query", Default: "100", Description: "Jumlah maksimum baris, antara 1 dan 500."},
				{Name: "offset", In: "query", Default: "0", Description: "Baris yang dilewati, antara 0 dan 1.000.000."},
			},
			RequestExamples: []apiExample{
				bash("curl, child transaksi untuk parent tertentu", "curl '"+defaultBaseURL+"/api/one-to-many/data?schema=public&parent_table=transactions&child_table=transaction_items&foreign_key=transaction_id&parent_id=42&limit=100&offset=0'"),
				js("JavaScript (fetch)", "const params = new URLSearchParams({\n  schema: 'public',\n  parent_table: 'transactions',\n  child_table: 'transaction_items',\n  foreign_key: 'transaction_id',\n  parent_id: '42',\n  limit: '100',\n  offset: '0'\n});\nconst res = await fetch('"+defaultBaseURL+"/api/one-to-many/data?' + params);\nif (!res.ok) throw new Error('HTTP ' + res.status);\nconst data = await res.json();\nconsole.log(data.rows);"),
			},
			Response: sample("json", `{
	"schema": "public",
	"parent_schema": "public",
	"parent_table": "transactions",
	"child_table": "transaction_items",
	"foreign_key": "transaction_id",
	"parent_id": "42",
	"limit": 100,
	"offset": 0,
	"count": 1,
	"rows": [{ "id": 73, "transaction_id": 42, "product_id": 8, "quantity": 2 }]
}`),
		},
		{
			Method:      "GET",
			Path:        "/api/metadata/export",
			Title:       "Export dokumentasi skema",
			Description: "Render metadata sebagai dokumen manusiawi: Markdown (default), Text, SQL, atau JSON. Tanpa parameter schema, respons berisi indeks semua skema di database (JSON mentah untuk format=json). Tambahkan download=1 agar browser/curl mengunduh sebagai file.",
			Params: []apiParam{
				{Name: "schema", In: "query", Description: "Skema yang diekspor. Kosong = indeks semua skema."},
				{Name: "format", In: "query", Default: "markdown", Description: "markdown (alias md), text (alias txt), sql, atau json."},
				{Name: "download", In: "query", Default: "0", Description: "Isi 1 untuk header Content-Disposition attachment dengan nama file <skema>-metadata.<ext>."},
			},
			RequestExamples: []apiExample{
				bash("curl, Markdown tampil di terminal", "curl '"+defaultBaseURL+"/api/metadata/export?schema=public&format=markdown'"),
				bash("curl, unduh file Markdown", "curl -o dokumentasi-public.md '"+defaultBaseURL+"/api/metadata/export?schema=public&download=1'"),
				bash("curl, format SQL", "curl '"+defaultBaseURL+"/api/metadata/export?schema=public&format=sql'"),
				bash("curl, indeks semua skema (JSON)", "curl '"+defaultBaseURL+"/api/metadata/export?format=json'"),
				js("JavaScript (fetch)", "const res = await fetch('"+defaultBaseURL+"/api/metadata/export?schema=public&format=text');\nconst text = await res.text();\nconsole.log(text);"),
			},
			Response: sample("markdown", "# users\n\n| Kolom | Tipe | Not null | PK | Default |\n|---|---|---|---|---|\n| id | bigint | ya | ya | |\n| username | character varying | ya | tidak | |"),
		},
		{
			Method:      "GET",
			Path:        "/api/metadata/erd",
			Title:       "Diagram ERD (Mermaid) sebagai teks",
			Description: "Hasilkan blok erDiagram Mermaid untuk satu skema: entitas per tabel (kolom PK/FK ditandai), lalu garis relasi one-to-many, one-to-one, dan many-to-many. Tempel teks ini ke mermaid.live atau file Markdown apa pun yang mendukung Mermaid.",
			Params: []apiParam{
				{Name: "schema", In: "query", Default: "public", Description: "Skema yang digambar."},
				{Name: "download", In: "query", Default: "0", Description: "Isi 1 untuk mengunduh sebagai file <skema>-erd.mmd."},
			},
			RequestExamples: []apiExample{
				bash("curl, teks Mermaid", "curl '"+defaultBaseURL+"/api/metadata/erd?schema=public'"),
				bash("curl, unduh file .mmd", "curl -o public-erd.mmd '"+defaultBaseURL+"/api/metadata/erd?schema=public&download=1'"),
				js("JavaScript (fetch)", "const res = await fetch('"+defaultBaseURL+"/api/metadata/erd?schema=public');\nconst mermaid = await res.text();\nconsole.log(mermaid);"),
			},
			Response: sample("text", `erDiagram
    users {
        bigint id PK
        varchar username
    }
    orders {
        bigint id PK
        bigint user_id FK
    }
    users ||--o{ orders : "user_id"`),
		},
		{
			Method:      "POST",
			Path:        "/api/metadata/erd/save",
			Title:       "Simpan ERD ke tools.erd-diagram",
			Description: "Hasilkan diagram Mermaid untuk satu skema lalu simpan sebagai baris baru di tools.\"erd-diagram\". Endpoint ini dinonaktifkan kecuali ENABLE_SNAPSHOT_WRITES=true; tabel penyimpanan dibuat saat pertama kali dipakai.",
			Params: []apiParam{
				{Name: "schema", In: "query", Default: "public", Description: "Skema yang digambar dan disimpan."},
			},
			RequestExamples: []apiExample{
				bash("curl", "curl -X POST '"+defaultBaseURL+"/api/metadata/erd/save?schema=public'"),
				js("JavaScript (fetch)", "const res = await fetch('"+defaultBaseURL+"/api/metadata/erd/save?schema=public', { method: 'POST' });\nconst data = await res.json();\nconsole.log(data); // id baris di tools.erd-diagram"),
			},
			Response: sample("json", `{
  "saved": true,
  "id": 3,
  "schema": "public",
  "table": "\"tools\".\"erd-diagram\""
}`),
		},
		{
			Method:      "POST",
			Path:        "/api/metadata/save",
			Title:       "Simpan metadata ke tools.metadata",
			Description: "Simpan snapshot JSON metadata satu skema sebagai baris baru di tools.metadata (schema_name, table_count, payload jsonb). Endpoint ini dinonaktifkan kecuali ENABLE_SNAPSHOT_WRITES=true; tabel penyimpanan dibuat saat pertama kali dipakai.",
			Params: []apiParam{
				{Name: "schema", In: "query", Default: "public", Description: "Skema yang snapshot-nya disimpan."},
			},
			RequestExamples: []apiExample{
				bash("curl", "curl -X POST '"+defaultBaseURL+"/api/metadata/save?schema=public'"),
				js("JavaScript (fetch)", "const res = await fetch('"+defaultBaseURL+"/api/metadata/save?schema=public', { method: 'POST' });\nconst data = await res.json();\nconsole.log(data.table_count + ' tabel tersimpan');"),
			},
			Response: sample("json", `{
  "saved": true,
  "id": 3,
  "schema": "public",
  "table": "\"tools\".\"metadata\"",
  "table_count": 19
}`),
		},
		{
			Method:      "POST",
			Path:        "/api/query",
			Title:       "Jalankan query read-only",
			Description: "Server membangun SELECT dari body JSON; tidak menerima SQL mentah. Tabel, kolom, dan FK dicocokkan dengan metadata, nilai filter memakai bind parameter, lalu SELECT dan hitung total dijalankan dalam transaksi read-only dengan timeout 15 detik. Batas body 1 MiB, 50 filter, 10 relasi, dan 100 nilai per IN list. Pagination selalu dibatasi.",
			Params: []apiParam{
				{Name: "schema", In: "body", Default: "\"public\" (di builder)", Description: "Skema asal tabel."},
				{Name: "table_name", In: "body", Required: true, Description: "Tabel yang dibaca. Wajib diisi."},
				{Name: "filters", In: "body", Description: "Array { column, op, value }. op yang valid: =, !=, >, >=, <, <=, LIKE, ILIKE, NOT LIKE, NOT ILIKE, IN, NOT IN. Untuk IN/NOT IN, value adalah array; kosong menghasilkan kondisi false yang aman."},
				{Name: "relations", In: "body", Description: "Array { foreign_key { primary_key_schema, primary_key_table, primary_key_column, foreign_key_schema, foreign_key_table, foreign_key_column }, as } untuk LEFT JOIN ke tabel parent; as adalah alias hasil join."},
				{Name: "limit", In: "body", Default: "100", Description: "Batas baris; nilai <= 0 memakai 100 dan maksimum 500. Respons menyertakan total baris yang cocok."},
				{Name: "offset", In: "body", Default: "0", Description: "Lewati sejumlah baris; nilai negatif ditolak dan nilai di atas 1.000.000 dibatasi."},
			},
			RequestExamples: []apiExample{
				bash("curl, query sederhana", `curl -X POST '`+defaultBaseURL+`/api/query' \
  -H 'Content-Type: application/json' \
  -d '{"schema":"public","table_name":"transactions","limit":10}'`),
				bash("curl, dengan filter dan relasi (join)", `curl -X POST '`+defaultBaseURL+`/api/query' \
  -H 'Content-Type: application/json' \
  -d '{
    "schema": "public",
    "table_name": "transaction_items",
    "filters": [
      { "column": "quantity", "op": ">=", "value": 2 },
      { "column": "product_id", "op": "IN", "value": [1, 2, 3] }
    ],
    "relations": [
      {
        "foreign_key": {
          "primary_key_schema": "public",
          "primary_key_table": "transactions",
          "primary_key_column": "id",
          "foreign_key_schema": "public",
          "foreign_key_table": "transaction_items",
          "foreign_key_column": "transaction_id"
        },
        "as": "transactions"
      }
    ],
    "limit": 10,
    "offset": 0
  }'`),
				js("JavaScript (fetch)", `const res = await fetch('`+defaultBaseURL+`/api/query', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({
    schema: 'public',
    table_name: 'transactions',
    filters: [ { column: 'status', op: '=', value: 'pending' } ],
    limit: 10,
    offset: 0
  })
});
const data = await res.json();
console.log(data.sql);        // SELECT yang dibangun server
console.log(data.rows);       // array baris (array nilai, urut sesuai columns)
console.log(data.total);      // total baris cocok dengan filter`),
			},
			Response: sample("json", `{
  "sql": "SELECT \"transaction_items\".* FROM \"public\".\"transaction_items\" AS \"transaction_items\" LEFT JOIN \"public\".\"transactions\" AS \"transactions\" ON \"transaction_items\".\"transaction_id\" = \"transactions\".\"id\" WHERE \"transaction_items\".\"quantity\" >= $1 AND \"transaction_items\".\"product_id\" IN ($2, $3, $4) LIMIT 10 OFFSET 0",
  "bind_params": [2, 1, 2, 3],
  "rows": [[1, 1, 5, 2, "25000.00"]],
  "columns": ["id", "transaction_id", "product_id", "quantity", "price"],
  "total": 42,
  "limit": 10,
  "offset": 0
}`),
		},
		{
			Method:      "GET",
			Path:        "/",
			Title:       "Halaman Query Explorer",
			Description: "Halaman web interaktif: pilih skema dan tabel, tambah filter dan relasi (join), lalu jalankan query. SQL yang dihasilkan dan bind param-nya ditampilkan di bawah hasil.",
			Params: []apiParam{
				{Name: "schema", In: "query", Default: "public", Description: "Skema awal yang dipilih di halaman."},
			},
			RequestExamples: []apiExample{
				bash("Buka di browser", "curl -I '"+defaultBaseURL+"/'"),
			},
		},
		{
			Method:      "GET",
			Path:        "/erd",
			Title:       "Halaman diagram ERD",
			Description: "Halaman web yang me-render diagram Mermaid satu skema langsung di browser, lengkap dengan unduhan .mmd dan tombol simpan ke tools.erd-diagram.",
			Params: []apiParam{
				{Name: "schema", In: "query", Default: "public", Description: "Skema yang digambar."},
			},
			RequestExamples: []apiExample{
				bash("Buka di browser", "curl -I '"+defaultBaseURL+"/erd?schema=public'"),
			},
		},
		{
			Method:      "GET",
			Path:        "/api/docs",
			Title:       "Halaman dokumentasi ini",
			Description: "Keterangan pemakaian semua endpoint beserta contoh dan tombol salin. Format tersedia: halaman HTML (default), JSON terstruktur, dan Markdown.",
			Params: []apiParam{
				{Name: "format", In: "query", Default: "html", Description: "html, json, atau markdown (alias md)."},
			},
			RequestExamples: []apiExample{
				bash("curl, Markdown (siap ditempel ke README)", "curl '"+defaultBaseURL+"/api/docs?format=markdown'"),
				bash("curl, JSON terstruktur", "curl '"+defaultBaseURL+"/api/docs?format=json'"),
			},
		},
	}
	return substituteBase(endpoints, base)
}

// buildAPIDocsMarkdown renders the endpoint list as one Markdown document.
func buildAPIDocsMarkdown(base string, endpoints []apiEndpoint) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# SQL Forge — Dokumentasi API\n\n")
	fmt.Fprintf(&b, "Base URL: `%s`\n\n", base)
	b.WriteString("Semua contoh memakai base URL server ini dan bisa langsung dijalankan (curl) atau ditempel (JavaScript fetch).\n\n")
	b.WriteString("## Konvensi\n\n")
	b.WriteString("- Respons JSON bertipe `application/json`; error selalu berbentuk `{\"error\":\"pesan\"}`.\n")
	b.WriteString("- Status: `200` OK, `400` request salah, `405` method tidak diizinkan, `500` kesalahan internal/database, `503` database belum dikonfigurasi.\n")
	b.WriteString("- Metadata di-cache 5 menit per skema; tambah `refresh=1` untuk memuat ulang dari katalog PostgreSQL.\n\n")

	for _, ep := range endpoints {
		fmt.Fprintf(&b, "## %s %s\n\n%s\n\n", ep.Method, ep.Path, ep.Description)
		if len(ep.Params) > 0 {
			b.WriteString("### Parameter\n\n")
			b.WriteString("| Nama | Di | Wajib | Default | Keterangan |\n|---|---|---|---|---|\n")
			for _, p := range ep.Params {
				req := "tidak"
				if p.Required {
					req = "ya"
				}
				def := p.Default
				if def == "" {
					def = "—"
				}
				fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", p.Name, p.In, req, def, p.Description)
			}
			b.WriteString("\n")
		}
		for _, ex := range ep.RequestExamples {
			fmt.Fprintf(&b, "### Contoh: %s\n\n```%s\n%s\n```\n\n", ex.Title, ex.Language, ex.Code)
		}
		if ep.Response != nil {
			fmt.Fprintf(&b, "### Contoh respons\n\n```%s\n%s\n```\n\n", ep.Response.Language, ep.Response.Code)
		}
	}
	return b.String()
}

const docsHTML = `{{define "docs"}}
<!doctype html>
<html lang="id">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>SQL Forge — Dokumentasi API</title>
  <style>
    body { font-family: system-ui, sans-serif; max-width: 960px; margin: 2rem auto; padding: 0 1rem; color: #1f2328; }
    h1 { font-size: 1.5rem; }
    h2 { font-size: 1.15rem; margin-top: 2.2rem; }
    .small { font-size: 0.85rem; color: #656d76; }
    .badge { display: inline-block; font-size: 0.7rem; font-weight: 700; padding: 0.15rem 0.5rem; border-radius: 4px; color: #fff; vertical-align: middle; margin-right: 0.4rem; }
    .method-get { background: #1a7f37; }
    .method-post { background: #0969da; }
    code.path { font-weight: 700; }
    table { border-collapse: collapse; width: 100%; margin: 0.5rem 0 1rem; font-size: 0.9rem; }
    th, td { border: 1px solid #d0d7de; padding: 0.4rem 0.6rem; text-align: left; vertical-align: top; }
    th { background: #f3f4f6; }
    .example { border: 1px solid #d0d7de; border-radius: 6px; margin: 0.6rem 0 1rem; overflow: hidden; }
    .example-head { display: flex; justify-content: space-between; align-items: center; background: #f6f8fa; padding: 0.4rem 0.7rem; font-size: 0.85rem; font-weight: 600; }
    .example pre { margin: 0; padding: 0.7rem; overflow-x: auto; background: #fff; }
    .example code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.82rem; white-space: pre; }
    .response pre { background: #f6f8fa; }
    .copy-btn { font: inherit; font-size: 0.8rem; padding: 0.25rem 0.6rem; border: 1px solid #d0d7de; border-radius: 6px; background: #fff; cursor: pointer; }
    .copy-btn:hover { background: #eaeef2; }
    .toc { columns: 2; font-size: 0.9rem; }
    .toc a { color: #0969da; text-decoration: none; }
    section { border-top: 1px solid #d0d7de; padding-top: 0.5rem; }
  </style>
</head>
<body>
  <h1>SQL Forge — Dokumentasi API</h1>
  <p>Base URL: <code>{{.BaseURL}}</code> <span class="small">(terdeteksi dari request ini; semua contoh di bawah memakai alamat ini dan bisa langsung ditempel/dijalankan)</span></p>
  <p class="small">
    Format lain:
    <a href="/api/docs?format=json">JSON</a> ·
    <a href="/api/docs?format=markdown">Markdown</a> ·
    <a href="/">Explorer</a> ·
    <a href="/erd">ERD</a> ·
    <a href="/health">/health</a>
  </p>

  <h2>Daftar endpoint</h2>
  <ul class="toc">
    {{range .Endpoints}}<li><a href="#{{.Method}}-{{.Path}}">{{.Method}} {{.Path}}</a> — {{.Title}}</li>{{end}}
  </ul>

  <h2>Konvensi umum</h2>
  <ul class="small">
    <li>Respons sukses JSON bertipe <code>application/json</code>; respons error selalu berbentuk <code>{"error":"pesan"}</code>.</li>
    <li>Status code: <code>200</code> OK, <code>400</code> request tidak valid, <code>405</code> method tidak diizinkan, <code>500</code> kesalahan internal/database, <code>503</code> database belum dikonfigurasi.</li>
    <li>Metadata di-cache di memori 5 menit per skema; tambahkan <code>?refresh=1</code> untuk memaksa baca ulang katalog PostgreSQL.</li>
  </ul>

  {{range .Endpoints}}
  <section id="{{.Method}}-{{.Path}}">
    <h2><span class="badge method-{{.Method | lower}}">{{.Method}}</span><code class="path">{{.Path}}</code> <span class="small">{{.Title}}</span></h2>
    <p>{{.Description}}</p>

    {{if .Params}}
    <h3 class="small">Parameter</h3>
    <table>
      <tr><th>Nama</th><th>Di</th><th>Wajib</th><th>Default</th><th>Keterangan</th></tr>
      {{range .Params}}<tr><td><code>{{.Name}}</code></td><td>{{.In}}</td><td>{{if .Required}}ya{{else}}tidak{{end}}</td><td>{{if .Default}}{{.Default}}{{else}}—{{end}}</td><td>{{.Description}}</td></tr>{{end}}
    </table>
    {{end}}

    {{range .RequestExamples}}
    <div class="example">
      <div class="example-head"><span>Contoh — {{.Title}}</span><button type="button" class="copy-btn">Copy</button></div>
      <pre><code>{{.Code}}</code></pre>
    </div>
    {{end}}

    {{if .Response}}
    <div class="example response">
      <div class="example-head"><span>Contoh respons</span><button type="button" class="copy-btn">Copy</button></div>
      <pre><code>{{.Response.Code}}</code></pre>
    </div>
    {{end}}
  </section>
  {{end}}

  <script>
    function copyText(text, btn) {
      function done() {
        var old = btn.textContent;
        btn.textContent = 'Tersalin!';
        setTimeout(function () { btn.textContent = old; }, 1500);
      }
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(done, function () { fallback(); });
      } else {
        fallback();
      }
      function fallback() {
        var ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        try { document.execCommand('copy'); done(); } catch (e) { btn.textContent = 'Gagal menyalin'; }
        document.body.removeChild(ta);
      }
    }

    document.querySelectorAll('.copy-btn').forEach(function (btn) {
      btn.addEventListener('click', function () {
        var block = btn.closest('.example');
        var code = block ? block.querySelector('code') : null;
        if (code) copyText(code.innerText, btn);
      });
    });
  </script>
</body>
</html>
{{end}}`

var docsTemplate = template.Must(template.New("docs").Funcs(template.FuncMap{
	"lower": strings.ToLower,
}).Parse(docsHTML))
