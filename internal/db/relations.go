package db

import (
	"sort"
	"strings"
)

// fkConstraint is one foreign key constraint with its column pairs in order.
type fkConstraint struct {
	Name          string
	ChildTable    string
	ChildColumns  []string
	ParentSchema  string
	ParentTable   string
	ParentColumns []string
}

// loadFKConstraints reads foreign keys for tables in the given schema.
func (l *Loader) loadFKConstraints(schema string) ([]fkConstraint, error) {
	const query = `
		SELECT con.conname,
		       child.relname AS child_table,
		       att.attname AS child_column,
		       parent_ns.nspname AS parent_schema,
		       parent.relname AS parent_table,
		       patt.attname AS parent_column,
		       ord.ord
		FROM pg_constraint con
		JOIN pg_class child ON child.oid = con.conrelid
		JOIN pg_namespace child_ns ON child_ns.oid = child.relnamespace
		JOIN pg_class parent ON parent.oid = con.confrelid
		JOIN pg_namespace parent_ns ON parent_ns.oid = parent.relnamespace
		JOIN LATERAL unnest(con.conkey, con.confkey) WITH ORDINALITY
		     AS ord(child_attnum, parent_attnum, ord) ON true
		JOIN pg_attribute att ON att.attrelid = child.oid AND att.attnum = ord.child_attnum
		JOIN pg_attribute patt ON patt.attrelid = parent.oid AND patt.attnum = ord.parent_attnum
		WHERE con.contype = 'f' AND child_ns.nspname = $1
		ORDER BY con.conname, ord.ord
	`

	rows, err := l.conn.Query(query, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byKey := make(map[string]*fkConstraint)
	order := make([]string, 0)

	for rows.Next() {
		var (
			name, childTable, childColumn string
			parentSchema, parentTable     string
			parentColumn                  string
			position                      int
		)
		if err := rows.Scan(&name, &childTable, &childColumn, &parentSchema, &parentTable, &parentColumn, &position); err != nil {
			return nil, err
		}
		key := childTable + "\x00" + name
		fk, ok := byKey[key]
		if !ok {
			fk = &fkConstraint{
				Name:         name,
				ChildTable:   childTable,
				ParentSchema: parentSchema,
				ParentTable:  parentTable,
			}
			byKey[key] = fk
			order = append(order, key)
		}
		fk.ChildColumns = append(fk.ChildColumns, childColumn)
		fk.ParentColumns = append(fk.ParentColumns, parentColumn)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]fkConstraint, 0, len(order))
	for _, key := range order {
		out = append(out, *byKey[key])
	}
	return out, nil
}

