import { NextResponse } from "next/server";
import { getDataSource } from "@/lib/db";

export const dynamic = "force-dynamic";

export async function GET(
  _req: Request,
  { params }: { params: Promise<{ id: string }> },
) {
  const { id } = await params;
  const ds = await getDataSource();
  const detail = await ds.getCompanyDetail(id);
  if (!detail) {
    return NextResponse.json({ error: "company not found" }, { status: 404 });
  }
  return NextResponse.json(detail);
}
