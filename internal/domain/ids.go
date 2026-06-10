package domain

import "github.com/google/uuid"

// NewID mints a UUIDv7 (time-ordered, sortable, migration-safe) as the TEXT
// primary key for every row. IDs are minted in Go — never a DB DEFAULT — so the
// scheme is portable and testable across SQLite/Postgres (DESIGN.md §4 規約).
func NewID() string {
	// uuid.NewV7 only errors if the system RNG fails, which is catastrophic and
	// not recoverable here; panic surfaces it loudly rather than minting a zero ID.
	id, err := uuid.NewV7()
	if err != nil {
		panic("domain: uuidv7 generation failed: " + err.Error())
	}
	return id.String()
}
