package db

// Schema represents a PostgreSQL schema.
type Schema struct {
	Name string `json:"name"`
}

// Column represents a table column.
type Column struct {
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	NotNull    bool    `json:"not_null"`
	PrimaryKey bool    `json:"primary_key"`
	Default    *string `json:"default,omitempty"`
}

// ForeignKey represents a foreign key relationship.
type ForeignKey struct {
	PrimaryKeySchema string `json:"primary_key_schema"`
	PrimaryKeyTable  string `json:"primary_key_table"`
	PrimaryKeyColumn string `json:"primary_key_column"`
	ForeignKeySchema string `json:"foreign_key_schema"`
	ForeignKeyTable  string `json:"foreign_key_table"`
	ForeignKeyColumn string `json:"foreign_key_column"`
}

// Table represents a table with its columns and foreign keys.
type Table struct {
	Name        string       `json:"name"`
	Schema      string       `json:"schema"`
	Columns     []Column     `json:"columns"`
	ForeignKeys []ForeignKey `json:"foreign_keys"`
}

// Relation is one classified relationship between two tables.
type Relation struct {
	Kind        string   `json:"kind"`
	FromSchema  string   `json:"from_schema"`
	FromTable   string   `json:"from_table"`
	FromColumns []string `json:"from_columns"`
	ToSchema    string   `json:"to_schema"`
	ToTable     string   `json:"to_table"`
	ToColumns   []string `json:"to_columns"`
	JoinTable   string   `json:"join_table,omitempty"`
}

// Relations groups relations by cardinality.
type Relations struct {
	OneToMany  []Relation `json:"one_to_many"`
	ManyToOne  []Relation `json:"many_to_one"`
	OneToOne   []Relation `json:"one_to_one"`
	ManyToMany []Relation `json:"many_to_many"`
}

// Metadata represents metadata for one schema.
type Metadata struct {
	Schema    string    `json:"schema"`
	Tables    []Table   `json:"tables"`
	Relations Relations `json:"relations"`
}
