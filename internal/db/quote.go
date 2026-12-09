package db

import "strings"

// validIdentifier checks whether a name is a safe SQL identifier. Hyphens are
// allowed because every identifier is quoted before it reaches the query.
func validIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

// quoteIdentifier returns a PostgreSQL-quoted identifier.
func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
