package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ninofelino12/sqlbuilder/internal/db"
)

const (
	defaultOneToManyLimit = 100
	maxOneToManyLimit     = 500
	maxOneToManyOffset    = 1_000_000
)

// OneToManyData returns child rows for one parent row. It is deliberately
// GET-only and never accepts caller-supplied SQL or writable operations.
// GET /api/one-to-many/data?schema=public&parent_table=transactions&child_table=transaction_items&foreign_key=transaction_id&parent_id=1
func (s *Service) OneToManyData(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		writeOneToManyError(w, http.StatusMethodNotAllowed, "method not allowed; this endpoint is read-only")
		return
	}
	if s.loader == nil {
		writeOneToManyError(w, http.StatusServiceUnavailable, "database not configured")
		return
	}

	q := r.URL.Query()
	childSchema := strings.TrimSpace(q.Get("schema"))
	if childSchema == "" {
		childSchema = "public"
	}
	parentSchema := strings.TrimSpace(q.Get("parent_schema"))
	if parentSchema == "" {
		parentSchema = childSchema
	}
	parentTable := strings.TrimSpace(q.Get("parent_table"))
	childTable := strings.TrimSpace(q.Get("child_table"))
	foreignKey := strings.TrimSpace(q.Get("foreign_key"))
	parentID, hasParentID := q["parent_id"]
	if parentTable == "" || childTable == "" || foreignKey == "" || !hasParentID || len(parentID) != 1 || len(parentID[0]) > 256 {
		writeOneToManyError(w, http.StatusBadRequest, "parent_table, child_table, foreign_key, and one parent_id are required")
		return
	}

	limit, err := parseOneToManyInt(q.Get("limit"), defaultOneToManyLimit, 1, maxOneToManyLimit)
	if err != nil {
		writeOneToManyError(w, http.StatusBadRequest, "limit must be between 1 and 500")
		return
	}
	offset, err := parseOneToManyInt(q.Get("offset"), 0, 0, maxOneToManyOffset)
	if err != nil {
		writeOneToManyError(w, http.StatusBadRequest, "offset must be between 0 and 1000000")
		return
	}

	metadata, err := s.loader.MetadataForSchema(childSchema)
	if err != nil {
		writeOneToManyError(w, http.StatusInternalServerError, "unable to load schema metadata")
		return
	}
	relation, child, err := findOneToManyDataRelation(metadata, parentSchema, parentTable, childSchema, childTable, foreignKey)
	if err != nil {
		writeOneToManyError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(relation.FromColumns) != 1 || len(relation.ToColumns) != 1 {
		writeOneToManyError(w, http.StatusBadRequest, "composite foreign keys are not supported by this endpoint")
		return
	}

	childAlias := "c"
	query := "SELECT " + childAlias + ".* FROM " + quoteOneToManyIdentifier(relation.ToSchema) + "." + quoteOneToManyIdentifier(relation.ToTable) + " AS " + childAlias +
		" WHERE " + childAlias + "." + quoteOneToManyIdentifier(relation.ToColumns[0]) + " = $1"
	pkColumns := make([]string, 0)
	for _, column := range child.Columns {
		if column.PrimaryKey {
			pkColumns = append(pkColumns, column.Name)
		}
	}
	if len(pkColumns) > 0 {
		query += " ORDER BY "
		for i, column := range pkColumns {
			if i > 0 {
				query += ", "
			}
			query += childAlias + "." + quoteOneToManyIdentifier(column)
		}
	}
	query += " LIMIT $2 OFFSET $3"

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tx, err := s.loader.DB().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		writeOneToManyError(w, http.StatusInternalServerError, "unable to start read-only query")
		return
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, query, parentID[0], limit, offset)
	if err != nil {
		writeOneToManyError(w, http.StatusInternalServerError, "unable to read child rows")
		return
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		writeOneToManyError(w, http.StatusInternalServerError, "unable to read result columns")
		return
	}
	resultRows := make([]map[string]interface{}, 0)
	for rows.Next() {
		values := make([]interface{}, len(columns))
		dest := make([]interface{}, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			writeOneToManyError(w, http.StatusInternalServerError, "unable to decode child row")
			return
		}
		row := make(map[string]interface{}, len(columns))
		for i, value := range values {
			if bytes, ok := value.([]byte); ok {
				row[columns[i]] = string(bytes)
			} else {
				row[columns[i]] = value
			}
		}
		resultRows = append(resultRows, row)
	}
	if err := rows.Err(); err != nil {
		writeOneToManyError(w, http.StatusInternalServerError, "unable to read child rows")
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"schema":        childSchema,
		"parent_schema": parentSchema,
		"parent_table":  parentTable,
		"child_table":   childTable,
		"foreign_key":   foreignKey,
		"parent_id":     parentID[0],
		"limit":         limit,
		"offset":        offset,
		"count":         len(resultRows),
		"rows":          resultRows,
	})
}

func findOneToManyDataRelation(metadata *db.Metadata, parentSchema, parentTable, childSchema, childTable, foreignKey string) (db.Relation, db.Table, error) {
	var matched *db.Relation
	for i := range metadata.Relations.OneToMany {
		relation := &metadata.Relations.OneToMany[i]
		if relation.FromSchema != parentSchema || relation.FromTable != parentTable ||
			relation.ToSchema != childSchema || relation.ToTable != childTable {
			continue
		}
		foreignKeyMatches := false
		for _, column := range relation.ToColumns {
			if column == foreignKey {
				foreignKeyMatches = true
				break
			}
		}
		if !foreignKeyMatches {
			continue
		}
		if matched != nil {
			return db.Relation{}, db.Table{}, fmt.Errorf("relationship is ambiguous; specify a unique foreign_key")
		}
		matched = relation
	}
	if matched == nil {
		return db.Relation{}, db.Table{}, fmt.Errorf("requested parent, child, and foreign_key do not match a one-to-many relationship")
	}

	for _, table := range metadata.Tables {
		if table.Schema == childSchema && table.Name == childTable {
			return *matched, table, nil
		}
	}
	return db.Relation{}, db.Table{}, fmt.Errorf("child table is not present in the selected schema")
}

func parseOneToManyInt(raw string, defaultValue, minimum, maximum int) (int, error) {
	if raw == "" {
		return defaultValue, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < minimum || value > maximum {
		return 0, fmt.Errorf("integer is outside allowed range")
	}
	return value, nil
}

func quoteOneToManyIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

func writeOneToManyError(w http.ResponseWriter, status int, message string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
