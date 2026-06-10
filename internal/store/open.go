// Package store implements the domain.Repository over PostgreSQL (jackc/pgx via
// the database/sql stdlib adapter). It owns DB connection setup, embedded
// migrations, and the row<->domain mapping. The repository layer is the only
// place the SQL dialect lives (DESIGN.md §11).
package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"net/url"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/shion1305/fde-knowledge-engine/internal/migrations"

	_ "github.com/jackc/pgx/v5/stdlib" // pgx driver registered as "pgx"
)

// Options configures how the database is opened.
type Options struct {
	// AutoMigrate runs `goose up` to the latest version on open. The research
	// agent launches `serve` non-interactively and cannot run goose by hand,
	// so the binary self-migrates by default (DESIGN.md §7 移行戦略).
	AutoMigrate bool
}

// DB wraps the *sql.DB plus the DSN it was opened from. Unlike SQLite, Postgres
// supports concurrent connections, so the pool is not pinned to one connection.
type DB struct {
	SQL *sql.DB
	DSN string
}

// Open connects to the Postgres database at databaseURL (a postgres:// /
// postgresql:// DSN, e.g. with sslnegotiation=direct), then optionally migrates.
// pgx parses sslnegotiation/ALPN natively, so direct-TLS just works.
func Open(ctx context.Context, databaseURL string, opts Options) (*DB, error) {
	if databaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is empty: a Postgres connection string is required")
	}

	sqlDB, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	// A modest pool: the CLI is low-concurrency, but goose + serve + reads can
	// overlap. Cap lifetime so a long-lived process recycles connections.
	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	if err := sqlDB.PingContext(ctx); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	db := &DB{SQL: sqlDB, DSN: databaseURL}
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

// Redacted returns the DSN with any password stripped, safe for logs/output.
func (db *DB) Redacted() string { return RedactDSN(db.DSN) }

// RedactDSN strips the password from a Postgres DSN so it is safe to log/print.
// Falls back to a generic label if the DSN does not parse as a URL.
func RedactDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return "postgres"
	}
	return u.Redacted() // masks the password as xxxxx
}

// provider builds a goose Provider rooted at the embedded Postgres migration
// dir. Global registry is disabled so multiple providers (e.g. in tests) don't
// clash.
func provider(db *sql.DB) (*goose.Provider, error) {
	sub, err := fs.Sub(migrations.FS, migrations.PostgresDir)
	if err != nil {
		return nil, fmt.Errorf("sub migrations fs: %w", err)
	}
	return goose.NewProvider(goose.DialectPostgres, db, sub,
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
