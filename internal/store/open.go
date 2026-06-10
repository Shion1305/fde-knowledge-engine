// Package store implements the domain.Repository over SQLite (modernc.org,
// pure-Go, no CGO). It owns DB connection setup, embedded migrations, and the
// row<->domain mapping. Postgres is a future seam: only this package changes.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pressly/goose/v3"
	"github.com/shion1305/fde-knowledge-engine/internal/migrations"

	_ "modernc.org/sqlite" // pure-Go SQLite driver registered as "sqlite"
)

// Options configures how the database is opened.
type Options struct {
	// AutoMigrate runs `goose up` to the latest version on open. The research
	// agent launches `serve` non-interactively and cannot run goose by hand,
	// so the binary self-migrates by default (DESIGN.md §7 移行戦略).
	AutoMigrate bool
}

// DB wraps the *sql.DB plus the path it was opened from. SQLite is a single
// writer: SetMaxOpenConns(1) serializes all access through one connection.
type DB struct {
	SQL  *sql.DB
	Path string
}

// Open opens (creating the parent directory if needed) the SQLite database at
// path with FK enforcement, WAL, and a busy timeout, then optionally migrates.
func Open(ctx context.Context, path string, opts Options) (*DB, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db dir %q: %w", dir, err)
		}
	}

	// modernc.org/sqlite accepts PRAGMAs as _pragma query params. FK must be ON
	// per connection; WAL improves concurrent readers; busy_timeout lets a
	// blocked writer wait instead of failing immediately (DESIGN.md §7).
	dsn := path +
		"?_pragma=foreign_keys(1)" +
		"&_pragma=journal_mode(WAL)" +
		"&_pragma=busy_timeout(5000)"

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	// Single writer process: serialize all access through one connection so the
	// per-connection PRAGMAs always apply and writes never contend in-process.
	sqlDB.SetMaxOpenConns(1)

	if err := sqlDB.PingContext(ctx); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("ping sqlite %q: %w", path, err)
	}

	db := &DB{SQL: sqlDB, Path: path}
	if opts.AutoMigrate {
		if err := MigrateUp(ctx, sqlDB); err != nil {
			sqlDB.Close()
			return nil, fmt.Errorf("auto-migrate: %w", err)
		}
	}
	return db, nil
}

// Close closes the underlying database.
func (db *DB) Close() error { return db.SQL.Close() }

// provider builds a goose Provider rooted at the embedded SQLite migration dir.
// Global registry is disabled so multiple providers (e.g. in tests) don't clash.
func provider(db *sql.DB) (*goose.Provider, error) {
	sub, err := fs.Sub(migrations.FS, migrations.SQLiteDir)
	if err != nil {
		return nil, fmt.Errorf("sub migrations fs: %w", err)
	}
	return goose.NewProvider(goose.DialectSQLite3, db, sub,
		goose.WithDisableGlobalRegistry(true))
}

// MigrateUp applies all pending migrations.
func MigrateUp(ctx context.Context, db *sql.DB) error {
	p, err := provider(db)
	if err != nil {
		return err
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("goose up: %w", err)
	}
	return nil
}

// MigrateDown rolls back the most recently applied migration.
func MigrateDown(ctx context.Context, db *sql.DB) error {
	p, err := provider(db)
	if err != nil {
		return err
	}
	if _, err := p.Down(ctx); err != nil {
		return fmt.Errorf("goose down: %w", err)
	}
	return nil
}

// MigrateStatus returns the current applied DB version.
func MigrateStatus(ctx context.Context, db *sql.DB) (int64, error) {
	p, err := provider(db)
	if err != nil {
		return 0, err
	}
	v, err := p.GetDBVersion(ctx)
	if err != nil {
		return 0, fmt.Errorf("goose version: %w", err)
	}
	return v, nil
}
