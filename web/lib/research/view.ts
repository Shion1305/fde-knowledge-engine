import { getResearchQueue } from "@/lib/db/researchQueue";
import { getJob, type JobPhase, type JobSummary } from "@/lib/k8s/jobs";
import { reconcileDispatched, type LiveJob } from "./dispatcher";
import type { ResearchJob, ResearchJobStatus } from "@/lib/db/types";

// ResearchItem is the unified row the research console renders. It is the
// research_jobs queue row, augmented for dispatched jobs with the live K8s phase
// and start/finish times. One id (the DB row id) keys everything — the UI keys,
// the detail route, and cancel all use it. queuePosition is the 1-based FIFO
// position for a 'queued' item (oldest = 1), null otherwise.
export interface ResearchItem {
  id: string;
  status: ResearchJobStatus;
  freeText: string;
  // Coarse phase for the badge. For queued/canceled it derives from status; for
  // dispatched it reflects the live K8s phase (pending|running); for terminal it
  // is succeeded|failed.
  phase: ResearchPhase;
  queuePosition: number | null; // 1-based, only when status === 'queued'
  k8sJobName: string | null;
  error: string | null;
  createdAt: string;
  startedAt: string | null; // K8s start (dispatched), else null
  finishedAt: string | null;
}

// ResearchPhase is the union the UI badge switches on. "queued"/"canceled" are
// queue-only; the rest mirror JobPhase.
export type ResearchPhase =
  | "queued"
  | "pending"
  | "running"
  | "succeeded"
  | "failed"
  | "canceled"
  | "unknown";

// listResearchItems builds the unified list, newest first. For every dispatched
// row it fetches the live K8s Job and reconciles a terminal phase back onto the
// DB row (succeeded/failed), so a single GET both reports and converges state.
export async function listResearchItems(limit = 50): Promise<ResearchItem[]> {
  const queue = getResearchQueue();
  const [jobs, positions] = await Promise.all([
    queue.list(limit),
    queue.queuePositions(),
  ]);

  // Reconcile each dispatched row against its live Job, in parallel. Each row is
  // isolated in a try-catch: a single flaky K8s read or DB write must NOT reject
  // the whole Promise.all and blank the list — that row just renders un-reconciled
  // (its DB status) and converges on the next poll.
  const items = await Promise.all(
    jobs.map(async (job) => {
      try {
        return await reconcileToItem(job, positions.get(job.id) ?? null);
      } catch (err) {
        console.error(`[research] reconcile of ${job.id} failed:`, err);
        return toItem(job, null, positions.get(job.id) ?? null);
      }
    }),
  );
  return items;
}

// getResearchItem builds one item by DB id, reconciling its live Job if
// dispatched. Returns null if the id is unknown.
export async function getResearchItem(id: string): Promise<ResearchItem | null> {
  const queue = getResearchQueue();
  const row = await queue.get(id);
  if (!row) return null;
  const position =
    row.status === "queued"
      ? (await queue.queuePositions()).get(row.id) ?? null
      : null;
  return reconcileToItem(row, position);
}

// reconcileToItem reconciles one row against its live K8s Job (if dispatched) and
// returns the unified item. Shared by the list and detail paths so they converge
// identically. The returned item reflects any terminal transition immediately, so
// the response never lags the persisted write by a poll.
async function reconcileToItem(
  job: ResearchJob,
  queuePosition: number | null,
): Promise<ResearchItem> {
  let row = job;
  let summary: JobSummary | null = null;
  if (row.status === "dispatched" && row.k8s_job_name) {
    const live = await liveJob(row.k8s_job_name);
    if ("summary" in live) summary = live.summary;
    const transitioned = await reconcileDispatched(row.id, live);
    if (transitioned) {
      const terminal: ResearchJobStatus =
        summary?.phase === "succeeded" ? "succeeded" : "failed";
      row = {
        ...row,
        status: terminal,
        finished_at: summary?.completedAt ?? row.finished_at,
      };
    }
  }
  return toItem(row, summary, queuePosition);
}

// toItem maps a (possibly reconciled) DB row + optional live summary to the wire
// shape.
function toItem(
  row: ResearchJob,
  summary: JobSummary | null,
  queuePosition: number | null,
): ResearchItem {
  return {
    id: row.id,
    status: row.status,
    freeText: row.free_text,
    phase: phaseOf(row.status, summary?.phase),
    queuePosition: row.status === "queued" ? queuePosition : null,
    k8sJobName: row.k8s_job_name,
    error: row.error,
    createdAt: row.created_at,
    startedAt: summary?.startedAt ?? row.dispatched_at,
    finishedAt: row.finished_at,
  };
}

// phaseOf derives the UI phase. Terminal/queue statuses win; a 'dispatched' row
// shows the live K8s phase (pending while the Pod schedules, running once it is),
// falling back to "running" if the live Job can't be read.
function phaseOf(
  status: ResearchJobStatus,
  k8sPhase: JobPhase | undefined,
): ResearchPhase {
  switch (status) {
    case "queued":
      return "queued";
    case "canceled":
      return "canceled";
    case "succeeded":
      return "succeeded";
    case "failed":
      return "failed";
    case "dispatched":
      if (k8sPhase === "pending") return "pending";
      if (k8sPhase === "succeeded") return "succeeded";
      if (k8sPhase === "failed") return "failed";
      return "running"; // running, or live Job unreadable/GC'd mid-flight
  }
}

// liveJob reads a Job and classifies the result for reconcile. getJob returns
// null on a 404 (the Job is GC'd/deleted — definitively gone) and throws on any
// other (transient) error. We map those to the three LiveJob cases so reconcile
// can finalize a gone Job (avoiding the queue wedge) while leaving a row that we
// merely failed to read this once untouched.
async function liveJob(name: string): Promise<LiveJob> {
  try {
    const summary = await getJob(name);
    return summary ? { summary } : { gone: true };
  } catch {
    return { gone: false }; // transient read error — retry next poll
  }
}
