import { getResearchQueue } from "@/lib/db/researchQueue";
import {
  createCodexHomeJob,
  CodexHomeBusyError,
  type JobSummary,
} from "@/lib/k8s/jobs";
import { jobName } from "@/lib/k8s/names";

// dispatchQueuedResearch advances the research queue by at most one step: if no
// research job is currently dispatched, it claims the FIFO head and launches a
// K8s Job for it. Called opportunistically on every GET /api/research (the web
// app has no background worker), so it must be cheap and idempotent — repeated
// calls while a job runs are no-ops.
//
// Serialization is NOT owned here. The CODEX_HOME PVC is ReadWriteOnce, and the
// atomic K8s Lease in createCodexHomeJob is the real mutex (it also serializes
// against codex-login Jobs, which this queue knows nothing about). The DB queue
// only ORDERS requests. So the contract is:
//   - claim the head, mint a Job name, try to create the Job;
//   - busy (Lease held, e.g. by a codex-login)  -> requeue, retry next poll;
//   - other create error                        -> mark the row failed;
//   - success                                   -> row stays 'dispatched'.
//
// Returns the JobSummary-ish result of what it did, for logging/telemetry; the
// caller does not depend on it.
export interface DispatchResult {
  dispatched: boolean; // a new Job was created this call
  jobName?: string;
  jobId?: string; // research_jobs.id
  reason?: "busy" | "empty" | "already-running" | "error";
  error?: string;
}

export async function dispatchQueuedResearch(): Promise<DispatchResult> {
  const queue = getResearchQueue();

  // Fast path: if our queue already has a dispatched job, the cluster is busy
  // with it — nothing to do. (The K8s Lease is the true guard; this avoids
  // minting a Job name and racing the Lease on every poll.)
  if (await queue.hasDispatched()) {
    return { dispatched: false, reason: "already-running" };
  }

  // Claim the head with a fresh Job name. This marks the row 'dispatched'
  // up-front so a concurrent dispatcher (another request) can't claim the same
  // row (FOR UPDATE SKIP LOCKED), and hasDispatched() short-circuits it.
  const name = jobName("research");
  const job = await queue.claimNext(name);
  if (!job) return { dispatched: false, reason: "empty" };

  try {
    await createCodexHomeJob(name, "research", ["research", job.free_text]);
    return { dispatched: true, jobName: name, jobId: job.id };
  } catch (err) {
    if (err instanceof CodexHomeBusyError) {
      // The cluster is busy with a DIFFERENT CODEX_HOME Job (e.g. codex-login,
      // or a research Job the DB doesn't know about). Return the row to the
      // queue and try again on the next poll — the request is not lost. If the
      // requeue itself fails, log it: the row stays 'dispatched' and would block
      // the queue until reconcile finalizes it, so this must be diagnosable.
      await queue.requeue(job.id).catch((reqErr) => {
        console.error(`[research] requeue of ${job.id} failed:`, reqErr);
      });
      return { dispatched: false, jobName: name, jobId: job.id, reason: "busy" };
    }
    // The Job could not be created at all (bad config, API error). Surface it on
    // the row rather than silently requeueing into an infinite retry loop.
    const message = err instanceof Error ? err.message : String(err);
    await queue
      .finish(job.id, "failed", `dispatch failed: ${message}`)
      .catch((finErr) => {
        console.error(`[research] marking ${job.id} failed failed:`, finErr);
      });
    return {
      dispatched: false,
      jobName: name,
      jobId: job.id,
      reason: "error",
      error: message,
    };
  }
}

// LiveJob is the reconcile input. It distinguishes three cases that a single
// "JobSummary | null" cannot:
//   { summary }      -> the Job exists; reconcile from its phase.
//   { gone: true }   -> the Job 404s (GC'd after ttlSecondsAfterFinished, or
//                       deleted). It is definitively over — finalize the row so
//                       the queue can advance (see the wedge note below).
//   { gone: false }  -> we could not read the Job right now (transient K8s
//                       error). Leave the row dispatched and retry next poll.
export type LiveJob =
  | { summary: JobSummary }
  | { gone: true }
  | { gone: false };

// reconcileDispatched reconciles one dispatched job's terminal state from its
// live K8s Job, writing 'succeeded'/'failed' back onto the row. Returns true if
// it transitioned the row to terminal.
//
// The wedge this guards against: dispatchQueuedResearch only advances when no row
// is 'dispatched' (hasDispatched keys off the DB). So a row stuck in 'dispatched'
// blocks ALL future dispatch. A Job is GC'd 30 min after finishing
// (ttlSecondsAfterFinished); if no GET reconciled its terminal phase in that
// window, the Job 404s and we can no longer learn success vs failure. We must
// still finalize the row (as 'failed', with an explanatory error) — otherwise the
// queue wedges permanently. A genuinely-failed run is also surfaced as 'failed',
// so this is the safe, correct terminal state. The cluster Lease (tied to the
// Job) is already released, so the cluster itself is free.
export async function reconcileDispatched(
  jobId: string,
  live: LiveJob,
): Promise<boolean> {
  const queue = getResearchQueue();
  if ("summary" in live) {
    const { phase } = live.summary;
    if (phase === "succeeded") {
      await queue.finish(jobId, "succeeded");
      return true;
    }
    if (phase === "failed") {
      await queue.finish(jobId, "failed", "the research Job failed");
      return true;
    }
    return false; // pending/running/unknown — still in flight.
  }
  if (live.gone) {
    // The Job is gone and we never saw its outcome. Finalize so the queue
    // advances; we cannot recover whether it succeeded.
    await queue.finish(
      jobId,
      "failed",
      "the research Job is no longer present (it finished and was garbage-collected before its result was recorded, or was deleted)",
    );
    return true;
  }
  return false; // transient read failure — leave dispatched, retry next poll.
}
