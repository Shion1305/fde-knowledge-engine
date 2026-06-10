package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// withTx runs fn inside a transaction, committing on success and rolling back
// on error or panic. SQLITE_BUSY is retried once: with SetMaxOpenConns(1) and a
// busy_timeout this is rare, but a single retry covers a lost race cleanly
// (DESIGN.md §7 SQLite 並行性).
func (r *Repo) withTx(ctx context.Context, fn func(*sql.Tx) error) error {
	err := r.runTx(ctx, fn)
	if err != nil && isBusy(err) {
		return r.runTx(ctx, fn)
	}
	return err
}

func (r *Repo) runTx(ctx context.Context, fn func(*sql.Tx) error) (err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// isBusy reports whether err is a SQLITE_BUSY/locked condition. modernc.org/
// sqlite surfaces these in the error text; matching on the well-known substrings
// avoids a hard dependency on the driver's internal error type.
func isBusy(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "database is locked") ||
		strings.Contains(s, "sqlite_busy") ||
		strings.Contains(s, "(5)") // SQLITE_BUSY result code
}