// loadUniqueKeys maps table -> set of column-set keys that are unique (PK or UNIQUE).
func (l *Loader) loadUniqueKeys(schema string) (map[string]map[string]bool, error) {
	constraints := `
		SELECT c.relname, con.conname, att.attname, k.ord
		FROM pg_constraint con
		JOIN pg_class c ON c.oid = con.conrelid
		JOIN pg_namespace ns ON ns.oid = c.relnamespace
		JOIN LATERAL unnest(con.conkey) WITH ORDINALITY AS k(attnum, ord) ON true
		JOIN pg_attribute att ON att.attrelid = c.oid AND att.attnum = k.attnum
		WHERE ns.nspname = $1 AND con.contype IN ('p', 'u')
		ORDER BY c.relname, con.conname, k.ord
	`

	out := make(map[string]map[string]bool)

	rows, err := l.conn.Query(constraints, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type uniqueGroup struct {
		table   string
		columns []string
	}
	groups := make(map[string]*uniqueGroup)
	order := make([]string, 0)

	for rows.Next() {
		var table, name, column string
		var position int
		if err := rows.Scan(&table, &name, &column, &position); err != nil {
			return nil, err
		}
		key := table + "\x00" + name
		g, ok := groups[key]
		if !ok {
			g = &uniqueGroup{table: table}
			groups[key] = g
			order = append(order, key)
		}
		g.columns = append(g.columns, column)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, key := range order {
		g := groups[key]
		if out[g.table] == nil {
			out[g.table] = make(map[string]bool)
		}
		out[g.table][columnsKey(g.columns)] = true
	}

	// Unique indexes that are not backed by a p/u constraint also make a
	// foreign key column set unique (and therefore one-to-one).
	indexes := `
		SELECT c.relname, i.relname, att.attname, k.ord
		FROM pg_index ix
		JOIN pg_class c ON c.oid = ix.indrelid
		JOIN pg_class i ON i.oid = ix.indexrelid
		JOIN pg_namespace ns ON ns.oid = c.relnamespace
		JOIN LATERAL unnest(ix.indkey) WITH ORDINALITY AS k(attnum, ord) ON true
		JOIN pg_attribute att ON att.attrelid = c.oid AND att.attnum = k.attnum
		WHERE ns.nspname = $1 AND ix.indisunique AND NOT ix.indisprimary
		ORDER BY c.relname, i.relname, k.ord
	`

	irows, err := l.conn.Query(indexes, schema)
	if err != nil {
		return nil, err
	}
	defer irows.Close()

	idxGroups := make(map[string]*uniqueGroup)
	idxOrder := make([]string, 0)
	for irows.Next() {
		var table, name, column string
		var position int
		if err := irows.Scan(&table, &name, &column, &position); err != nil {
			return nil, err
		}
		key := table + "\x00" + name
		g, ok := idxGroups[key]
		if !ok {
			g = &uniqueGroup{table: table}
			idxGroups[key] = g
			idxOrder = append(idxOrder, key)
		}
		g.columns = append(g.columns, column)
	}
	if err := irows.Err(); err != nil {
		return nil, err
	}

	for _, key := range idxOrder {
		g := idxGroups[key]
		if out[g.table] == nil {
			out[g.table] = make(map[string]bool)
		}
		out[g.table][columnsKey(g.columns)] = true
	}

	return out, nil
}

// loadPrimaryKeyColumns maps table -> set of columns in its primary key.
func (l *Loader) loadPrimaryKeyColumns(schema string) (map[string]map[string]bool, error) {
	const query = `
		SELECT c.relname, att.attname
		FROM pg_constraint con
		JOIN pg_class c ON c.oid = con.conrelid
		JOIN pg_namespace ns ON ns.oid = c.relnamespace
		JOIN LATERAL unnest(con.conkey) WITH ORDINALITY AS k(attnum, ord) ON true
		JOIN pg_attribute att ON att.attrelid = c.oid AND att.attnum = k.attnum
		WHERE ns.nspname = $1 AND con.contype = 'p'
	`

	rows, err := l.conn.Query(query, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]map[string]bool)
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return nil, err
		}
		if out[table] == nil {
			out[table] = make(map[string]bool)
		}
		out[table][column] = true
	}
	return out, rows.Err()
}

