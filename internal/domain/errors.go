package domain

import "errors"

// Sentinel errors let the MCP/CLI layers distinguish logical failures (which
// should become res.SetError so the model self-corrects) from system failures.
var (
	// ErrNotFound is returned when a lookup by id/key finds no row.
	ErrNotFound = errors.New("not found")

	// ErrValidation marks a caller-supplied input that violated an invariant
	// the handler checks before touching the DB (e.g. empty source_url, score
	// out of range, cross-company grounding). These map to res.SetError.
	ErrValidation = errors.New("validation failed")

	// ErrImmutable marks an attempt to mutate an append-only row (fact/email)
	// in a forbidden way; the schema trigger is the true backstop.
	ErrImmutable = errors.New("immutable row")

	// ErrCrossCompany marks a reference (grounding/citation/evidence) whose
	// target belongs to a different company than the owning row.
	ErrCrossCompany = errors.New("cross-company reference")
)
