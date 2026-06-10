import { NextResponse } from "next/server";
import { getDataSource } from "@/lib/db";
import { render, type RenderValues } from "@/lib/db/render";

export const dynamic = "force-dynamic";

// GET /api/companies/:id/email?sender=<slug>&recipient=<name>&version=<n>
// Returns the raw template + the rendered (substituted) subject/body, plus
// grounding/citations. Render is read-only — nothing is written.
export async function GET(
  req: Request,
  { params }: { params: Promise<{ id: string }> },
) {
  const { id } = await params;
  const url = new URL(req.url);
  const senderSlug = url.searchParams.get("sender") ?? undefined;
  const recipient = url.searchParams.get("recipient") ?? "";
  const versionParam = url.searchParams.get("version");
  const version = versionParam ? Number(versionParam) : undefined;

  const ds = await getDataSource();
  const detail = await ds.getEmailDetail(id, version);
  if (!detail) {
    return NextResponse.json({ error: "no email for company" }, { status: 404 });
  }

  const company = await ds.getCompanyDetail(id);
  const sender = await ds.getSenderProfile(senderSlug);

  const values: RenderValues = {
    sender_org: sender?.sender_org,
    sender_name: sender?.sender_name,
    sender_title: sender?.sender_title,
    sender_contact: sender?.sender_contact ?? undefined,
    recipient_name: recipient,
    company_name: company?.company.canonical_name,
  };

  const subj = render(detail.email.subject, values);
  const body = render(detail.email.body, values);
  const unsubstituted = Array.from(
    new Set([...subj.unsubstituted, ...body.unsubstituted]),
  );

  return NextResponse.json({
    template: { subject: detail.email.subject, body: detail.email.body },
    rendered: { subject: subj.text, body: body.text },
    unsubstituted,
    sender,
    grounding: detail.grounding,
    citations: detail.citations,
    email: detail.email,
  });
}
