package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// research_jobs queue repository. Execution is serialized (the codex runner
// mounts a ReadWriteOnce PVC), so requests are enqueued here and the head of the
// queue is dispatched when nothing is running. The web app is the primary
// caller; these methods keep the Go side at parity and are unit-tested.

const researchJobCols = `id, status, free_text, COALESCE(k8s_job_name,''), COALESCE(error,''), created_at, dispatched_at, finished_at, updated_at`

// EnqueueResearchJob appends a request to the queue and returns its id.
func (r *Repo) EnqueueResearchJob(ctx context.Context, freeText string) (string, error) {
	if strings.TrimSpace(freeText) == "" {
		return "", fmt.Errorf("%w: free_text is required", domain.ErrValidation)
	}
	id := domain.NewID()
	ts := now()
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO research_jobs (id, status, free_text, created_at, updated_at)
		VALUES ($1,'queued',$2,$3,$4)`,
		id, freeText, ts, ts)
	if err != nil {
		return "", wrapExec("insert research_jobs", err)
	}
	return id, nil
}

// ClaimNextResearchJob atomically takes the oldest queued job and marks it
// dispatched with the given K8s Job name, returning it. Returns (nil, nil) when
// the queue is empty. FOR UPDATE SKIP LOCKED makes concurrent dispatchers safe:
// each claims a distinct row (or none) without blocking.
func (r *Repo) ClaimNextResearchJob(ctx context.Context, k8sJobName string) (*domain.ResearchJob, error) {
	if strings.TrimSpace(k8sJobName) == "" {
		return nil, fmt.Errorf("%w: k8s_job_name is required", domain.ErrValidation)
	}
	var job *domain.ResearchJob
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var id string
		err := tx.QueryRowContext(ctx, `
			SELECT id FROM research_jobs
			WHERE status = 'queued'
			ORDER BY created_at
			LIMIT 1
			FOR UPDATE SKIP LOCKED`).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // empty queue
		}
		if err != nil {
			return err
		}
		ts := now()
		if _, err := tx.ExecContext(ctx, `
			UPDATE research_jobs
			SET status='dispatched', k8s_job_name=$1, dispatched_at=$2, updated_at=$3
			WHERE id=$4`,
			k8sJobName, ts, ts, id); err != nil {
			return wrapExec("dispatch research_jobs", err)
		}
		job, err = getResearchJobTx(ctx, tx, id)
		return err
	})
	return job, err
}

// FinishResearchJob marks a dispatched job terminal (succeeded or failed). For a
// failure, errMsg is stored. Idempotent: a job already terminal is left as-is.
func (r *Repo) FinishResearchJob(ctx context.Context, id string, status domain.ResearchJobStatus, errMsg string) error {
	if status != domain.ResearchSucceeded && status != domain.ResearchFailed {
		return fmt.Errorf("%w: status must be succeeded or failed", domain.ErrValidation)
	}
	ts := now()
	res, err := r.db.ExecContext(ctx, `
		UPDATE research_jobs
		SET status=$1, error=$2, finished_at=$3, updated_at=$4
		WHERE id=$5 AND status='dispatched'`,
		string(status), nullStr(errMsg), ts, ts, id)
	if err != nil {
		return wrapExec("finish research_jobs", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Either the id is unknown or the job was not dispatched (already
		// terminal / still queued). Treat a missing row as not-found; an
		// already-terminal row is a no-op.
		if _, gErr := r.GetResearchJob(ctx, id); gErr != nil {
			return gErr
		}
	}
	return nil
}

// CancelResearchJob cancels a job that is still queued. Returns ErrValidation if
// it is already dispatched/terminal (a running K8s Job is not stopped here).
func (r *Repo) CancelResearchJob(ctx context.Context, id string) error {
	ts := now()
	res, err := r.db.ExecContext(ctx, `
		UPDATE research_jobs
		SET status='canceled', finished_at=$1, updated_at=$2
		WHERE id=$3 AND status='queued'`,
		ts, ts, id)
	if err != nil {
		return wrapExec("cancel research_jobs", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, gErr := r.GetResearchJob(ctx, id); gErr != nil {
			return gErr // not found
		}
		return fmt.Errorf("%w: job is not queued (already dispatched or finished)", domain.ErrValidation)
	}
	return nil
}

// GetResearchJob loads one job by id.
func (r *Repo) GetResearchJob(ctx context.Context, id string) (*domain.ResearchJob, error) {
	return getResearchJob(ctx, r.db, id)
}

// ListResearchJobs returns recent jobs, newest first, capped at limit (<=0 => 50).
func (r *Repo) ListResearchJobs(ctx context.Context, limit int) ([]domain.ResearchJob, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+researchJobCols+`
		FROM research_jobs
		ORDER BY created_at DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.ResearchJob
	for rows.Next() {
		j, err := scanResearchJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// QueuedResearchCount returns how many jobs are still queued (for UI position).
func (r *Repo) QueuedResearchCount(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM research_jobs WHERE status='queued'`).Scan(&n)
	return n, err
}

func getResearchJob(ctx context.Context, q queryer, id string) (*domain.ResearchJob, error) {
	row := q.QueryRowContext(ctx, `SELECT `+researchJobCols+` FROM research_jobs WHERE id=$1`, id)
	j, err := scanResearchJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return j, err
}

func getResearchJobTx(ctx context.Context, tx *sql.Tx, id string) (*domain.ResearchJob, error) {
	return getResearchJob(ctx, tx, id)
}

func scanResearchJob(row interface{ Scan(...any) error }) (*domain.ResearchJob, error) {
	var (
		j                      domain.ResearchJob
		status                 string
		dispatchedAt, finished sql.NullTime
	)
	if err := row.Scan(&j.ID, &status, &j.FreeText, &j.K8sJobName, &j.Error,
		&j.CreatedAt, &dispatchedAt, &finished, &j.UpdatedAt); err != nil {
		return nil, err
	}
	j.Status = domain.ResearchJobStatus(status)
	if dispatchedAt.Valid {
		j.DispatchedAt = &dispatchedAt.Time
	}
	if finished.Valid {
		j.FinishedAt = &finished.Time
	}
	return &j, nil
}
