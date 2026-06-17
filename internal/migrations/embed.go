// Package migrations embeds the goose SQL migration files. embed.go MUST live
// inside this directory (a parent-path //go:embed does not compile), per the
// verified base in DESIGN.md §7. Dialect-specific files live under postgres/.
package migrations

import "embed"

// FS holds the embedded PostgreSQL migration files (00001..00010).
//
//go:embed postgres/*.sql
var FS embed.FS

// PostgresDir is the subdirectory within FS that holds the Postgres dialect files.
const PostgresDir = "postgres"
