package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/ninofelino12/sqlbuilder/internal/db"
)

// ERD returns the Mermaid ER diagram for one schema as plain text.
// GET /api/metadata/erd?schema=public&download=1
func (s *Service) ERD(w http.ResponseWriter, r *http.Request) {
	if s.loader == nil {
		http.Error(w, `{"error":"database not configured"}`, http.StatusServiceUnavailable)
		return
	}

	schema := r.URL.Query().Get("schema")
	if schema == "" {
		schema = "public"
	}

	m, err := s.loader.MetadataForSchema(schema)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		return
	}

	body := BuildMermaidERD(m)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-erd.mmd"`, sanitizeFilename(schema)))
	}
	w.Write([]byte(body))
}

// erdStorageSchema and erdStorageTable hold saved diagrams. The table name
// contains a hyphen, so every reference must be quoted.
const (
	erdStorageSchema = "tools"
	erdStorageTable  = "erd-diagram"
)

// SaveERD stores the generated Mermaid diagram in tools."erd-diagram",
// creating the schema and table when they do not exist yet.
// POST /api/metadata/erd/save?schema=public
func (s *Service) SaveERD(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	if !s.snapshotWritesEnabled {
		http.Error(w, `{"error":"snapshot writes are disabled"}`, http.StatusForbidden)
		return
	}
	if s.loader == nil {
		http.Error(w, `{"error":"database not configured"}`, http.StatusServiceUnavailable)
		return
	}

	schema := r.URL.Query().Get("schema")
	if schema == "" {
		schema = "public"
	}

	m, err := s.loader.MetadataForSchema(schema)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		return
	}

	diagram := BuildMermaidERD(m)

	conn := s.loader.DB()
	if conn == nil {
		http.Error(w, `{"error":"database not configured"}`, http.StatusServiceUnavailable)
		return
	}

	if err := ensureERDStorage(r, conn); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		return
	}

	var id int64
	err = conn.QueryRowContext(r.Context(),
		`INSERT INTO `+erdStorageRef()+` (schema_name, diagram) VALUES ($1, $2) RETURNING id`,
		schema, diagram,
	).Scan(&id)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		return
	}

	// The tools schema now has a new table, so drop cached metadata.
	s.loader.Invalidate()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"saved":  true,
		"id":     id,
		"schema": schema,
		"table":  erdStorageRef(),
	})
}

// ensureERDStorage creates the storage schema and table when missing.
func ensureERDStorage(r *http.Request, conn *sql.DB) error {
	if _, err := conn.ExecContext(r.Context(), `CREATE SCHEMA IF NOT EXISTS `+quoteIdent(erdStorageSchema)); err != nil {
		return err
	}
	_, err := conn.ExecContext(r.Context(), `CREATE TABLE IF NOT EXISTS `+erdStorageRef()+` (
		id bigserial PRIMARY KEY,
		schema_name text NOT NULL,
		diagram text NOT NULL,
		created_at timestamptz NOT NULL DEFAULT now()
	)`)
	return err
}

// erdStorageRef returns the quoted schema-qualified storage table name.
func erdStorageRef() string {
	return quoteIdent(erdStorageSchema) + "." + quoteIdent(erdStorageTable)
}

