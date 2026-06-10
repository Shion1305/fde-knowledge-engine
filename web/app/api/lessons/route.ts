import { NextResponse } from "next/server";
import { getDataSource } from "@/lib/db";

export const dynamic = "force-dynamic";

export async function GET() {
  const ds = await getDataSource();
  const [lessons, rollup] = await Promise.all([ds.listLessons(), ds.lessonRollup()]);
  return NextResponse.json({ lessons, rollup });
}
