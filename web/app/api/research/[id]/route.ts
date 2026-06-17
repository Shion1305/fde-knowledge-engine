import { NextResponse } from "next/server";
import { getResearchQueue } from "@/lib/db/researchQueue";
import { getResearchItem } from "@/lib/research/view";
import { jobLogs } from "@/lib/k8s/jobs";

export const dynamic = "force-dynamic";

// GET /api/research/:id — status + log tail for one research request.
// :id is the research_jobs row id (NOT the K8s Job name). The status is
// reconciled from the live K8s Job inside getResearchItem; logs are read from the
// Job the row was dispatched as. A queued (not-yet-dispatched) request has no
// logs yet. Returns 404 for an unknown id.
export async function GET(
  req: Request,
  ctx: { params: Promise<{ id: string }> },
) {
  const { id } = await ctx.params;
  try {
    const item = await getResearchItem(id);
    if (!item) {
      return NextResponse.json({ error: "job not found" }, { status: 404 });
    }

    let logs = "";
    if (item.k8sJobName) {
      const url = new URL(req.url);
      const tailParam = url.searchParams.get("tail");
      // Default to 500 lines; a present-but-invalid value falls back to the
      // default rather than silently returning 1 line. Clamp to a sane maximum.
      let tail = 500;
      if (tailParam !== null) {
        const n = Number(tailParam);
        if (Number.isInteger(n) && n > 0) tail = Math.min(n, 5000);
      }
      // The Job may already be GC'd (ttlSecondsAfterFinished); jobLogs returns ""
      // when the Pod is gone, so a finished-and-collected job just shows no logs.
      logs = await jobLogs(item.k8sJobName, tail).catch(() => "");
    }
    return NextResponse.json({ job: item, logs });
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    return NextResponse.json({ error: message }, { status: 500 });
  }
}

// DELETE /api/research/:id — cancel a request that is still queued. A dispatched
// or finished request cannot be canceled here (the running K8s Job is not
// stopped); returns 409 in that case, 404 if the id is unknown.
export async function DELETE(
  _req: Request,
  ctx: { params: Promise<{ id: string }> },
) {
  const { id } = await ctx.params;
  try {
    const queue = getResearchQueue();
    const canceled = await queue.cancel(id);
    if (canceled) return NextResponse.json({ ok: true });
    // Not canceled: distinguish unknown id (404) from "not queued" (409).
    const row = await queue.get(id);
    if (!row) {
      return NextResponse.json({ error: "job not found" }, { status: 404 });
    }
    return NextResponse.json(
      { error: "job is not queued (already dispatched or finished)" },
      { status: 409 },
    );
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    return NextResponse.json({ error: message }, { status: 500 });
  }
}
