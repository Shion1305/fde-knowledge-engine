package store

import (
	"database/sql"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// Repo implements domain.Repository over PostgreSQL. All access goes through the
// pooled *sql.DB (Postgres handles concurrent connections natively).
type Repo struct {
	db *sql.DB
}

// NewRepo wraps an open database as a Repository implementation.
func NewRepo(db *DB) *Repo { return &Repo{db: db.SQL} }

// compile-time assertion that Repo satisfies the domain interfaces.
var (
	_ domain.Repository = (*Repo)(nil)
	_ domain.Similarity = (*Repo)(nil)
)
