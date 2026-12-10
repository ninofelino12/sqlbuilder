package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ninofelino12/sqlbuilder/internal/db"
)

type Service struct {
	loader                *db.Loader
	dbURL                 string
	tmpl                  *template.Template
	reporter              *Reporter
	snapshotWritesEnabled bool
}

func New(dbURL string) *Service {
	s := &Service{
		dbURL:                 dbURL,
		reporter:              NewReporter(os.Getenv("DISCORD_WEBHOOK_URL")),
		snapshotWritesEnabled: strings.EqualFold(os.Getenv("ENABLE_SNAPSHOT_WRITES"), "true"),
	}
	s.tmpl = template.Must(template.New("explorer").Parse(explorerHTML))
	return s
}

func (s *Service) SetLoader(l *db.Loader) {
	s.loader = l
}

func (s *Service) Health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status": "ok",
		"db_url_set": func() string {
			if s.dbURL != "" {
				return "true"
			}
			return "false"
		}(),
	})
}

func (s *Service) Metadata(w http.ResponseWriter, r *http.Request) {
	schema := r.URL.Query().Get("schema")
	if schema == "" {
		schema = "public"
	}

	if s.loader == nil {
		http.Error(w, `{"error":"database not configured"}`, http.StatusBadRequest)
		w.Header().Set("Content-Type", "application/json")
		return
	}

	var m *db.Metadata
	var err error
	if r.URL.Query().Get("refresh") == "1" {
		m, err = s.loader.RefreshMetadata(schema)
	} else {
		m, err = s.loader.MetadataForSchema(schema)
	}
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		w.Header().Set("Content-Type", "application/json")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(m)
}

// ExportMetadata renders metadata as a readable document.
// GET /api/metadata/export?schema=public&format=markdown|text|sql|json
// Without a schema, it exports an index of all schemas.
func (s *Service) ExportMetadata(w http.ResponseWriter, r *http.Request) {
	if s.loader == nil {
		http.Error(w, `{"error":"database not configured"}`, http.StatusServiceUnavailable)
		return
	}

	schema := r.URL.Query().Get("schema")
	format := strings.ToLower(r.URL.Query().Get("format"))
	if format == "" {
		format = "markdown"
	}
	if format == "md" {
		format = "markdown"
	}

	var (
		body        string
		contentType string
		ext         string
	)

	switch format {
	case "markdown":
		contentType, ext = "text/markdown; charset=utf-8", "md"
	case "text", "txt":
		contentType, ext = "text/plain; charset=utf-8", "txt"
	case "sql":
		contentType, ext = "application/sql; charset=utf-8", "sql"
	case "json":
		contentType, ext = "application/json", "json"
	default:
		http.Error(w, `{"error":"unsupported format; use markdown, text, sql, or json"}`, http.StatusBadRequest)
		return
	}

	if schema == "" {
		all, err := s.loadAllSchemas()
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
			return
		}
		if format == "json" {
			w.Header().Set("Content-Type", contentType)
			json.NewEncoder(w).Encode(all)
			return
		}
		body = schemaIndex(all)
		schema = "all"
	} else {
		m, err := s.loader.MetadataForSchema(schema)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
			return
		}
		switch format {
		case "json":
			w.Header().Set("Content-Type", contentType)
			json.NewEncoder(w).Encode(m)
			return
		case "text", "txt":
			body = exportText(m)
		case "sql":
			body = exportSQL(m)
		default:
			body = exportMarkdown(m)
		}
	}

	filename := fmt.Sprintf("%s-metadata.%s", sanitizeFilename(schema), ext)
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	}
	w.Header().Set("Content-Type", contentType)
	w.Write([]byte(body))
}

func (s *Service) loadAllSchemas() (map[string]*db.Metadata, error) {
	list, err := s.loader.Schemas()
	if err != nil {
		return nil, err
	}
	out := make(map[string]*db.Metadata, len(list))
	for _, sch := range list {
		m, err := s.loader.MetadataForSchema(sch.Name)
		if err != nil {
			return nil, err
		}
		out[sch.Name] = m
	}
	return out, nil
}

func sanitizeFilename(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "schema"
	}
	return b.String()
}