// buildRelations classifies foreign keys and join tables by cardinality.
func buildRelations(schema string, fks []fkConstraint, uniques map[string]map[string]bool) Relations {
	res := Relations{
		OneToMany:  []Relation{},
		ManyToOne:  []Relation{},
		OneToOne:   []Relation{},
		ManyToMany: []Relation{},
	}

	byChild := make(map[string][]fkConstraint)
	for _, fk := range fks {
		byChild[fk.ChildTable] = append(byChild[fk.ChildTable], fk)
	}

	// Tables participating in a many-to-many detected join are excluded from
	// the one-to-many / many-to-one lists for those specific columns.
	joinTables := make(map[string]bool)

	for _, fk := range fks {
		childCols := append([]string(nil), fk.ChildColumns...)
		parentCols := append([]string(nil), fk.ParentColumns...)

		if uniques[fk.ChildTable][columnsKey(childCols)] {
			res.OneToOne = append(res.OneToOne,
				Relation{
					Kind:        "one_to_one",
					FromSchema:  schema,
					FromTable:   fk.ChildTable,
					FromColumns: childCols,
					ToSchema:    fk.ParentSchema,
					ToTable:     fk.ParentTable,
					ToColumns:   parentCols,
				},
				Relation{
					Kind:        "one_to_one",
					FromSchema:  fk.ParentSchema,
					FromTable:   fk.ParentTable,
					FromColumns: parentCols,
					ToSchema:    schema,
					ToTable:     fk.ChildTable,
					ToColumns:   childCols,
				},
			)
			continue
		}

		res.ManyToOne = append(res.ManyToOne, Relation{
			Kind:        "many_to_one",
			FromSchema:  schema,
			FromTable:   fk.ChildTable,
			FromColumns: childCols,
			ToSchema:    fk.ParentSchema,
			ToTable:     fk.ParentTable,
			ToColumns:   parentCols,
		})
		res.OneToMany = append(res.OneToMany, Relation{
			Kind:        "one_to_many",
			FromSchema:  fk.ParentSchema,
			FromTable:   fk.ParentTable,
			FromColumns: parentCols,
			ToSchema:    schema,
			ToTable:     fk.ChildTable,
			ToColumns:   childCols,
		})
	}

	// many-to-many: a unique key made of exactly two foreign key column sets.
	for table, keys := range uniques {
		tableFKs := byChild[table]
		if len(tableFKs) < 2 {
			continue
		}
		for key := range keys {
			for i := 0; i < len(tableFKs); i++ {
				for j := i + 1; j < len(tableFKs); j++ {
					a, b := tableFKs[i], tableFKs[j]
					if !disjoint(a.ChildColumns, b.ChildColumns) {
						continue
					}
					union := append(append([]string(nil), a.ChildColumns...), b.ChildColumns...)
					if columnsKey(union) != key {
						continue
					}
					res.ManyToMany = append(res.ManyToMany, Relation{
						Kind:        "many_to_many",
						FromSchema:  a.ParentSchema,
						FromTable:   a.ParentTable,
						FromColumns: append([]string(nil), a.ParentColumns...),
						ToSchema:    b.ParentSchema,
						ToTable:     b.ParentTable,
						ToColumns:   append([]string(nil), b.ParentColumns...),
						JoinTable:   table,
					})
					joinTables[table] = true
				}
			}
		}
	}

	if len(joinTables) > 0 {
		res.OneToMany = filterRelations(res.OneToMany, func(r Relation) bool {
			return !joinTables[r.ToTable]
		})
		res.ManyToOne = filterRelations(res.ManyToOne, func(r Relation) bool {
			return !joinTables[r.FromTable]
		})
	}

	res.OneToMany = dedupeRelations(res.OneToMany)
	res.ManyToOne = dedupeRelations(res.ManyToOne)
	res.OneToOne = dedupeRelations(res.OneToOne)
	res.ManyToMany = dedupeRelations(res.ManyToMany)

	sortRelations(res.OneToMany)
	sortRelations(res.ManyToOne)
	sortRelations(res.OneToOne)
	sortRelations(res.ManyToMany)

	return res
}

func filterRelations(in []Relation, keep func(Relation) bool) []Relation {
	out := in[:0]
	for _, r := range in {
		if keep(r) {
			out = append(out, r)
		}
	}
	return out
}

func dedupeRelations(in []Relation) []Relation {
	seen := make(map[string]bool, len(in))
	out := make([]Relation, 0, len(in))
	for _, r := range in {
		key := strings.Join([]string{
			r.Kind, r.FromSchema, r.FromTable, columnsKey(r.FromColumns),
			r.ToSchema, r.ToTable, columnsKey(r.ToColumns), r.JoinTable,
		}, "|")
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, r)
	}
	return out
}

func sortRelations(rels []Relation) {
	sort.Slice(rels, func(i, j int) bool {
		a, b := rels[i], rels[j]
		if a.FromTable != b.FromTable {
			return a.FromTable < b.FromTable
		}
		if a.ToTable != b.ToTable {
			return a.ToTable < b.ToTable
		}
		return a.JoinTable < b.JoinTable
	})
}

// columnsKey returns a stable key for a column set.
func columnsKey(cols []string) string {
	sorted := append([]string(nil), cols...)
	sort.Strings(sorted)
	return strings.Join(sorted, ",")
}

func disjoint(a, b []string) bool {
	set := make(map[string]bool, len(a))
	for _, c := range a {
		set[c] = true
	}
	for _, c := range b {
		if set[c] {
			return false
		}
	}
	return true
}
