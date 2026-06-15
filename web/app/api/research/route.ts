import { NextResponse } from "next/server";
import {
  createCodexHomeJob,
  listJobs,
  CodexHomeBusyError,
} from "@/lib/k8s/jobs";
import { jobName } from "@/lib/k8s/names";

export const dynamic = "force-dynamic";

// GET /api/research — list recent research Jobs (newest first).
export async function GET() {
  try {
    const jobs = await listJobs("research");
    return NextResponse.json({ jobs });
  } catch (err) {
    return errorResponse(err);
  }
}

// POST /api/research — launch a research Job for { freeText }.
// Refuses with 409 if another CODEX_HOME Job (research or codex-login) is active,
// because the CODEX_HOME PVC is ReadWriteOnce and must be used one Job at a time.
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
  // spec, which must stay well under the K8s/etcd object-size limit. A clear 400
  // beats an opaque 500 from the API server on an oversized object.
  const MAX_FREETEXT = 8192;
  if (freeText.length > MAX_FREETEXT) {
    return NextResponse.json(
      { error: `freeText too long (max ${MAX_FREETEXT} characters)` },
      { status: 400 },
    );
  }

  try {
    const name = jobName("research");
    const created = await createCodexHomeJob(name, "research", [
      "research",
      freeText,
    ]);
    return NextResponse.json({ job: created }, { status: 202 });
  } catch (err) {
    if (err instanceof CodexHomeBusyError) {
      return NextResponse.json(
        { error: err.message, active: err.active },
        { status: 409 },
      );
    }
    return errorResponse(err);
  }
}

function errorResponse(err: unknown) {
  const message = err instanceof Error ? err.message : String(err);
  return NextResponse.json({ error: message }, { status: 500 });
}
