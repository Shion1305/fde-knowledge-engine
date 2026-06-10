import { NextResponse } from "next/server";
import { getDataSource } from "@/lib/db";

export const dynamic = "force-dynamic";

export async function GET(req: Request) {
  const url = new URL(req.url);
  const ds = await getDataSource();
  const opportunities = await ds.listOpportunities({
    industryGroup: url.searchParams.get("industry_group") ?? undefined,
    workflowType: url.searchParams.get("workflow_type") ?? undefined,
    scope: url.searchParams.get("scope") ?? undefined,
  });
  return NextResponse.json({ opportunities });
}
