package store

import (
	"errors"
	"testing"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// TestResearchJobQueue walks the queue lifecycle: enqueue (FIFO) -> claim ->
// finish -> list, plus cancel and the empty-queue case.
func TestResearchJobQueue(t *testing.T) {
	r, ctx := newTestRepo(t)

	// Empty queue: claim returns (nil, nil).
	if j, err := r.ClaimNextResearchJob(ctx, "job-x"); err != nil || j != nil {
		t.Fatalf("claim on empty queue = (%v, %v), want (nil, nil)", j, err)
	}

	// Enqueue two; FIFO by created_at.
	id1, err := r.EnqueueResearchJob(ctx, "株式会社A https://a.example")
	if err != nil {
		t.Fatalf("enqueue 1: %v", err)
	}
	id2, err := r.EnqueueResearchJob(ctx, "株式会社B https://b.example")
	if err != nil {
		t.Fatalf("enqueue 2: %v", err)
	}

	if n, err := r.QueuedResearchCount(ctx); err != nil || n != 2 {
		t.Fatalf("queued count = %d (err %v), want 2", n, err)
	}

	// Claim takes the oldest (id1) and marks it dispatched.
	claimed, err := r.ClaimNextResearchJob(ctx, "k8s-research-aaa")
	if err != nil {
		t.Fatalf("claim 1: %v", err)
	}
	if claimed.ID != id1 {
		t.Errorf("claimed %q, want oldest %q", claimed.ID, id1)
	}
	if claimed.Status != domain.ResearchDispatched {
		t.Errorf("status = %q, want dispatched", claimed.Status)
	}
	if claimed.K8sJobName != "k8s-research-aaa" || claimed.DispatchedAt == nil {
		t.Errorf("dispatch not recorded: %+v", claimed)
	}

	// Finish it successfully.
	if err := r.FinishResearchJob(ctx, id1, domain.ResearchSucceeded, ""); err != nil {
		t.Fatalf("finish: %v", err)
	}
	got, err := r.GetResearchJob(ctx, id1)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status != domain.ResearchSucceeded || got.FinishedAt == nil {
		t.Errorf("after finish: %+v, want succeeded+finished", got)
	}

	// id2 still queued; cancel it.
	if err := r.CancelResearchJob(ctx, id2); err != nil {
		t.Fatalf("cancel queued: %v", err)
	}
	got2, _ := r.GetResearchJob(ctx, id2)
	if got2.Status != domain.ResearchCanceled {
		t.Errorf("id2 status = %q, want canceled", got2.Status)
	}

	// Cancel of an already-dispatched job is rejected.
	if err := r.CancelResearchJob(ctx, id1); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("cancel dispatched err = %v, want ErrValidation", err)
	}

	// Now the queue is drained.
	if j, err := r.ClaimNextResearchJob(ctx, "job-y"); err != nil || j != nil {
		t.Fatalf("claim on drained queue = (%v, %v), want (nil, nil)", j, err)
	}

	// List returns both, newest first.
	list, err := r.ListResearchJobs(ctx, 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list len = %d, want 2", len(list))
	}
	if list[0].ID != id2 || list[1].ID != id1 {
		t.Errorf("list order = [%s,%s], want newest-first [%s,%s]", list[0].ID, list[1].ID, id2, id1)
	}

	// Get of unknown id is ErrNotFound.
	if _, err := r.GetResearchJob(ctx, "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("get unknown err = %v, want ErrNotFound", err)
	}

	// Enqueue validation.
	if _, err := r.EnqueueResearchJob(ctx, "   "); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("enqueue blank err = %v, want ErrValidation", err)
	}
}
