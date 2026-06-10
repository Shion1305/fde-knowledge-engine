package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// withTx runs fn inside a transaction, committing on success and rolling back
// on error or panic. A transient serialization/deadlock failure is retried once
// (rare under the CLI's low concurrency, but a clean cover for a lost race).
func (r *Repo) withTx(ctx context.Context, fn func(*sql.Tx) error) error {
	err := r.runTx(ctx, fn)
	if err != nil && isRetryable(err) {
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

// isRetryable reports whether err is a transient Postgres condition worth a
// single retry: serialization_failure (40001) or deadlock_detected (40P01).
func isRetryable(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "40001" || pgErr.Code == "40P01"
	}
	return false
}
