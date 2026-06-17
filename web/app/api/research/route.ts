import { NextResponse } from "next/server";
import { getResearchQueue } from "@/lib/db/researchQueue";
import { dispatchQueuedResearch } from "@/lib/research/dispatcher";
import { listResearchItems } from "@/lib/research/view";

export const dynamic = "force-dynamic";

// GET /api/research — advance the queue, then return the unified list.
//
// The web app has no background worker, so every poll opportunistically
// dispatches the head of the queue (a no-op while a research Job is running) and
// reconciles dispatched rows against their live K8s Jobs. The list mixes queued,
// running, and finished requests, newest first, keyed by research_jobs.id.
export async function GET() {
  try {
    // Reconcile BEFORE dispatching: listResearchItems converges any dispatched
    // row whose Job just finished to a terminal status, so the dispatch that
    // follows sees the cluster as free and starts the successor on THIS poll
    // (not the next). A dispatch error must not blank the list, so it is logged
    // and swallowed.
    const jobs = await listResearchItems();
    await dispatchQueuedResearch().catch((err) => {
      console.error("[research] dispatch failed:", err);
    });
    return NextResponse.json({ jobs });
  } catch (err) {
    return errorResponse(err);
  }
}

// POST /api/research — enqueue a research request for { freeText }. Always 202:
// the request is queued and dispatched (FIFO) when the CODEX_HOME PVC is free.
// No 409 — queueing replaces the old "refuse while busy" behavior.
export async function POST(req: Request) {
  let freeText: string;
  try {
    const body = (await req.json()) as { freeText?: string };
    freeText = (body.freeText ?? "").trim();
  } catch {
    return NextResponse.json({ error: "invalid JSON body" }, { status: 400 });
  }
  if (!freeText) {
    return NextResponse.json(
      { error: "freeText is required (e.g. \"株式会社… https://example.co.jp/\")" },
      { status: 400 },
    );
  }
  // Cap the length: freeText becomes a single container arg embedded in the Job
  // spec when dispatched, which must stay well under the K8s/etcd object-size
  // limit. A clear 400 beats an opaque failure later. (8192 also comfortably
  // fits the research_jobs.free_text TEXT column.)
  const MAX_FREETEXT = 8192;
  if (freeText.length > MAX_FREETEXT) {
    return NextResponse.json(
      { error: `freeText too long (max ${MAX_FREETEXT} characters)` },
      { status: 400 },
    );
  }

  try {
    const queue = getResearchQueue();
    const id = await queue.enqueue(freeText);
    // Try to dispatch immediately so a request submitted into an idle cluster
    // starts without waiting for the next poll. Best-effort: if it can't (busy,
    // or a transient error), the row stays queued and a later GET dispatches it.
    await dispatchQueuedResearch().catch((err) => {
      console.error("[research] dispatch-on-enqueue failed:", err);
    });
    return NextResponse.json({ id }, { status: 202 });
  } catch (err) {
    return errorResponse(err);
  }
}

function errorResponse(err: unknown) {
  const message = err instanceof Error ? err.message : String(err);
  return NextResponse.json({ error: message }, { status: 500 });
}
