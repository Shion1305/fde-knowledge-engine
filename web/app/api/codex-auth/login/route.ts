import { NextResponse } from "next/server";
import { createCodexHomeJob, CodexHomeBusyError } from "@/lib/k8s/jobs";
import { jobName } from "@/lib/k8s/names";

export const dynamic = "force-dynamic";

// POST /api/codex-auth/login — start a device-code login Job.
//
// The Job runs `fde-knowledge-engine codex-login`, which prints a verification
// URL + one-time code (polled via GET /api/codex-auth/login/:id). On approval it
// writes auth.json to the CODEX_HOME PVC. Refuses with 409 if another CODEX_HOME
// Job is active (the PVC is used one Job at a time).
export async function POST() {
  try {
    const name = jobName("codex-login");
    const created = await createCodexHomeJob(name, "codex-login", [
      "codex-login",
    ]);
    return NextResponse.json({ job: created }, { status: 202 });
  } catch (err) {
    if (err instanceof CodexHomeBusyError) {
      return NextResponse.json(
        { error: err.message, active: err.active },
        { status: 409 },
      );
    }
    const message = err instanceof Error ? err.message : String(err);
    return NextResponse.json({ error: message }, { status: 500 });
  }
}
