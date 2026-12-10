package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
)

// metadataStorageTable holds snapshots of loaded schema metadata. It lives in
// the same "tools" schema as the saved ERDs.
const metadataStorageTable = "metadata"

// SaveMetadata stores the current schema metadata as JSON in tools.metadata,
// creating the schema and table when they do not exist yet.
// POST /api/metadata/save?schema=public
func (s *Service) SaveMetadata(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	if !s.snapshotWritesEnabled {
		http.Error(w, `{"error":"snapshot writes are disabled"}`, http.StatusForbidden)
		return
	}
	if s.loader == nil {
		http.Error(w, `{"error":"database not configured"}`, http.StatusServiceUnavailable)
		return
	}

	schema := r.URL.Query().Get("schema")
	if schema == "" {
		schema = "public"
	}

	m, err := s.loader.MetadataForSchema(schema)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		return
	}

	payload, err := json.Marshal(m)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		return
	}

	conn := s.loader.DB()
	if conn == nil {
		http.Error(w, `{"error":"database not configured"}`, http.StatusServiceUnavailable)
		return
	}

	if err := ensureMetadataStorage(r, conn); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		return
	}

	ref := metadataStorageRef()
	var id int64
	err = conn.QueryRowContext(r.Context(),
		`INSERT INTO `+ref+` (schema_name, table_count, payload) VALUES ($1, $2, $3::jsonb) RETURNING id`,
		schema, len(m.Tables), string(payload),
	).Scan(&id)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, safeJSON(sanitize(err.Error()))), http.StatusInternalServerError)
		return
	}

	// The tools schema now has a new table, so drop cached metadata.
	s.loader.Invalidate()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"saved":       true,
		"id":          id,
		"schema":      schema,
		"table":       ref,
		"table_count": len(m.Tables),
	})
}

// ensureMetadataStorage creates the storage schema and table when missing.
func ensureMetadataStorage(r *http.Request, conn *sql.DB) error {
	if _, err := conn.ExecContext(r.Context(), `CREATE SCHEMA IF NOT EXISTS `+quoteIdent(erdStorageSchema)); err != nil {
		return err
	}
	_, err := conn.ExecContext(r.Context(), `CREATE TABLE IF NOT EXISTS `+metadataStorageRef()+` (
		id bigserial PRIMARY KEY,
		schema_name text NOT NULL,
		table_count integer NOT NULL DEFAULT 0,
		payload jsonb NOT NULL,
		created_at timestamptz NOT NULL DEFAULT now()
	)`)
	return err
}

// metadataStorageRef returns the quoted schema-qualified storage table name.
func metadataStorageRef() string {
	return quoteIdent(erdStorageSchema) + "." + quoteIdent(metadataStorageTable)
}
