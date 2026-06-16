import { NextResponse } from "next/server";
import { getJob, jobLogs } from "@/lib/k8s/jobs";
import { parseCodexLoginLogs } from "@/lib/k8s/codexLogin";

export const dynamic = "force-dynamic";

// GET /api/codex-auth/login/:id — device-code login progress.
//
// Returns the Job phase plus the verification URL + one-time code scraped from
// the runner's logs (once codex has printed them), and whether login finished.
export async function GET(
  _req: Request,
  ctx: { params: Promise<{ id: string }> },
) {
  const { id } = await ctx.params;
  try {
    const job = await getJob(id);
    if (!job) {
      return NextResponse.json({ error: "job not found" }, { status: 404 });
    }
    const logs = await jobLogs(id);
    const state = parseCodexLoginLogs(logs);
    // The Job succeeding is the authoritative "done" signal; the log "success"
    // event corroborates it.
    const done = state.done || job.phase === "succeeded";
    return NextResponse.json({
      job,
      url: state.url ?? null,
      code: state.code ?? null,
      done,
      failed: job.phase === "failed",
    });
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    return NextResponse.json({ error: message }, { status: 500 });
  }
}
