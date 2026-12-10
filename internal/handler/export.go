package handler

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ninofelino12/sqlbuilder/internal/db"
)

// exportMarkdown renders metadata as a readable Markdown document.
func exportMarkdown(m *db.Metadata) string {
	var b strings.Builder

	fmt.Fprintf(&b, "# Schema: %s\n\n", m.Schema)
	fmt.Fprintf(&b, "%s\n\n", plural(len(m.Tables), "table"))

	if len(m.Relations.OneToMany)+len(m.Relations.ManyToOne)+len(m.Relations.OneToOne)+len(m.Relations.ManyToMany) > 0 {
		b.WriteString("## Relations\n\n")
		writeMarkdownRelations(&b, "One to many", m.Relations.OneToMany)
		writeMarkdownRelations(&b, "Many to one", m.Relations.ManyToOne)
		writeMarkdownRelations(&b, "One to one", m.Relations.OneToOne)
		writeMarkdownRelations(&b, "Many to many", m.Relations.ManyToMany)
	}

	for _, t := range m.Tables {
		fmt.Fprintf(&b, "## %s\n\n", t.Name)
		if len(t.Columns) == 0 {
			b.WriteString("_no columns_\n\n")
		} else {
			b.WriteString("| Column | Type | Nullable | Default |\n")
			b.WriteString("|---|---|---|---|\n")
			for _, c := range t.Columns {
				nullable := "YES"
				if c.NotNull {
					nullable = "NO"
				}
				def := ""
				if c.Default != nil {
					def = strings.ReplaceAll(*c.Default, "|", `\|`)
				}
				fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", c.Name, c.Type, nullable, def)
			}
			b.WriteString("\n")
		}

		if len(t.ForeignKeys) > 0 {
			b.WriteString("**Foreign keys**\n\n")
			for _, fk := range t.ForeignKeys {
				fmt.Fprintf(&b, "- `%s` → `%s.%s`\n", fk.ForeignKeyColumn, fk.PrimaryKeyTable, fk.PrimaryKeyColumn)
			}
			b.WriteString("\n")
		}
	}

	return b.String()
}

// writeMarkdownRelations renders one cardinality group as a Markdown list.
func writeMarkdownRelations(b *strings.Builder, title string, rels []db.Relation) {
	if len(rels) == 0 {
		return
	}
	fmt.Fprintf(b, "### %s (%d)\n\n", title, len(rels))
	for _, r := range rels {
		fmt.Fprintf(b, "- `%s` (%s) → `%s` (%s)",
			r.FromTable, strings.Join(r.FromColumns, ", "),
			r.ToTable, strings.Join(r.ToColumns, ", "))
		if r.JoinTable != "" {
			fmt.Fprintf(b, " via `%s`", r.JoinTable)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
}

// exportText renders metadata as a plain-text document.
func exportText(m *db.Metadata) string {
	var b strings.Builder

	fmt.Fprintf(&b, "Schema: %s\n", m.Schema)
	fmt.Fprintf(&b, "Tables: %d\n", len(m.Tables))

	writeTextRelations(&b, "ONE TO MANY", m.Relations.OneToMany)
	writeTextRelations(&b, "MANY TO ONE", m.Relations.ManyToOne)
	writeTextRelations(&b, "ONE TO ONE", m.Relations.OneToOne)
	writeTextRelations(&b, "MANY TO MANY", m.Relations.ManyToMany)

	for _, t := range m.Tables {
		fmt.Fprintf(&b, "\n%s\n%s\n", t.Name, strings.Repeat("-", len(t.Name)))
		for _, c := range t.Columns {
			flags := make([]string, 0, 2)
			if c.NotNull {
				flags = append(flags, "not null")
			}
			if c.Default != nil {
				flags = append(flags, "default "+*c.Default)
			}
			suffix := ""
			if len(flags) > 0 {
				suffix = "  [" + strings.Join(flags, ", ") + "]"
			}
			fmt.Fprintf(&b, "  %-28s %s%s\n", c.Name, c.Type, suffix)
		}
		for _, fk := range t.ForeignKeys {
			fmt.Fprintf(&b, "  FK: %s -> %s.%s\n", fk.ForeignKeyColumn, fk.PrimaryKeyTable, fk.PrimaryKeyColumn)
		}
	}

	return b.String()
}

func writeTextRelations(b *strings.Builder, title string, rels []db.Relation) {
	if len(rels) == 0 {
		return
	}
	fmt.Fprintf(b, "\n%s (%d)\n", title, len(rels))
	for _, r := range rels {
		line := fmt.Sprintf("  %s(%s) -> %s(%s)", r.FromTable, strings.Join(r.FromColumns, ", "), r.ToTable, strings.Join(r.ToColumns, ", "))
		if r.JoinTable != "" {
			line += " via " + r.JoinTable
		}
		b.WriteString(line + "\n")
	}
}

// exportSQL renders a readable CREATE TABLE sketch for the schema.
func exportSQL(m *db.Metadata) string {
	var b strings.Builder

	fmt.Fprintf(&b, "-- Schema: %s (%d tables)\n", m.Schema, len(m.Tables))
	b.WriteString("-- Generated from information_schema; types are simplified, review before use.\n\n")

	for _, t := range m.Tables {
		fmt.Fprintf(&b, "CREATE TABLE %s.%s (\n", quoteName(m.Schema), quoteName(t.Name))

		lines := make([]string, 0, len(t.Columns)+len(t.ForeignKeys))
		for _, c := range t.Columns {
			line := "  " + quoteName(c.Name) + " " + c.Type
			if c.NotNull {
				line += " NOT NULL"
			}
			if c.Default != nil {
				line += " DEFAULT " + *c.Default
			}
			lines = append(lines, line)
		}
		for _, fk := range t.ForeignKeys {
			lines = append(lines, fmt.Sprintf(
				"  FOREIGN KEY (%s) REFERENCES %s.%s (%s)",
				quoteName(fk.ForeignKeyColumn),
				quoteName(fk.PrimaryKeySchema),
				quoteName(fk.PrimaryKeyTable),
				quoteName(fk.PrimaryKeyColumn),
			))
		}

		b.WriteString(strings.Join(lines, ",\n"))
		b.WriteString("\n);\n\n")
	}

	return b.String()
}

// plural returns "1 table" or "3 tables".
func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func quoteName(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// schemaIndex builds a Markdown index of every schema's tables.
func schemaIndex(entries map[string]*db.Metadata) string {
	schemas := make([]string, 0, len(entries))
	for name := range entries {
		schemas = append(schemas, name)
	}
	sort.Strings(schemas)

	var b strings.Builder
	b.WriteString("# SQL Forge metadata\n\n")

	for _, name := range schemas {
		m := entries[name]
		if m == nil {
			continue
		}
		fmt.Fprintf(&b, "## %s (%s)\n\n", name, plural(len(m.Tables), "table"))
		fmt.Fprintf(&b, "%d one-to-many · %d many-to-one · %d one-to-one · %d many-to-many\n\n",
			len(m.Relations.OneToMany),
			len(m.Relations.ManyToOne),
			len(m.Relations.OneToOne),
			len(m.Relations.ManyToMany))
		for _, t := range m.Tables {
			fmt.Fprintf(&b, "- %s — %s, %s\n",
				t.Name,
				plural(len(t.Columns), "column"),
				plural(len(t.ForeignKeys), "foreign key"),
			)
		}
		b.WriteString("\n")
	}

	return b.String()
}