// quoteIdent quotes a PostgreSQL identifier.
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// ERDPage renders the diagram in the browser with Mermaid.
// GET /erd?schema=public
func (s *Service) ERDPage(w http.ResponseWriter, r *http.Request) {
	schema := r.URL.Query().Get("schema")
	if schema == "" {
		schema = "public"
	}

	schemas := []string{}
	if s.loader != nil {
		if list, err := s.loader.Schemas(); err == nil {
			for _, sch := range list {
				schemas = append(schemas, sch.Name)
			}
		}
	}
	if len(schemas) == 0 {
		schemas = append(schemas, "public")
	}

	var diagram, errText string
	if s.loader != nil {
		m, err := s.loader.MetadataForSchema(schema)
		if err != nil {
			errText = err.Error()
		} else {
			diagram = BuildMermaidERD(m)
		}
	} else {
		errText = "database not configured"
	}

	data := struct {
		Schemas        []string
		SelectedSchema string
		Diagram        string
		Error          string
	}{
		Schemas:        schemas,
		SelectedSchema: schema,
		Diagram:        diagram,
		Error:          errText,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := erdTemplate.ExecuteTemplate(w, "erd", data); err != nil {
		http.Error(w, "failed to render ERD page", http.StatusInternalServerError)
	}
}

// BuildMermaidERD renders schema metadata as a Mermaid erDiagram block.
func BuildMermaidERD(m *db.Metadata) string {
	var b strings.Builder
	b.WriteString("erDiagram\n")

	names := make(map[string]string, len(m.Tables)) // table -> entity name
	used := make(map[string]bool, len(m.Tables))

	for _, t := range m.Tables {
		entity := uniqueEntityName(mermaidIdent(t.Name), used)
		names[t.Name] = entity

		fkCols := make(map[string]bool, len(t.ForeignKeys))
		for _, fk := range t.ForeignKeys {
			fkCols[fk.ForeignKeyColumn] = true
		}

		fmt.Fprintf(&b, "    %s {\n", entity)
		for _, c := range t.Columns {
			marks := make([]string, 0, 2)
			if c.PrimaryKey {
				marks = append(marks, "PK")
			}
			if fkCols[c.Name] {
				marks = append(marks, "FK")
			}
			line := fmt.Sprintf("        %s %s", mermaidType(c.Type), mermaidIdent(c.Name))
			if len(marks) > 0 {
				line += " " + strings.Join(marks, ", ")
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("    }\n")
	}

	wrote := make(map[string]bool)
	writeRel := func(from, to, line string) {
		if wrote[line] {
			return
		}
		if _, ok := names[from]; !ok {
			return
		}
		if _, ok := names[to]; !ok {
			return
		}
		wrote[line] = true
		b.WriteString("    " + line + "\n")
	}

	for _, rel := range m.Relations.OneToMany {
		writeRel(rel.FromTable, rel.ToTable, fmt.Sprintf("%s ||--o{ %s : %s",
			names[rel.FromTable], names[rel.ToTable], mermaidLabel(rel.ToColumns)))
	}
	for _, rel := range m.Relations.OneToOne {
		writeRel(rel.FromTable, rel.ToTable, fmt.Sprintf("%s ||--|| %s : %s",
			names[rel.FromTable], names[rel.ToTable], mermaidLabel(rel.FromColumns)))
	}
	for _, rel := range m.Relations.ManyToMany {
		line := fmt.Sprintf("%s }o--o{ %s : %s",
			names[rel.FromTable], names[rel.ToTable], mermaidLabel([]string{rel.JoinTable}))
		if wrote[line] {
			continue
		}
		if _, ok := names[rel.FromTable]; !ok {
			continue
		}
		if _, ok := names[rel.ToTable]; !ok {
			continue
		}
		wrote[line] = true
		b.WriteString("    " + line + "\n")
	}

	return b.String()
}

// uniqueEntityName keeps sanitized entity names unique within one diagram.
func uniqueEntityName(base string, used map[string]bool) string {
	name := base
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s_%d", base, i)
	}
	used[name] = true
	return name
}

// mermaidIdent turns an arbitrary SQL identifier into a Mermaid-safe token.
func mermaidIdent(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		out = "unknown"
	}
	if out[0] >= '0' && out[0] <= '9' {
		out = "t_" + out
	}
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}

// mermaidType maps PostgreSQL type names to compact, Mermaid-safe tokens.
func mermaidType(t string) string {
	norm := strings.ToLower(strings.TrimSpace(t))
	norm = strings.TrimSuffix(norm, " without time zone")
	switch {
	case strings.Contains(norm, "timestamp"):
		return "timestamp"
	case strings.Contains(norm, "time"):
		return "time"
	case norm == "character varying", strings.HasPrefix(norm, "varchar"):
		return "varchar"
	case norm == "character", strings.HasPrefix(norm, "char"):
		return "char"
	case norm == "double precision":
		return "double"
	case norm == "real":
		return "float"
	case norm == "boolean", norm == "bool":
		return "bool"
	case norm == "integer", norm == "int", norm == "int4":
		return "int"
	case norm == "bigint", norm == "int8":
		return "bigint"
	case norm == "smallint", norm == "int2":
		return "smallint"
	case norm == "numeric", norm == "decimal":
		return "numeric"
	case norm == "text":
		return "text"
	case norm == "uuid":
		return "uuid"
	case norm == "date":
		return "date"
	case norm == "json":
		return "json"
	case norm == "jsonb":
		return "jsonb"
	}
	return mermaidIdent(norm)
}

// mermaidLabel quotes a relationship label for Mermaid.
func mermaidLabel(cols []string) string {
	name := strings.Join(cols, ", ")
	name = strings.ReplaceAll(name, `"`, `'`)
	if name == "" {
		name = "rel"
	}
	return `"` + name + `"`
}

const erdHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>SQL Forge ERD</title>
  <style>
    body { font-family: system-ui, sans-serif; margin: 0; padding: 1.5rem; background: #0f172a; color: #e2e8f0; }
    header { display: flex; flex-wrap: wrap; gap: 0.75rem; align-items: center; margin-bottom: 1rem; }
    h1 { font-size: 1.25rem; margin: 0 1rem 0 0; }
    select, button, a.button {
      font: inherit; padding: 0.35rem 0.6rem; border-radius: 6px; border: 1px solid #334155;
      background: #1e293b; color: #e2e8f0; text-decoration: none;
    }
    a.button:hover, button:hover { background: #273449; }
    .small { font-size: 0.8rem; color: #94a3b8; }
    .error { color: #fca5a5; }
    #diagram { background: #f8fafc; border-radius: 10px; padding: 1rem; overflow: auto; }
    pre.mermaid { margin: 0; background: transparent; color: #0f172a; }
  </style>
</head>
<body>
  <header>
    <h1>SQL Forge ERD</h1>
    <form method="get" action="/erd">
      <select name="schema" onchange="this.form.submit()">
        {{range .Schemas}}<option value="{{.}}" {{if eq . $.SelectedSchema}}selected{{end}}>{{.}}</option>{{end}}
      </select>
    </form>
    <a class="button" href="/api/metadata/erd?schema={{.SelectedSchema}}&download=1">Download .mmd</a>
    <a class="button" href="/api/metadata/erd?schema={{.SelectedSchema}}">Raw Mermaid</a>
    <a class="button" href="/?schema={{.SelectedSchema}}">Explorer</a>
    <button id="saveErd" type="button">Save ERD to tools</button>
    <span id="saveStatus" class="small"></span>
  </header>
  <p class="small">Diagram dirender di browser dengan Mermaid (CDN). Klik Download .mmd untuk teks mentahnya.</p>
  {{if .Error}}<p class="error">{{.Error}}</p>{{end}}
  <div id="diagram">
    <pre class="mermaid">{{.Diagram}}</pre>
  </div>
  <script src="https://cdn.jsdelivr.net/npm/mermaid@10/dist/mermaid.min.js"></script>
  <script>
    mermaid.initialize({ startOnLoad: true, theme: 'default', er: { useMaxWidth: false } });

    (function () {
      const schema = "{{.SelectedSchema}}";
      const btn = document.getElementById('saveErd');
      const status = document.getElementById('saveStatus');
      btn.addEventListener('click', async function () {
        btn.disabled = true;
        status.textContent = 'Saving...';
        try {
          const res = await fetch('/api/metadata/erd/save?schema=' + encodeURIComponent(schema), { method: 'POST' });
          const data = await res.json();
          if (!res.ok) {
            throw new Error(data.error || ('HTTP ' + res.status));
          }
          status.textContent = 'Saved to ' + data.table + ' (id ' + data.id + ')';
        } catch (e) {
          status.textContent = 'Save failed: ' + e.message;
        } finally {
          btn.disabled = false;
        }
      });
    })();
  </script>
</body>
</html>`

var erdTemplate = template.Must(template.New("erd").Parse(erdHTML))
