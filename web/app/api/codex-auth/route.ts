import { NextResponse } from "next/server";
import { listJobs } from "@/lib/k8s/jobs";

export const dynamic = "force-dynamic";

// Last observed successful codex-login, cached in-process so the status survives
// the login Job's TTL garbage-collection (30m). The web Deployment is
// single-replica, so a module-global is a sufficient cache; it resets on Pod
// restart (then status reads "unknown" until the next login or a research run
// proves auth either way). Persisting this to Postgres would make it durable
// across restarts — a deliberate follow-up, not needed for the signal to work.
declare global {
  // eslint-disable-next-line no-var
  var __fdeLastCodexLoginOk: string | undefined;
}

// GET /api/codex-auth — codex authentication status.
//
// The web Pod does not mount the (ReadWriteOnce) CODEX_HOME PVC, so it cannot
// stat auth.json directly without contending with running Jobs. Instead we
// report status from the most recent codex-login Job (a succeeded login means
// auth.json was written), falling back to the cached last-success once the Job
// is GC'd. This is a best-effort signal — the authoritative check is whether a
// research run hits an auth error, which the research Job surfaces in its logs.
export async function GET() {
  try {
    const logins = await listJobs("codex-login");
    const last = logins[0]; // newest first

    if (last?.phase === "succeeded") {
      // Remember the success so status does not revert to "unknown" after GC.
      globalThis.__fdeLastCodexLoginOk =
        last.completedAt ?? last.startedAt ?? new Date().toISOString();
    }

    let status: "authenticated" | "unauthenticated" | "in_progress" | "unknown";
    if (last?.phase === "succeeded") {
      status = "authenticated";
    } else if (last?.phase === "pending" || last?.phase === "running") {
      status = "in_progress";
    } else if (last?.phase === "failed") {
      status = "unauthenticated"; // last login failed
    } else if (globalThis.__fdeLastCodexLoginOk) {
      // No live login Job (GC'd or none this Pod), but we saw one succeed.
      status = "authenticated";
    } else {
      status = "unknown"; // no login observed; may still be authenticated
    }

    return NextResponse.json({
      status,
      lastLogin: last ?? null,
      lastSuccessAt: globalThis.__fdeLastCodexLoginOk ?? null,
    });
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    return NextResponse.json({ error: message }, { status: 500 });
  }
}