func (s *Service) Query(w http.ResponseWriter, r *http.Request) {
	if s.loader == nil {
		http.Error(w, `{"error":"database not configured"}`, http.StatusBadRequest)
		w.Header().Set("Content-Type", "application/json")
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		w.Header().Set("Content-Type", "application/json")
		return
	}

	var req queryRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
		w.Header().Set("Content-Type", "application/json")
		return
	}

	if req.TableName == "" {
		http.Error(w, `{"error":"table_name is required"}`, http.StatusBadRequest)
		w.Header().Set("Content-Type", "application/json")
		return
	}
	if req.Offset < 0 {
		http.Error(w, `{"error":"offset must be non-negative"}`, http.StatusBadRequest)
		w.Header().Set("Content-Type", "application/json")
		return
	}
	if req.Schema == "" {
		req.Schema = "public"
	}
	metadata, err := s.loader.MetadataForSchema(req.Schema)
	if err != nil {
		http.Error(w, `{"error":"unable to load schema metadata"}`, http.StatusInternalServerError)
		w.Header().Set("Content-Type", "application/json")
		return
	}
	if err := validateQueryMetadata(req, metadata); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(err.Error())), http.StatusBadRequest)
		w.Header().Set("Content-Type", "application/json")
		return
	}

	conn := s.loader.DB()
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	result := db.BuildReadQuery(db.ReadQueryRequest{
		Schema:    req.Schema,
		Table:     req.TableName,
		Filters:   toDBFilters(req.Filters),
		Relations: toDBRelations(req.Relations),
		Limit:     req.Limit,
		Offset:    req.Offset,
	})
	if result.Query == "" {
		http.Error(w, `{"error":"query request contains an invalid identifier, operator, or relation"}`, http.StatusBadRequest)
		w.Header().Set("Content-Type", "application/json")
		return
	}

	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		http.Error(w, `{"error":"unable to start read-only query"}`, http.StatusInternalServerError)
		w.Header().Set("Content-Type", "application/json")
		return
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, result.Query, result.Args...)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		w.Header().Set("Content-Type", "application/json")
		return
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		w.Header().Set("Content-Type", "application/json")
		return
	}

	rowsData := make([][]interface{}, 0)
	for rows.Next() {
		values := make([]interface{}, len(columns))
		valuePtrs := make([]interface{}, len(columns))
		for i := range values {
			valuePtrs[i] = &values[i]
		}
		if err := rows.Scan(valuePtrs...); err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
			w.Header().Set("Content-Type", "application/json")
			return
		}
		row := make([]interface{}, len(columns))
		for i, v := range values {
			switch val := v.(type) {
			case []byte:
				row[i] = string(val)
			default:
				row[i] = val
			}
		}
		rowsData = append(rowsData, row)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		w.Header().Set("Content-Type", "application/json")
		return
	}

	total := 0
	if result.Limit > 0 {
		totalRows, err := tx.QueryContext(ctx, result.TotalSQL, result.TotalArgs...)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
			w.Header().Set("Content-Type", "application/json")
			return
		}
		defer totalRows.Close()
		if !totalRows.Next() {
			http.Error(w, `{"error":"total-count query returned no result"}`, http.StatusInternalServerError)
			w.Header().Set("Content-Type", "application/json")
			return
		}
		if err := totalRows.Scan(&total); err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
			w.Header().Set("Content-Type", "application/json")
			return
		}
		if err := totalRows.Err(); err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
			w.Header().Set("Content-Type", "application/json")
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"sql":         result.Query,
		"bind_params": result.Args,
		"rows":        rowsData,
		"columns":     columns,
		"total":       total,
		"limit":       result.Limit,
		"offset":      result.Offset,
	})
}

