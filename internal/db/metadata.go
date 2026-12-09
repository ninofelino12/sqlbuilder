package db

import (
	"database/sql"
	"strings"
	"sync"
	"time"
)

// metadataTTL is how long a cached schema is reused before reloading.
const metadataTTL = 5 * time.Minute

type cachedMetadata struct {
	data     *Metadata
	loadedAt time.Time
}

type Loader struct {
	conn *sql.DB

	mu    sync.RWMutex
	cache map[string]cachedMetadata
}

func NewLoader(conn *sql.DB) *Loader {
	return &Loader{conn: conn, cache: make(map[string]cachedMetadata)}
}

// Invalidate drops cached metadata so the next request reloads from the database.
func (l *Loader) Invalidate() {
	l.mu.Lock()
	l.cache = make(map[string]cachedMetadata)
	l.mu.Unlock()
}

func (l *Loader) DB() *sql.DB {
	return l.conn
}

// MetadataForSchema returns cached metadata when fresh, otherwise loads it.
func (l *Loader) MetadataForSchema(schema string) (*Metadata, error) {
	return l.metadataForSchema(schema, false)
}

// RefreshMetadata loads metadata from the database, replacing any cached value.
func (l *Loader) RefreshMetadata(schema string) (*Metadata, error) {
	return l.metadataForSchema(schema, true)
}

func (l *Loader) metadataForSchema(schema string, force bool) (*Metadata, error) {
	if !force {
		l.mu.RLock()
		entry, ok := l.cache[schema]
		l.mu.RUnlock()
		if ok && time.Since(entry.loadedAt) < metadataTTL {
			return entry.data, nil
		}
	}

	m, err := l.loadSchema(schema)
	if err != nil {
		return nil, err
	}

	l.mu.Lock()
	l.cache[schema] = cachedMetadata{data: m, loadedAt: time.Now()}
	l.mu.Unlock()
	return m, nil
}

func (l *Loader) loadSchema(schema string) (*Metadata, error) {
	tables, err := l.loadTables(schema)
	if err != nil {
		return nil, err
	}

	columnsByTable, err := l.loadColumns(schema, tables)
	if err != nil {
		return nil, err
	}

	fks, err := l.loadForeignKeys()
	if err != nil {
		return nil, err
	}

	constraints, err := l.loadFKConstraints(schema)
	if err != nil {
		return nil, err
	}

	uniques, err := l.loadUniqueKeys(schema)
	if err != nil {
		return nil, err
	}

	primaryKeys, err := l.loadPrimaryKeyColumns(schema)
	if err != nil {
		return nil, err
	}

	out := &Metadata{
		Schema:    schema,
		Tables:    make([]Table, 0, len(tables)),
		Relations: buildRelations(schema, constraints, uniques),
	}

	for _, t := range tables {
		cols := columnsByTable[t.Name]
		for i := range cols {
			cols[i].PrimaryKey = primaryKeys[t.Name][cols[i].Name]
		}
		tblFKs := make([]ForeignKey, 0, len(fks))
		for _, fk := range fks {
			if sameSchemaOrEmpty(fk.ForeignKeySchema, schema) && fk.ForeignKeyTable == t.Name {
				tblFKs = append(tblFKs, fk)
			}
		}
		out.Tables = append(out.Tables, Table{
			Name:        t.Name,
			Schema:      schema,
			Columns:     cols,
			ForeignKeys: tblFKs,
		})
	}

	return out, nil
}

func (l *Loader) loadTables(schema string) ([]Table, error) {
	query := `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = $1
		AND table_type = 'BASE TABLE'
		ORDER BY table_name
	`
	rows, err := l.conn.Query(query, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tables := make([]Table, 0)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables = append(tables, Table{Name: name, Schema: schema})
	}
	return tables, rows.Err()
}

func (l *Loader) loadColumns(schema string, tables []Table) (map[string][]Column, error) {
	out := make(map[string][]Column, len(tables))
	for _, t := range tables {
		out[t.Name] = nil
	}

	query := `
		SELECT column_name, data_type, is_nullable, column_default, table_name
		FROM information_schema.columns
		WHERE table_schema = $1
		ORDER BY table_name, ordinal_position
	`
	rows, err := l.conn.Query(query, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var name, dataType, tableName string
		var nullable sql.NullString
		var columnDefault sql.NullString
		if err := rows.Scan(&name, &dataType, &nullable, &columnDefault, &tableName); err != nil {
			return nil, err
		}
		notNull := strings.EqualFold(nullable.String, "NO")
		def := defaultPointer(columnDefault.String)
		col := Column{
			Name:    name,
			Type:    dataType,
			NotNull: notNull,
			Default: def,
		}
		if current, ok := out[tableName]; ok {
			out[tableName] = append(current, col)
		}
	}
	return out, rows.Err()
}

func (l *Loader) loadForeignKeys() ([]ForeignKey, error) {
	query := `
		SELECT
			kcu.table_schema AS foreign_key_schema,
			kcu.table_name AS foreign_key_table,
			kcu.column_name AS foreign_key_column,
			rcu.table_schema AS primary_key_schema,
			rcu.table_name AS primary_key_table,
			rcu.column_name AS primary_key_column
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
			ON tc.constraint_name = kcu.constraint_name
			AND tc.table_schema = kcu.table_schema
		JOIN information_schema.referential_constraints rc
			ON tc.constraint_name = rc.constraint_name
			AND tc.table_schema = rc.constraint_schema
		JOIN information_schema.key_column_usage rcu
			ON rc.unique_constraint_name = rcu.constraint_name
			AND rc.unique_constraint_schema = rcu.table_schema
		WHERE tc.constraint_type = 'FOREIGN KEY'
	`
	rows, err := l.conn.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	fks := make([]ForeignKey, 0)
	for rows.Next() {
		var fk ForeignKey
		if err := rows.Scan(
			&fk.ForeignKeySchema,
			&fk.ForeignKeyTable,
			&fk.ForeignKeyColumn,
			&fk.PrimaryKeySchema,
			&fk.PrimaryKeyTable,
			&fk.PrimaryKeyColumn,
		); err != nil {
			return nil, err
		}
		fks = append(fks, fk)
	}
	return fks, rows.Err()
}

func sameSchemaOrEmpty(a, b string) bool {
	if a == "" || b == "" {
		return true
	}
	return strings.EqualFold(a, b)
}

// Schemas lists the user-visible schemas in the database.
func (l *Loader) Schemas() ([]Schema, error) {
	query := `
		SELECT schema_name
		FROM information_schema.schemata
		WHERE schema_name NOT IN ('pg_catalog', 'information_schema')
		AND schema_name NOT LIKE 'pg_toast%'
		AND schema_name NOT LIKE 'pg_temp%'
		ORDER BY schema_name
	`
	rows, err := l.conn.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Schema, 0)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, Schema{Name: name})
	}
	return out, rows.Err()
}

func defaultPointer(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
