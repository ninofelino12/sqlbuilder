package db

import (
	"fmt"
	"strings"
)

const (
	DefaultReadLimit = 100
	MaxReadLimit     = 500
	MaxReadOffset    = 1_000_000
	MaxReadFilters   = 50
	MaxReadRelations = 10
	MaxInListValues  = 100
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
	Limit     int
	Offset    int
}

// BuildReadQuery builds a parameterized SELECT with filters, relations, and pagination.
// Identifiers are validated and quoted; all values are passed as bind parameters.
func BuildReadQuery(req ReadQueryRequest) ReadQueryResult {
	if req.Table == "" || !validIdentifier(req.Table) || (req.Schema != "" && !validIdentifier(req.Schema)) {
		return ReadQueryResult{}
	}
	if len(req.Filters) > MaxReadFilters || len(req.Relations) > MaxReadRelations {
		return ReadQueryResult{}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = DefaultReadLimit
	}
	if limit > MaxReadLimit {
		limit = MaxReadLimit
	}
	offset := req.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > MaxReadOffset {
		offset = MaxReadOffset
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
			return ReadQueryResult{}
		}
		op := strings.ToUpper(strings.TrimSpace(f.Op))
		if !validTypes[op] {
			return ReadQueryResult{}
		}
		quoted := quoteIdentifier(tableAlias) + "." + quoteIdentifier(f.Column)

		switch op {
		case "IN", "NOT IN":
			values := toSlice(f.Value)
			if len(values) > MaxInListValues {
				return ReadQueryResult{}
			}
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

	aliases := map[string]bool{tableAlias: true}
	for i, rel := range req.Relations {
		fk := rel.FK
		if !validIdentifier(fk.ForeignKeyTable) || !validIdentifier(fk.PrimaryKeyTable) ||
			!validIdentifier(fk.ForeignKeyColumn) || !validIdentifier(fk.PrimaryKeyColumn) ||
			(fk.ForeignKeySchema != "" && !validIdentifier(fk.ForeignKeySchema)) ||
			(fk.PrimaryKeySchema != "" && !validIdentifier(fk.PrimaryKeySchema)) ||
			fk.ForeignKeyTable != req.Table || (fk.ForeignKeySchema != "" && fk.ForeignKeySchema != req.Schema) {
			return ReadQueryResult{}
		}
		alias := rel.As
		if !validIdentifier(alias) || aliases[alias] {
			alias = fmt.Sprintf("j%d", i+1)
			for aliases[alias] {
				alias += "_"
			}
		}
		aliases[alias] = true
		joins = append(joins, fmt.Sprintf(
			"LEFT JOIN %s AS %s ON %s.%s = %s.%s",
			qualify(fk.PrimaryKeySchema, fk.PrimaryKeyTable),
			quoteIdentifier(alias),
			quoteIdentifier(alias),
			quoteIdentifier(fk.PrimaryKeyColumn),
			quoteIdentifier(tableAlias),
			quoteIdentifier(fk.ForeignKeyColumn),
		))
	}

	if len(joins) > 0 {
		fromSQL += "\n" + strings.Join(joins, "\n")
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "\nWHERE " + strings.Join(where, "\n  AND ")
	}

	query := "SELECT * FROM " + fromSQL + whereSQL
	totalSQL := "SELECT COUNT(*) FROM " + fromSQL + whereSQL
	totalArgs := append([]interface{}(nil), args...)

	args = append(args, limit, offset)
	query += fmt.Sprintf("\nLIMIT $%d OFFSET $%d", len(args)-1, len(args))

	return ReadQueryResult{
		Query:     query,
		Args:      args,
		TotalSQL:  totalSQL,
		TotalArgs: totalArgs,
		Limit:     limit,
		Offset:    offset,
	}
}

// qualify returns a schema-qualified, quoted table name when a schema is given.
func qualify(schema, table string) string {
	if schema == "" {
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
