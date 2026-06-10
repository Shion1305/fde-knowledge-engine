// Package config resolves runtime configuration from flags and environment.
// Precedence: explicit flag > environment variable > repo-root .env > default.
package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Engine identifies which coding-agent CLI the ResearchRunner adapter drives.
type Engine string

const (
	EngineClaude Engine = "claude" // default; installed on the dev machine
	EngineCodex  Engine = "codex"
)

// Config holds globally-resolved settings shared across subcommands.
type Config struct {
	DatabaseURL string // Postgres DSN (env DATABASE_URL); supports sslnegotiation=direct
	Engine      Engine // research engine (claude|codex)
	LogLevel    string // debug|info|warn|error
	// NoAutoMigrate disables the startup auto-migrate (ops escape hatch).
	NoAutoMigrate bool
}

// Defaults returns a Config populated from environment variables, falling back
// to the repo-root .env (for DATABASE_URL) and built-in defaults. Flags are
// layered on top of this in cmd/root.go.
func Defaults() Config {
	c := Config{
		DatabaseURL: envOr("DATABASE_URL", rootEnv("DATABASE_URL")),
		Engine:      Engine(envOr("FIRM_ENGINE", string(EngineClaude))),
		LogLevel:    envOr("FIRM_LOG_LEVEL", "info"),
	}
	return c
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// rootEnv reads a single KEY from the repo-root .env so the CLI "always defaults
// to" DATABASE_URL the same way the web app does, without requiring the value to
// be exported. Searches upward from the cwd. Returns "" if not found; an actual
// environment variable always takes precedence (see Defaults). Intentionally
// tiny: trims surrounding quotes (a DSN has none) and never panics on a missing
// file.
func rootEnv(key string) string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if v, ok := readEnvKey(filepath.Join(dir, ".env"), key); ok {
			return v
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func readEnvKey(path, key string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 || strings.TrimSpace(line[:eq]) != key {
			continue
		}
		v := strings.TrimSpace(line[eq+1:])
		v = strings.Trim(v, `"'`)
		if v == "" {
			return "", false
		}
		return v, true
	}
	return "", false
}