func validateQueryMetadata(req queryRequest, metadata *db.Metadata) error {
	var table *db.Table
	for i := range metadata.Tables {
		if metadata.Tables[i].Name == req.TableName {
			table = &metadata.Tables[i]
			break
		}
	}
	if table == nil {
		return fmt.Errorf("table is not present in the selected schema")
	}
	columns := make(map[string]bool, len(table.Columns))
	for _, column := range table.Columns {
		columns[column.Name] = true
	}
	for _, filter := range req.Filters {
		if !columns[filter.Column] {
			return fmt.Errorf("filter column is not present in the selected table")
		}
	}
	for _, requested := range req.Relations {
		matched := false
		for _, fk := range table.ForeignKeys {
			if fk == requested.ForeignKey {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("relation must match a foreign key on the selected table")
		}
	}
	return nil
}

func (s *Service) Explorer(w http.ResponseWriter, r *http.Request) {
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

	data := explorerData{
		Schemas:        schemas,
		SelectedSchema: schema,
		DBURLSet:       s.dbURL != "",
	}

	if err := s.tmpl.ExecuteTemplate(w, "explorer", data); err != nil {
		http.Error(w, "failed to render explorer", http.StatusInternalServerError)
	}
}

type queryRequest struct {
	Schema    string            `json:"schema"`
	TableName string            `json:"table_name"`
	Filters   []filterRequest   `json:"filters"`
	Relations []relationRequest `json:"relations"`
	Limit     int               `json:"limit"`
	Offset    int               `json:"offset"`
}

type filterRequest struct {
	Column string      `json:"column"`
	Op     string      `json:"op"`
	Value  interface{} `json:"value"`
}

type relationRequest struct {
	ForeignKey db.ForeignKey `json:"foreign_key"`
	As         string        `json:"as"`
}

type explorerData struct {
	Schemas        []string
	SelectedSchema string
	DBURLSet       bool
}

const explorerHTML = `{{define "explorer"}}
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>SQL Forge — Query Explorer</title>
  <style>
    body { font-family: system-ui, sans-serif; max-width: 900px; margin: 2rem auto; padding: 0 1rem; }
    h1 { font-size: 1.4rem; }
    .panel { border: 1px solid #d0d7de; border-radius: 6px; padding: 1rem; margin-bottom: 1rem; }
    label { font-weight: 600; margin-right: 0.5rem; }
    select, input, button { font: inherit; }
    button { background: #0969da; color: white; border: none; padding: 0.5rem 1rem; border-radius: 6px; cursor: pointer; }
    button:hover { background: #0550ae; }
    table { border-collapse: collapse; width: 100%; margin-top: 0.5rem; }
    th, td { border: 1px solid #d0d7de; padding: 0.4rem 0.6rem; text-align: left; }
    th { background: #f3f4f6; }
    pre { background: #f6f8fa; padding: 0.6rem; border-radius: 6px; overflow-x: auto; white-space: pre-wrap; word-wrap: break-word; }
    .small { font-size: 0.85rem; color: #656d76; }
    .error { color: #cf222e; }
    .hidden { display: none; }
  </style>
</head>
<body>
  <h1>SQL Forge</h1>
  <div class="panel">
    <label>Current schema</label>
    <select id="schemaSelect">
      {{range .Schemas}}
      <option value="{{.}}"{{if eq . $.SelectedSchema}} selected{{end}}>{{.}}</option>
      {{end}}
      {{if not .Schemas}}<option value="public">public</option>{{end}}
    </select>
    <button id="refreshBtn" type="button">Refresh metadata</button>
    <span class="small"> DB connected: {{if .DBURLSet}}yes{{else}}no{{end}}</span>
    <p class="small">
      Export metadata:
      <a id="exportMd" href="/api/metadata/export?format=markdown&download=1">Markdown</a> ·
      <a id="exportTxt" href="/api/metadata/export?format=text&download=1">Text</a> ·
      <a id="exportSql" href="/api/metadata/export?format=sql&download=1">SQL</a> ·
      <a id="exportJson" href="/api/metadata/export?format=json&download=1">JSON</a> ·
      <a href="/api/metadata/export?format=markdown">all schemas</a>
      · <a id="erdLink" href="/erd?schema=public">ERD diagram</a>
    </p>
    <p class="small">
      <button id="saveMetadataBtn" type="button">Save metadata to tools</button>
      <span id="saveMetadataStatus"></span>
    </p>
  </div>

  <div class="panel">
    <label>Table</label>
    <select id="tableSelect"></select>
    <label>Filters</label>
    <div id="filterList"></div>
    <button id="addFilterBtn" type="button">+ Add filter</button>
    <label>Relations</label>
    <div id="relationList"></div>
    <button id="addRelationBtn" type="button">+ Add relation</button>
    <label>Limit</label>
    <input id="limitInput" type="number" min="0" value="100" style="width: 5rem;">
    <label>Offset</label>
    <input id="offsetInput" type="number" min="0" value="0" style="width: 5rem;">
    <button id="runBtn" type="button">Run query</button>
  </div>

  <div id="statusBox" class="small error hidden"></div>

  <div class="panel">
    <h3>Relations by type</h3>
    <div id="relationsByType" class="small">-</div>
  </div>

  <div class="panel">
    <h3>Results</h3>
    <table id="resultsTable"><thead></thead><tbody></tbody></table>
    <p id="rowCount" class="small"></p>
  </div>

  <div class="panel">
    <h3>Generated SQL</h3>
    <pre id="sqlBox">Select a table and click Run query.</pre>
  </div>

  <div class="panel">
    <h3>Bind params</h3>
    <pre id="paramsBox">-</pre>
  </div>

  <script>
    const schemaSelect = document.getElementById('schemaSelect');
    const tableSelect = document.getElementById('tableSelect');
    const filterList = document.getElementById('filterList');
    const relationList = document.getElementById('relationList');
    const limitInput = document.getElementById('limitInput');
    const offsetInput = document.getElementById('offsetInput');
    const runBtn = document.getElementById('runBtn');
    const refreshBtn = document.getElementById('refreshBtn');
    const statusBox = document.getElementById('statusBox');
    const sqlBox = document.getElementById('sqlBox');
    const paramsBox = document.getElementById('paramsBox');
    const resultsTable = document.getElementById('resultsTable');
    const rowCount = document.getElementById('rowCount');

    function updateExportLinks() {
      const schema = schemaSelect.value;
      ['Md', 'Txt', 'Sql', 'Json'].forEach(function(suffix) {
        const el = document.getElementById('export' + suffix);
        if (!el) {
          return;
        }
        const format = suffix === 'Md' ? 'markdown' : suffix.toLowerCase();
        el.href = '/api/metadata/export?format=' + format + '&download=1&schema=' + encodeURIComponent(schema);
      });
      const erdLink = document.getElementById('erdLink');
      if (erdLink) {
        erdLink.href = '/erd?schema=' + encodeURIComponent(schema);
      }
    }

    let metadata = {};

    async function loadMetadata(forceRefresh) {
      statusBox.classList.add('hidden');
      schemaSelect.disabled = true;
      tableSelect.disabled = true;
      try {
        const schema = schemaSelect.value;
        const url = '/api/metadata?schema=' + encodeURIComponent(schema) + (forceRefresh ? '&refresh=1' : '');
        const res = await fetch(url);
        if (!res.ok) {
          throw new Error(await res.text());
        }
        metadata = await res.json();
        renderTables();
        renderRelationCheckboxes();
        renderRelationsByType();
      } catch (err) {
        statusBox.textContent = 'Metadata error: ' + err.message;
        statusBox.classList.remove('hidden');
        metadata = {};
        renderRelationsByType();
      } finally {
        schemaSelect.disabled = false;
        tableSelect.disabled = false;
      }
    }

    const relationsByType = document.getElementById('relationsByType');

    function renderRelationsByType() {
      const rels = metadata.relations || {};
      const groups = [
        ['one_to_many', 'One to many'],
        ['many_to_one', 'Many to one'],
        ['one_to_one', 'One to one'],
        ['many_to_many', 'Many to many'],
      ];
      relationsByType.innerHTML = '';
      groups.forEach(function(g) {
        const items = rels[g[0]] || [];
        const box = document.createElement('div');
        box.style.marginBottom = '0.6rem';
        const title = document.createElement('strong');
        title.textContent = g[1] + ' (' + items.length + ')';
        box.appendChild(title);
        const ul = document.createElement('ul');
        ul.style.margin = '0.2rem 0 0 1rem';
        if (items.length === 0) {
          const li = document.createElement('li');
          li.textContent = 'none';
          ul.appendChild(li);
        }
        items.forEach(function(r) {
          const li = document.createElement('li');
          li.textContent = r.from_table + '(' + (r.from_columns || []).join(', ') + ') \u2192 ' +
            r.to_table + '(' + (r.to_columns || []).join(', ') + ')' +
            (r.join_table ? ' via ' + r.join_table : '');
          ul.appendChild(li);
        });
        box.appendChild(ul);
        relationsByType.appendChild(box);
      });
    }

    function renderTables() {
      tableSelect.innerHTML = '';
      if (!metadata.tables || metadata.tables.length === 0) {
        tableSelect.innerHTML = '<option value="">No tables</option>';
        return;
      }
      metadata.tables.forEach(function(t) {
        const opt = document.createElement('option');
        opt.value = t.name;
        opt.textContent = t.name;
        tableSelect.appendChild(opt);
      });
    }

    function renderRelationCheckboxes() {
      relationList.innerHTML = '';
      const tables = metadata.tables || [];
      const table = tables.find(function(t) { return t.name === tableSelect.value; });
      if (!table) {
        return;
      }
      const seen = {};
      (table.foreign_keys || []).forEach(function(fk) {
          const key = fk.foreign_key_schema + '.' + fk.foreign_key_table + '.' + fk.foreign_key_column + '=>' + fk.primary_key_schema + '.' + fk.primary_key_table + '.' + fk.primary_key_column;
          if (seen[key]) {
            return;
          }
          seen[key] = true;
          const row = document.createElement('label');
          row.className = 'relation-row';
          const cb = document.createElement('input');
          cb.type = 'checkbox';
          cb.className = 'relation-check';
          cb.dataset.fkSchema = fk.foreign_key_schema;
          cb.dataset.fkTable = fk.foreign_key_table;
          cb.dataset.fkColumn = fk.foreign_key_column;
          cb.dataset.pkSchema = fk.primary_key_schema;
          cb.dataset.pkTable = fk.primary_key_table;
          cb.dataset.pkColumn = fk.primary_key_column;
          row.appendChild(cb);
          row.appendChild(document.createTextNode(
            fk.foreign_key_table + ' -> ' + fk.primary_key_table +
            ' (' + fk.foreign_key_column + ' &#8594; ' + fk.primary_key_column + ')'
          ));
          relationList.appendChild(row);
      });
    }

    tableSelect.addEventListener('change', renderRelationCheckboxes);

    document.getElementById('addFilterBtn').addEventListener('click', function() {
      const row = document.createElement('div');
      row.className = 'filter-row';
      row.innerHTML =
        '<input class="filter-column" type="text" placeholder="column" style="width: 6rem;">' +
        '<select class="filter-op">' +
        '<option value="=">=</option>' +
        '<option value="!=">!=</option>' +
        '<option value=">">></option>' +
        '<option value=">=">>=</option>' +
        '<option value="<"><</option>' +
        '<option value="<="><=</option>' +
        '<option value="LIKE">LIKE</option>' +
        '<option value="ILIKE">ILIKE</option>' +
        '<option value="IN">IN</option>' +
        '</select>' +
        '<input class="filter-value" type="text" placeholder="value" style="width: 8rem;">' +
        '<button type="button" class="remove-filter">&#10005;</button>';
      filterList.appendChild(row);
      row.querySelector('.remove-filter').addEventListener('click', function() {
        row.remove();
      });
    });

    document.getElementById('addRelationBtn').addEventListener('click', function() {
      statusBox.classList.add('hidden');
    });

    function formatBindParams(params) {
      if (!params || params.length === 0) {
        return '-';
      }
      const lines = [];
      params.forEach(function(p, i) {
        let val = p;
        if (val === null) {
          val = 'null';
        } else if (typeof val === 'string') {
          val = "'" + val.replace(/'/g, "\\'") + "'";
        }
        lines.push('$' + (i + 1) + ' = ' + val);
      });
      return lines.join('\n');
    }

    function renderResults(body) {
      resultsTable.innerHTML = '';
      const columns = body.columns || [];
      const rows = body.rows || [];
      const thead = document.createElement('thead');
      const headerRow = document.createElement('tr');
      columns.forEach(function(c) {
        const th = document.createElement('th');
        th.textContent = c;
        headerRow.appendChild(th);
      });
      thead.appendChild(headerRow);
      resultsTable.appendChild(thead);
      const tbody = document.createElement('tbody');
      rows.forEach(function(row) {
        const tr = document.createElement('tr');
        columns.forEach(function(_, idx) {
          const td = document.createElement('td');
          const val = row[idx];
          td.textContent = val === null ? '' : String(val);
          tr.appendChild(td);
        });
        tbody.appendChild(tr);
      });
      resultsTable.appendChild(tbody);
      rowCount.textContent = rows.length + ' row(s)' + (body.total !== undefined && rows.length === 0 ? ' &#183; total ' + body.total : '');
    }

    runBtn.addEventListener('click', async function() {
      statusBox.classList.add('hidden');
      const schema = schemaSelect.value;
      const table = tableSelect.value;
      if (!schema || !table) {
        sqlBox.textContent = 'Select a schema and table first.';
        return;
      }

      const filters = [];
      filterList.querySelectorAll('.filter-row').forEach(function(row) {
        const column = row.querySelector('.filter-column').value.trim();
        const op = row.querySelector('.filter-op').value;
        const value = row.querySelector('.filter-value').value.trim();
        if (!column || value === '') {
          return;
        }
        let parsed = value;
        if (op === 'IN' || op === 'NOT IN') {
          parsed = value.split(',').map(function(v) { return v.trim(); });
        } else if (/^-?\d+(\.\d+)?$/.test(value)) {
          parsed = Number(value);
        }
        filters.push({ column: column, op: op, value: parsed });
      });

      const relations = [];
      relationList.querySelectorAll('.relation-check:checked').forEach(function(cb) {
        relations.push({
          foreign_key: {
            primary_key_schema: cb.dataset.pkSchema,
            primary_key_table: cb.dataset.pkTable,
            primary_key_column: cb.dataset.pkColumn,
            foreign_key_schema: cb.dataset.fkSchema,
            foreign_key_table: cb.dataset.fkTable,
            foreign_key_column: cb.dataset.fkColumn,
          },
          as: cb.dataset.pkTable,
        });
      });

      const limit = Math.max(0, parseInt(limitInput.value, 10) || 0);
      const offset = Math.max(0, parseInt(offsetInput.value, 10) || 0);

      try {
        const res = await fetch('/api/query', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            schema: schema,
            table_name: table,
            filters: filters,
            relations: relations,
            limit: limit,
            offset: offset,
          }),
        });
        const body = await res.json();
        if (!res.ok) {
          throw new Error(body.error || 'query failed');
        }
        sqlBox.textContent = body.sql;
        paramsBox.textContent = formatBindParams(body.bind_params);
        renderResults(body);
      } catch (err) {
        statusBox.textContent = 'Query error: ' + err.message;
        statusBox.classList.remove('hidden');
        sqlBox.textContent = 'Query failed.';
      }
    });

    const saveMetadataBtn = document.getElementById('saveMetadataBtn');
    const saveMetadataStatus = document.getElementById('saveMetadataStatus');

    saveMetadataBtn.addEventListener('click', async function() {
      const schema = schemaSelect.value;
      saveMetadataBtn.disabled = true;
      saveMetadataStatus.textContent = 'Saving...';
      saveMetadataStatus.classList.remove('error');
      try {
        const res = await fetch('/api/metadata/save?schema=' + encodeURIComponent(schema), { method: 'POST' });
        const data = await res.json();
        if (!res.ok) {
          throw new Error(data.error || ('HTTP ' + res.status));
        }
        saveMetadataStatus.textContent = 'Saved to ' + data.table + ' (id ' + data.id + ', ' + data.table_count + ' tables)';
        loadMetadata(false);
      } catch (err) {
        saveMetadataStatus.textContent = 'Save failed: ' + err.message;
        saveMetadataStatus.classList.add('error');
      } finally {
        saveMetadataBtn.disabled = false;
      }
    });

    refreshBtn.addEventListener('click', function() { loadMetadata(true); });
    schemaSelect.addEventListener('change', function() {
      updateExportLinks();
      loadMetadata(false);
    });

    updateExportLinks();
    loadMetadata();
  </script>
</body>
</html>
{{end}}`

func toDBFilters(src []filterRequest) []db.FilterRequest {
	out := make([]db.FilterRequest, 0, len(src))
	for _, f := range src {
		out = append(out, db.FilterRequest{
			Column: f.Column,
			Op:     f.Op,
			Value:  f.Value,
		})
	}
	return out
}

func toDBRelations(src []relationRequest) []db.RelationRequest {
	out := make([]db.RelationRequest, 0, len(src))
	for _, r := range src {
		out = append(out, db.RelationRequest{
			FK: r.ForeignKey,
			As: r.As,
		})
	}
	return out
}

func safeJSON(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`)
}

func sanitize(s string) string {
	return strings.TrimSpace(s)
}
