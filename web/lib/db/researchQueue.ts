import { Pool } from "pg";
import { buildConfig } from "./postgres";
import { resolveDatabaseUrl } from "./env";
import type { ResearchJob, ResearchJobStatus } from "./types";

// ResearchQueue is the write-capable seam for the research_jobs table. It is kept
// separate from the read-only DataSource (which documents that the viz layer
// never mutates the knowledge base): research_jobs is operational queue state,
// not knowledge, and these methods INSERT/UPDATE. The SQL mirrors the Go
// repository in internal/store/repo_research_jobs.go so both callers behave
// identically (FIFO by created_at, FOR UPDATE SKIP LOCKED claim, idempotent
// finish). The web app is the primary dispatcher.
//
// "One at a time" is NOT enforced here — the K8s Lease in lib/k8s/jobs.ts is the
// real mutex (the CODEX_HOME PVC is ReadWriteOnce). This queue only orders
// requests; the dispatcher claims the head and, if the cluster is busy, returns
// the row to 'queued' to retry on the next poll.

// research_jobs columns in a fixed order, matching scanResearchJob below.
const COLS = `id, status, free_text, k8s_job_name, error,
              created_at, dispatched_at, finished_at, updated_at`;

export class ResearchQueue {
  private pool: Pool;

  constructor(connectionString: string) {
    this.pool = new Pool(buildConfig(connectionString));
  }

  private async q<T = Record<string, unknown>>(
    text: string,
    args: unknown[] = [],
  ): Promise<T[]> {
    const res = await this.pool.query(text, args);
    return res.rows as T[];
  }

  // enqueue appends a request to the queue and returns its id. freeText must be
  // non-empty (the caller validates length/format; the CHECK constraint enforces
  // non-empty as a backstop).
  async enqueue(freeText: string): Promise<string> {
    const text = freeText.trim();
    if (!text) throw new Error("free_text is required");
    const id = newID();
    const ts = nowISO();
    await this.q(
      `INSERT INTO research_jobs (id, status, free_text, created_at, updated_at)
       VALUES ($1, 'queued', $2, $3, $4)`,
      [id, text, ts, ts],
    );
    return id;
  }

  // claimNext atomically takes the oldest queued job and marks it dispatched with
  // the given K8s Job name, returning it. Returns null when the queue is empty.
  // FOR UPDATE SKIP LOCKED makes concurrent dispatchers safe — each claims a
  // distinct row (or none) without blocking.
  async claimNext(k8sJobName: string): Promise<ResearchJob | null> {
    if (!k8sJobName.trim()) throw new Error("k8s_job_name is required");
    const client = await this.pool.connect();
    try {
      await client.query("BEGIN");
      const head = await client.query<{ id: string }>(
        `SELECT id FROM research_jobs
         WHERE status = 'queued'
         ORDER BY created_at
         LIMIT 1
         FOR UPDATE SKIP LOCKED`,
      );
      if (head.rowCount === 0) {
        await client.query("ROLLBACK");
        return null; // empty queue
      }
      const id = head.rows[0].id;
      const ts = nowISO();
      await client.query(
        `UPDATE research_jobs
         SET status = 'dispatched', k8s_job_name = $1, dispatched_at = $2, updated_at = $3
         WHERE id = $4`,
        [k8sJobName, ts, ts, id],
      );
      const row = await client.query(
        `SELECT ${COLS} FROM research_jobs WHERE id = $1`,
        [id],
      );
      await client.query("COMMIT");
      return mapResearchJob(row.rows[0]);
    } catch (err) {
      await client.query("ROLLBACK").catch(() => {});
      throw err;
    } finally {
      client.release();
    }
  }

  // requeue returns a dispatched job to the queue. Used when the dispatcher
  // claimed the head but the cluster refused the Job (Lease busy / create error),
  // so the request is retried on the next poll instead of being lost. Clears the
  // K8s Job name and dispatch time. Only affects a row still 'dispatched'.
  async requeue(id: string): Promise<void> {
    const ts = nowISO();
    await this.q(
      `UPDATE research_jobs
       SET status = 'queued', k8s_job_name = NULL, dispatched_at = NULL, updated_at = $1
       WHERE id = $2 AND status = 'dispatched'`,
      [ts, id],
    );
  }

  // finish marks a dispatched job terminal (succeeded or failed); errMsg is
  // stored on failure. Idempotent: a row already terminal is left as-is (the
  // WHERE status='dispatched' guard makes a repeat reconcile a no-op).
  async finish(
    id: string,
    status: "succeeded" | "failed",
    errMsg = "",
  ): Promise<void> {
    const ts = nowISO();
    await this.q(
      `UPDATE research_jobs
       SET status = $1, error = $2, finished_at = $3, updated_at = $4
       WHERE id = $5 AND status = 'dispatched'`,
      [status, errMsg || null, ts, ts, id],
    );
  }

  // cancel cancels a job that is still queued. Returns true if it was canceled,
  // false if it was not queued (already dispatched/terminal) or unknown — a
  // running K8s Job is not stopped here.
  async cancel(id: string): Promise<boolean> {
    const ts = nowISO();
    const res = await this.pool.query(
      `UPDATE research_jobs
       SET status = 'canceled', finished_at = $1, updated_at = $2
       WHERE id = $3 AND status = 'queued'`,
      [ts, ts, id],
    );
    return (res.rowCount ?? 0) > 0;
  }

