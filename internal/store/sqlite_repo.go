package store

import (
	"database/sql"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// Repo implements domain.Repository over SQLite. All access goes through the
// single *sql.DB opened with SetMaxOpenConns(1) (single writer).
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

// b2i converts a bool to the INTEGER 0/1 the schema uses for booleans.
func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// i2b converts an INTEGER 0/1 to bool.
func i2b(i int) bool { return i != 0 }
