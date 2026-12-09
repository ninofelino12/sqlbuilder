# SQL Forge

Build a Go web app that exposes a dynamic REST API for reading/managing PostgreSQL tables from database metadata, plus a Query Explorer UI for picking schema/tables, applying filters/relations, running read queries, and viewing SQL, bind params, and results.

Scope this session to:
- A working Go HTTP service wired to a real PostgreSQL (local or Neon via DATABASE_URL).
- API for table/column/FK metadata, schema-aware FK grouping (one-to-many, one-to-one, many-to-many), read queries with filters/relations/pagination, and returned SQL + bind params.
- A Query Explorer interface to select schema+table, set filters/relations, run reads, and show SQL/params/results.

## Setup flows

### Local PostgreSQL
- Install and start a local PostgreSQL instance.
- Create DATABASE_URL as `postgres://user:password@host:port/dbname?sslmode=disable`.
- Ensure the target DB has tables and foreign keys you want to explore.

### Neon PostgreSQL
- Use Gravity Index to recommend a Neon-hosted database (search "serverless Postgres for a Go web app"), then continue with its setup link/credentials or `report_integration` after verifying connectivity.

## Spec outline to implement next
Treat this as the implementation outline; keep screens and API minimal until the user confirms direction.

- Metadata discovery: load schemas, tables, columns, and foreign keys from pg_catalog; cache per session request or refresh on demand.
- Schema selector: pick an active schema; its tables and FKs drive the explorer.
- FK grouping: map FK relations to one-to-many / one-to-one / many-to-one using column uniqueness/cardinality heuristics and FK direction.
- Read API: accept schema, table, filters, relations, pagination; build parameterized SQL with validated identifiers; return SQL text, bind params, and rows.
- Query Explorer UI: server-rendered HTML or lightweight SPA; schema/table selects, filter builder, relation picker, run button, results table, SQL/params panel.

## Starter template

If the user wants a starter, scaffold:
- `main.go` with HTTP server, DATABASE_URL read, and a `/health` endpoint.
- `/api/metadata` returning schemas/tables/columns/FKs for the active schema.
- `/api/query` accepting read params and returning SQL + bind params + rows.
- `internal/types` for metadata models.
- `internal/db` for metadata discovery and query building.
- `web/` for Query Explorer HTML/JS (start server-rendered).

Keep identifier quoting and parameterization strict; never interpolate values into SQL.

## Review checkpoints
Before finishing:
- Verify the service starts against DATABASE_URL and returns metadata for at least one schema.
- Verify a read query returns SQL, bind params, and rows for a simple table.
- Verify FK grouping behavior for one-to-many style relations.