  async get(id: string): Promise<ResearchJob | null> {
    const rows = await this.q(
      `SELECT ${COLS} FROM research_jobs WHERE id = $1`,
      [id],
    );
    return rows[0] ? mapResearchJob(rows[0]) : null;
  }

  // getByK8sJobName loads the queue row for a dispatched K8s Job, or null. Used to
  // reconcile a live Job's terminal status back onto its row.
  async getByK8sJobName(name: string): Promise<ResearchJob | null> {
    const rows = await this.q(
      `SELECT ${COLS} FROM research_jobs WHERE k8s_job_name = $1`,
      [name],
    );
    return rows[0] ? mapResearchJob(rows[0]) : null;
  }

  // list returns recent jobs, newest first, capped at limit (<=0 => 50).
  async list(limit = 50): Promise<ResearchJob[]> {
    const n = limit > 0 ? limit : 50;
    const rows = await this.q(
      `SELECT ${COLS} FROM research_jobs ORDER BY created_at DESC LIMIT $1`,
      [n],
    );
    return rows.map(mapResearchJob);
  }

  // queuePositions returns the 1-based FIFO position of every queued job, keyed by
  // id (oldest = 1). One round-trip instead of N COUNT(*) queries.
  async queuePositions(): Promise<Map<string, number>> {
    const rows = await this.q<{ id: string; pos: string }>(
      `SELECT id, ROW_NUMBER() OVER (ORDER BY created_at) AS pos
       FROM research_jobs WHERE status = 'queued'`,
    );
    return new Map(rows.map((r) => [r.id, Number(r.pos)]));
  }

  // hasDispatched reports whether any job is currently dispatched. The dispatcher
  // uses this as a fast pre-check, but the K8s Lease remains the authority.
  async hasDispatched(): Promise<boolean> {
    const rows = await this.q<{ one: number }>(
      `SELECT 1 AS one FROM research_jobs WHERE status = 'dispatched' LIMIT 1`,
    );
    return rows.length > 0;
  }

  async close(): Promise<void> {
    await this.pool.end();
  }
}

function mapResearchJob(r: Record<string, unknown>): ResearchJob {
  return {
    id: String(r.id),
    status: String(r.status) as ResearchJobStatus,
    free_text: String(r.free_text),
    k8s_job_name: r.k8s_job_name == null ? null : String(r.k8s_job_name),
    error: r.error == null ? null : String(r.error),
    created_at: isoOf(r.created_at),
    dispatched_at: r.dispatched_at == null ? null : isoOf(r.dispatched_at),
    finished_at: r.finished_at == null ? null : isoOf(r.finished_at),
    updated_at: isoOf(r.updated_at),
  };
}

// isoOf normalizes a pg timestamp (Date, by default) to an ISO string.
function isoOf(v: unknown): string {
  if (v instanceof Date) return v.toISOString();
  return String(v);
}

function nowISO(): string {
  return new Date().toISOString();
}

// newID mints a UUIDv7 (time-ordered) to match the Go side (domain.NewID). Node's
// crypto.randomUUID is v4, so we build v7 by hand: 48-bit big-endian Unix-ms
// timestamp, version nibble 7, variant bits 10, the rest random. FIFO ordering
// keys off created_at (not the id), so v7 is parity/cosmetic — but it keeps ids
// sortable and consistent with rows the Go CLI writes.
function newID(): string {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  const ms = Date.now();
  // 48-bit timestamp, big-endian, into bytes[0..5].
  bytes[0] = (ms / 2 ** 40) & 0xff;
  bytes[1] = (ms / 2 ** 32) & 0xff;
  bytes[2] = (ms / 2 ** 24) & 0xff;
  bytes[3] = (ms / 2 ** 16) & 0xff;
  bytes[4] = (ms / 2 ** 8) & 0xff;
  bytes[5] = ms & 0xff;
  bytes[6] = 0x70 | (bytes[6] & 0x0f); // version 7
  bytes[8] = 0x80 | (bytes[8] & 0x3f); // variant 10
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0"));
  return (
    hex.slice(0, 4).join("") +
    "-" +
    hex.slice(4, 6).join("") +
    "-" +
    hex.slice(6, 8).join("") +
    "-" +
    hex.slice(8, 10).join("") +
    "-" +
    hex.slice(10, 16).join("")
  );
}

// getResearchQueue returns a singleton ResearchQueue, cached on globalThis to
// survive Next.js hot-reload and share one pool across requests (mirrors
// getDataSource in ./index).
declare global {
  // eslint-disable-next-line no-var
  var __fdeResearchQueue: ResearchQueue | undefined;
}

export function getResearchQueue(): ResearchQueue {
  if (globalThis.__fdeResearchQueue) return globalThis.__fdeResearchQueue;
  const url = resolveDatabaseUrl();
  if (!url) {
    throw new Error(
      "DATABASE_URL is not set. Copy .env.example to .env (repo root) and set " +
        "the Postgres connection string, or pass DATABASE_URL in the environment.",
    );
  }
  const queue = new ResearchQueue(url);
  globalThis.__fdeResearchQueue = queue;
  return queue;
}
