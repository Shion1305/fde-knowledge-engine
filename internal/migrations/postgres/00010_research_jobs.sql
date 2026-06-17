-- +goose Up
-- +goose StatementBegin
-- Queue of research requests submitted from the web UI. Execution is serialized
-- (the codex runner mounts a ReadWriteOnce PVC, so one runs at a time); this
-- table lets requests be QUEUED instead of rejected. The web app dispatches the
-- head of the queue when nothing is running, recording the K8s Job name, and
-- reconciles the terminal status from the live Job.
--
--   queued      -> waiting; no K8s Job yet
--   dispatched  -> a K8s Job was created (k8s_job_name set); running
--   succeeded   -> the K8s Job completed successfully
--   failed      -> the K8s Job failed (or could not be dispatched); error set
--   canceled    -> canceled by a user while still queued
CREATE TABLE research_jobs (
    id            TEXT PRIMARY KEY,                       -- UUIDv7, minted in Go
    status        TEXT NOT NULL DEFAULT 'queued'
                    CHECK (status IN ('queued','dispatched','succeeded','failed','canceled')),
    free_text     TEXT NOT NULL CHECK (length(trim(free_text)) > 0),
    k8s_job_name  TEXT,                                   -- set when dispatched
    error         TEXT,                                   -- set when failed
    created_at    TIMESTAMPTZ NOT NULL,                   -- enqueue time (FIFO key)
    dispatched_at TIMESTAMPTZ,
    finished_at   TIMESTAMPTZ,
    updated_at    TIMESTAMPTZ NOT NULL
);
-- FIFO dequeue scans queued rows oldest-first.
CREATE INDEX ix_research_jobs_queued ON research_jobs(created_at) WHERE status = 'queued';
-- Reconciliation scans dispatched rows by their K8s Job name.
CREATE INDEX ix_research_jobs_dispatched ON research_jobs(k8s_job_name) WHERE status = 'dispatched';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS research_jobs;
-- +goose StatementEnd
