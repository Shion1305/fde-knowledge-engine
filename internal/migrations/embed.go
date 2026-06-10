// Package migrations embeds the goose SQL migration files. embed.go MUST live
// inside this directory (a parent-path //go:embed does not compile), per the
// verified base in DESIGN.md §7. Dialect-specific files live under sqlite/
// (future: postgres/).
package migrations

import "embed"

// FS holds the embedded SQLite migration files (00001..00009).
//
//go:embed sqlite/*.sql
var FS embed.FS

// SQLiteDir is the subdirectory within FS that holds the SQLite dialect files.
const SQLiteDir = "sqlite"
