package domain

import "context"

// Similarity is a future seam for richer cross-company matching (vector/graph).
// v1 is a plain SQL implementation in the store package; swapping in an
// embedding-based backend means a new Similarity implementation only.
type Similarity interface {
	// Similar returns companies related to the seed by industry/region/workflow
	// affinity. The SQL implementation is a deterministic filter+rank; future
	// implementations may use embeddings.
	Similar(ctx context.Context, q SimilarQuery) ([]SimilarCompany, error)
}
