import { NextResponse } from "next/server";
import { getDataSource } from "@/lib/db";

export const dynamic = "force-dynamic";

export async function GET(req: Request) {
  const url = new URL(req.url);
  const ds = await getDataSource();
  const companies = await ds.listCompanies({
    industryGroup: url.searchParams.get("industry_group") ?? undefined,
    prefecture: url.searchParams.get("prefecture") ?? undefined,
    status: url.searchParams.get("status") ?? undefined,
    q: url.searchParams.get("q") ?? undefined,
  });
  return NextResponse.json({ companies });
}
