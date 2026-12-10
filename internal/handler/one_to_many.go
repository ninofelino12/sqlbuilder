package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/ninofelino12/sqlbuilder/internal/db"
)

type oneToManyResponse struct {
	Schema string           `json:"schema"`
	Table  string           `json:"table,omitempty"`
	Count  int              `json:"count"`
	Tables []oneToManyGroup `json:"tables"`
}

type oneToManyGroup struct {
	Schema     string           `json:"schema"`
	Table      string           `json:"table"`
	PrimaryKey []string         `json:"primary_key"`
	Combobox   comboboxHint     `json:"combobox"`
	Children   []oneToManyChild `json:"children"`
}

// comboboxHint tells a client which parent columns to use for a select input.
type comboboxHint struct {
	ValueColumn string `json:"value_column,omitempty"`
	LabelColumn string `json:"label_column,omitempty"`
}

type oneToManyChild struct {
	Schema            string   `json:"schema"`
	Table             string   `json:"table"`
	ForeignKeyColumns []string `json:"foreign_key_columns"`
	ParentColumns     []string `json:"parent_columns"`
}

// labelPreference lists column names that usually make a good display label.
var labelPreference = []string{
	"name", "title", "label", "display_name", "full_name",
	"username", "email", "code", "description",
}

// OneToMany returns only one-to-many relations, grouped by the parent table,
// so a client can build CRUD forms with a combobox for the parent row.
// GET /api/metadata/one-to-many?schema=public&table=orders
func (s *Service) OneToMany(w http.ResponseWriter, r *http.Request) {
	if s.loader == nil {
		w.Header().Set("Content-Type", "application/json")
		http.Error(w, `{"error":"database not configured"}`, http.StatusServiceUnavailable)
		return
	}

	schema := strings.TrimSpace(r.URL.Query().Get("schema"))
	if schema == "" {
		schema = "public"
	}
	filter := strings.TrimSpace(r.URL.Query().Get("table"))

	var (
		m   *db.Metadata
		err error
	)
	if r.URL.Query().Get("refresh") == "1" {
		m, err = s.loader.RefreshMetadata(schema)
	} else {
		m, err = s.loader.MetadataForSchema(schema)
	}
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		return
	}

	tables := make(map[string]db.Table, len(m.Tables))
	for _, t := range m.Tables {
		tables[t.Name] = t
	}

	groups := make(map[string]*oneToManyGroup)
	order := make([]string, 0)
	for _, rel := range m.Relations.OneToMany {
		if filter != "" &&
			!strings.EqualFold(rel.FromTable, filter) &&
			!strings.EqualFold(rel.ToTable, filter) {
			continue
		}

		g, ok := groups[rel.FromTable]
		if !ok {
			parent := tables[rel.FromTable]
			pk, label := comboboxColumns(parent)
			g = &oneToManyGroup{
				Schema:     rel.FromSchema,
				Table:      rel.FromTable,
				PrimaryKey: pk,
				Combobox:   comboboxHint{ValueColumn: firstOrEmpty(pk), LabelColumn: label},
				Children:   []oneToManyChild{},
			}
			groups[rel.FromTable] = g
			order = append(order, rel.FromTable)
		}

		g.Children = append(g.Children, oneToManyChild{
			Schema:            rel.ToSchema,
			Table:             rel.ToTable,
			ForeignKeyColumns: rel.ToColumns,
			ParentColumns:     rel.FromColumns,
		})
	}

	sort.Strings(order)
	resp := oneToManyResponse{Schema: schema, Table: filter, Tables: []oneToManyGroup{}}
	for _, name := range order {
		g := groups[name]
		sort.Slice(g.Children, func(i, j int) bool {
			return g.Children[i].Table < g.Children[j].Table
		})
		resp.Count += len(g.Children)
		resp.Tables = append(resp.Tables, *g)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// comboboxColumns returns the parent primary key columns and a suggested
// display column for a combobox.
func comboboxColumns(t db.Table) ([]string, string) {
	pk := make([]string, 0, 2)
	for _, c := range t.Columns {
		if c.PrimaryKey {
			pk = append(pk, c.Name)
		}
	}

	lower := func(s string) string { return strings.ToLower(s) }
	for _, want := range labelPreference {
		for _, c := range t.Columns {
			if lower(c.Name) == want {
				return pk, c.Name
			}
		}
	}
	for _, c := range t.Columns {
		typ := lower(c.Type)
		if strings.Contains(typ, "char") || strings.Contains(typ, "text") {
			return pk, c.Name
		}
	}
	return pk, ""
}

func firstOrEmpty(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}
