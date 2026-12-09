package db

import (
	"fmt"
	"strings"
)

// ReadQueryRequest describes a read query to build.
type ReadQueryRequest struct {
	Schema    string            `json:"schema"`
	Table     string            `json:"table"`
	Filters   []FilterRequest   `json:"filters"`
	Relations []RelationRequest `json:"relations"`
	Limit     int               `json:"limit"`
	Offset    int               `json:"offset"`
}

// FilterRequest is one WHERE filter.
type FilterRequest struct {
	Column string      `json:"column"`
	Op     string      `json:"op"`
	Value  interface{} `json:"value"`
}

// RelationRequest is one JOIN relation derived from a foreign key.
type RelationRequest struct {
	FK ForeignKey `json:"foreign_key"`
	As string     `json:"as"`
}

// ReadQueryResult holds the built query and bind args plus a total-count query.
type ReadQueryResult struct {
	Query     string
	Args      []interface{}
	TotalSQL  string
	TotalArgs []interface{}
}

// BuildReadQuery builds a parameterized SELECT with filters, relations, and pagination.
// Identifiers are validated and quoted; all values are passed as bind parameters.
func BuildReadQuery(req ReadQueryRequest) ReadQueryResult {
	if req.Table == "" || !validIdentifier(req.Table) {
		return ReadQueryResult{}
	}

	validTypes := map[string]bool{
		"=": true, "!=": true, ">": true, ">=": true, "<": true,
		"<=": true, "LIKE": true, "ILIKE": true, "NOT LIKE": true,
		"NOT ILIKE": true, "IN": true, "NOT IN": true,
	}

	args := make([]interface{}, 0)
	where := make([]string, 0)
	joins := make([]string, 0)

	tableAlias := "t"
	fromSQL := qualify(req.Schema, req.Table) + " AS " + quoteIdentifier(tableAlias)

	for _, f := range req.Filters {
		if !validIdentifier(f.Column) {
			continue
		}
		op := strings.ToUpper(strings.TrimSpace(f.Op))
		if !validTypes[op] {
			op = "="
		}
		quoted := quoteIdentifier(tableAlias) + "." + quoteIdentifier(f.Column)

		switch op {
		case "IN", "NOT IN":
			values := toSlice(f.Value)
			if len(values) == 0 {
				// Keep the clause valid without inventing user values.
				where = append(where, quoted+" "+op+" (NULL)")
				continue
			}
			placeholders := make([]string, 0, len(values))
			for _, v := range values {
				args = append(args, v)
				placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
			}
			where = append(where, fmt.Sprintf("%s %s (%s)", quoted, op, strings.Join(placeholders, ", ")))
		default:
			args = append(args, f.Value)
			where = append(where, fmt.Sprintf("%s %s $%d", quoted, op, len(args)))
		}
	}

	for i, rel := range req.Relations {
		if !validIdentifier(rel.FK.ForeignKeyTable) || !validIdentifier(rel.FK.PrimaryKeyTable) {
			continue
		}
		if !validIdentifier(rel.FK.ForeignKeyColumn) || !validIdentifier(rel.FK.PrimaryKeyColumn) {
			continue
		}
		alias := rel.As
		if !validIdentifier(alias) {
			alias = fmt.Sprintf("j%d", i+1)
		}
		joins = append(joins, fmt.Sprintf(
			"LEFT JOIN %s AS %s ON %s.%s = %s.%s",
			qualify(rel.FK.PrimaryKeySchema, rel.FK.PrimaryKeyTable),
			quoteIdentifier(alias),
			quoteIdentifier(alias),
			quoteIdentifier(rel.FK.PrimaryKeyColumn),
			quoteIdentifier(tableAlias),
			quoteIdentifier(rel.FK.ForeignKeyColumn),
		))
	}

	fromSQL += "\n" + strings.Join(joins, "\n")
	fromSQL = strings.TrimRight(fromSQL, "\n")

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "\nWHERE " + strings.Join(where, "\n  AND ")
	}

	query := "SELECT * FROM " + fromSQL + whereSQL
	totalSQL := "SELECT COUNT(*) FROM " + fromSQL + whereSQL
	totalArgs := append([]interface{}(nil), args...)

	if req.Limit > 0 && req.Offset >= 0 {
		args = append(args, req.Limit, req.Offset)
		query += fmt.Sprintf("\nLIMIT $%d OFFSET $%d", len(args)-1, len(args))
	}

	return ReadQueryResult{
		Query:     query,
		Args:      args,
		TotalSQL:  totalSQL,
		TotalArgs: totalArgs,
	}
}

// qualify returns a schema-qualified, quoted table name when a schema is given.
func qualify(schema, table string) string {
	if schema == "" || !validIdentifier(schema) {
		return quoteIdentifier(table)
	}
	return quoteIdentifier(schema) + "." + quoteIdentifier(table)
}

// toSlice normalizes a filter value into a list for IN / NOT IN.
func toSlice(v interface{}) []interface{} {
	switch val := v.(type) {
	case nil:
		return nil
	case []interface{}:
		return val
	case []string:
		out := make([]interface{}, len(val))
		for i, s := range val {
			out[i] = s
		}
		return out
	default:
		return []interface{}{val}
	}
}
