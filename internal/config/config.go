// Package config resolves runtime configuration from flags and environment.
// Precedence: explicit flag > environment variable > default.
package config

import (
	"os"
	"path/filepath"
)

// Engine identifies which coding-agent CLI the ResearchRunner adapter drives.
type Engine string

const (
	EngineClaude Engine = "claude" // default; installed on the dev machine
	EngineCodex  Engine = "codex"
)

// Config holds globally-resolved settings shared across subcommands.
type Config struct {
	DBPath   string // SQLite file path
	Engine   Engine // research engine (claude|codex)
	LogLevel string // debug|info|warn|error
	// NoAutoMigrate disables the startup auto-migrate (ops escape hatch).
	NoAutoMigrate bool
}

// Defaults returns a Config populated from environment variables, falling back
// to built-in defaults. Flags layered on top of this in cmd/root.go.
func Defaults() Config {
	c := Config{
		DBPath:   envOr("FIRM_DB", defaultDBPath()),
		Engine:   Engine(envOr("FIRM_ENGINE", string(EngineClaude))),
		LogLevel: envOr("FIRM_LOG_LEVEL", "info"),
	}
	return c
}

// defaultDBPath puts the DB under ./data so it is gitignored by default.
func defaultDBPath() string {
	return filepath.Join("data", "firm.db")
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
