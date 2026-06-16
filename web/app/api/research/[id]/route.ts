import { NextResponse } from "next/server";
import { getJob, jobLogs } from "@/lib/k8s/jobs";

export const dynamic = "force-dynamic";

// GET /api/research/:id — status + log tail for one research Job.
// :id is the Job name. Returns 404 once the Job is GC'd (ttlSecondsAfterFinished).
export async function GET(
  req: Request,
  ctx: { params: Promise<{ id: string }> },
) {
  const { id } = await ctx.params;
  try {
    const job = await getJob(id);
    if (!job) {
      return NextResponse.json({ error: "job not found" }, { status: 404 });
    }
    const url = new URL(req.url);
    const tailParam = url.searchParams.get("tail");
    // Default to 500 lines; a present-but-invalid value falls back to the
    // default rather than silently returning 1 line. Clamp to a sane maximum.
    let tail = 500;
    if (tailParam !== null) {
      const n = Number(tailParam);
      if (Number.isInteger(n) && n > 0) tail = Math.min(n, 5000);
    }
    const logs = await jobLogs(id, tail);
    return NextResponse.json({ job, logs });
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    return NextResponse.json({ error: message }, { status: 500 });
  }
}
