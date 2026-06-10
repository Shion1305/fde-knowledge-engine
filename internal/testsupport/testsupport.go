// Package testsupport provides shared helpers for tests that need a real
// PostgreSQL database. Each test runs against its own freshly-created schema so
// tests are hermetic and never touch real data.
package testsupport

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// EnvKey is the environment variable holding the base Postgres DSN that tests
// connect to. CI sets it to its service container; locally, point it at a
// throwaway database. When unset, DB-backed tests skip.
const EnvKey = "FIRM_TEST_DATABASE_URL"

var schemaSeq atomic.Int64

// SchemaDSN creates a uniquely-named schema in the test database and returns a
// DSN whose search_path is pinned to that schema. The schema is dropped on test
// cleanup. If EnvKey is unset, the test is skipped (so `go test` runs without a
// database; CI provides one). Pass the returned DSN to store.Open — an
// otherwise-unqualified migrate + all reads/writes land in the isolated schema.
func SchemaDSN(t *testing.T) string {
	t.Helper()
	base := envOrSkip(t)

	schema := fmt.Sprintf("t_%d_%d", time.Now().UnixNano(), schemaSeq.Add(1))

	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("testsupport: open admin conn: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := admin.PingContext(ctx); err != nil {
		admin.Close()
		t.Fatalf("testsupport: ping %s: %v", redact(base), err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+quoteIdent(schema)); err != nil {
		admin.Close()
		t.Fatalf("testsupport: create schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer dropCancel()
		_, _ = admin.ExecContext(dropCtx, "DROP SCHEMA IF EXISTS "+quoteIdent(schema)+" CASCADE")
		admin.Close()
	})

	dsn, err := withSearchPath(base, schema)
	if err != nil {
		t.Fatalf("testsupport: build schema dsn: %v", err)
	}
	return dsn
}

func envOrSkip(t *testing.T) string {
	t.Helper()
	v := strings.TrimSpace(os.Getenv(EnvKey))
	if v == "" {
		t.Skipf("%s not set; skipping DB-backed test", EnvKey)
	}
	return v
}

// withSearchPath sets the connection's search_path to schema via libpq options.
func withSearchPath(dsn, schema string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("options", "-csearch_path="+schema)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func redact(dsn string) string {
	if u, err := url.Parse(dsn); err == nil {
		return u.Redacted()
	}
	return "postgres"
}
