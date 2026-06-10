import { NextResponse } from "next/server";
import { getDataSource } from "@/lib/db";

export const dynamic = "force-dynamic";

export async function GET() {
  const ds = await getDataSource();
  const senders = await ds.listSenderProfiles();
  return NextResponse.json({ senders });
}
