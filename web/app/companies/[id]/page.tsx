import Link from "next/link";
import { notFound } from "next/navigation";
import { getDataSource } from "@/lib/db";
import {
  Card,
  SectionTitle,
  Badge,
  ConfidenceBadge,
  StatusBadge,
  PriorityBar,
  AxisDots,
  Empty,
} from "@/components/ui";
import { EmailPreview } from "@/components/EmailPreview";

export const dynamic = "force-dynamic";

export default async function CompanyPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  const ds = await getDataSource();
  const detail = await ds.getCompanyDetail(id);
  if (!detail) notFound();

  const { company, facts, analysis, opportunities } = detail;

  return (
    <div className="space-y-6">
      <div>
        <Link href="/" className="text-xs text-neutral-500 hover:underline">
          ← 企業一覧
        </Link>
        <div className="mt-1 flex flex-wrap items-center gap-2">
          <h1 className="text-xl font-semibold">{company.canonical_name}</h1>
          <StatusBadge status={company.status} />
          <ConfidenceBadge value={company.identity_confidence} />
        </div>
        <div className="mt-2 flex flex-wrap gap-1.5 text-xs">
          {company.industry_group && <Badge>{company.industry_group}</Badge>}
          {company.prefecture && <Badge>{company.prefecture}</Badge>}
          {company.corporate_number && (
            <Badge>法人番号 {company.corporate_number}</Badge>
          )}
          {company.website && (
            <a
              href={company.website}
              target="_blank"
              rel="noreferrer"
              className="text-blue-600 hover:underline dark:text-blue-400"
            >
              {company.website}
            </a>
          )}
        </div>
      </div>

      {/* D1: analysis */}
      <section>
        <SectionTitle>D1 企業分析</SectionTitle>
        {analysis ? (
          <Card>
            <div className="mb-2 flex items-center gap-2 text-xs text-neutral-500">
              <span>v{analysis.version}</span>
              {analysis.tech_maturity && (
                <Badge tone="blue">DX成熟度: {analysis.tech_maturity}</Badge>
              )}
            </div>
            <p className="whitespace-pre-wrap text-sm leading-relaxed">
              {analysis.summary}
            </p>
            {analysis.business_model && (
              <p className="mt-2 text-sm text-neutral-500">
                ビジネスモデル: {analysis.business_model}
              </p>
            )}
            <StructuredAnalysis structured={analysis.structured} />
          </Card>
        ) : (
          <Empty>分析はまだありません。</Empty>
        )}
      </section>

      {/* D1: facts */}
      <section>
        <SectionTitle>出典付き fact（{facts.length}）</SectionTitle>
        {facts.length === 0 ? (
          <Empty>fact はまだありません。</Empty>
        ) : (
          <div className="overflow-hidden rounded-lg border border-neutral-200 dark:border-neutral-800">
            <table className="w-full text-sm">
              <tbody className="divide-y divide-neutral-200 dark:divide-neutral-800">
                {facts.map((f) => (
                  <tr key={f.id} className="bg-white dark:bg-neutral-900">
                    <td className="w-32 px-3 py-2 align-top">
                      <Badge>{f.category}</Badge>
                    </td>
                    <td className="px-3 py-2 align-top">{f.claim}</td>
                    <td className="w-20 px-3 py-2 text-right align-top">
                      <a
                        href={f.source_url}
                        target="_blank"
                        rel="noreferrer"
                        className="text-xs text-blue-600 hover:underline dark:text-blue-400"
                      >
                        出典
                      </a>
                      <div className="text-xs text-neutral-400">
                        {f.confidence.toFixed(1)}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {/* D2: workflows + opportunities */}
      <section>
        <SectionTitle>D2 AI改善機会（{opportunities.length}）</SectionTitle>
        {opportunities.length === 0 ? (
          <Empty>機会はまだありません。</Empty>
        ) : (
          <div className="space-y-3">
            {opportunities.map((o) => (
              <Card key={o.id}>
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div>
                    <h3 className="font-medium">{o.title}</h3>
                    <div className="mt-0.5 flex flex-wrap gap-1.5 text-xs text-neutral-500">
                      <Badge>{o.workflow_type}</Badge>
                      <Badge tone="neutral">{o.scope}</Badge>
                      <span>{o.workflow_name}</span>
                    </div>
                  </div>
                  <PriorityBar value={o.priority} />
                </div>
                <p className="mt-2 text-sm text-neutral-600 dark:text-neutral-400">
                  {o.rationale}
                </p>
                <div className="mt-3 grid grid-cols-1 gap-1 sm:grid-cols-3">
                  <AxisDots label="impact" value={o.impact} />
                  <AxisDots label="confidence" value={o.confidence} />
                  <AxisDots label="feasibility" value={o.feasibility} />
                </div>
                {o.solution && (
                  <div className="mt-3 rounded bg-neutral-50 p-3 text-sm dark:bg-neutral-800/50">
                    <div className="font-medium">{o.solution.headline}</div>
                    <p className="mt-1 text-neutral-600 dark:text-neutral-400">
                      {o.solution.detail}
                    </p>
                    <div className="mt-1.5 flex flex-wrap gap-1">
                      {o.solution.est_effort && (
                        <Badge tone="blue">工数 {o.solution.est_effort}</Badge>
                      )}
                      {o.solution.components.map((c) => (
                        <Badge key={c} tone="neutral">
                          {c}
                        </Badge>
                      ))}
                    </div>
                  </div>
                )}
              </Card>
            ))}
          </div>
        )}
      </section>

      {/* D3: outreach email */}
      <section>
        <SectionTitle>D3 営業メール下書き（テンプレート）</SectionTitle>
        <Card>
          <EmailPreview companyId={company.id} />
        </Card>
      </section>
    </div>
  );
}

function asStringList(v: unknown): string[] {
  return Array.isArray(v) ? v.map((x) => String(x)) : [];
}

/**
 * StructuredAnalysis renders the analysis.structured JSONB the research agent
 * saves (it_digital_signals / research_gaps / business_model_assessment, etc.).
 * Known keys get friendly labels; anything else falls back to raw JSON so no
 * saved interpretation is silently dropped.
 */
function StructuredAnalysis({
  structured,
}: {
  structured: Record<string, unknown>;
}) {
  if (!structured || Object.keys(structured).length === 0) return null;

  const itRaw = structured.it_digital_signals;
  const it = itRaw && typeof itRaw === "object" ? (itRaw as Record<string, unknown>) : null;
  const observed = it ? asStringList(it.observed_signals) : [];
  const missing = it ? asStringList(it.missing_signals) : [];
  const interpretation = it && typeof it.interpretation === "string" ? it.interpretation : null;
  const gaps = asStringList(structured.research_gaps);

  const handled = new Set(["it_digital_signals", "research_gaps"]);
  const rest = Object.fromEntries(
    Object.entries(structured).filter(([k]) => !handled.has(k)),
  );

  return (
    <div className="mt-3 space-y-3 border-t border-neutral-200 pt-3 dark:border-neutral-800">
      {it && (
        <div>
          <div className="mb-1 text-xs font-medium text-neutral-500">
            DX信号 (it_digital_signals)
          </div>
          {interpretation && (
            <p className="text-sm text-neutral-600 dark:text-neutral-400">
              {interpretation}
            </p>
          )}
          {observed.length > 0 && (
            <div className="mt-1.5 flex flex-wrap gap-1">
              <span className="text-xs text-neutral-400">観測:</span>
              {observed.map((x) => (
                <Badge key={x} tone="blue">
                  {x}
                </Badge>
              ))}
            </div>
          )}
          {missing.length > 0 && (
            <div className="mt-1 flex flex-wrap gap-1">
              <span className="text-xs text-neutral-400">未観測:</span>
              {missing.map((x) => (
                <Badge key={x} tone="neutral">
                  {x}
                </Badge>
              ))}
            </div>
          )}
        </div>
      )}

      {gaps.length > 0 && (
        <div>
          <div className="mb-1 text-xs font-medium text-neutral-500">
            未確認・追加調査 (research_gaps)
          </div>
          <div className="flex flex-wrap gap-1">
            {gaps.map((x) => (
              <Badge key={x} tone="neutral">
                {x}
              </Badge>
            ))}
          </div>
        </div>
      )}

      {Object.keys(rest).length > 0 && (
        <details className="text-xs text-neutral-500">
          <summary className="cursor-pointer select-none">
            その他の構造化データ
          </summary>
          <pre className="mt-1 overflow-x-auto rounded bg-neutral-50 p-2 text-[11px] leading-snug dark:bg-neutral-800/50">
            {JSON.stringify(rest, null, 2)}
          </pre>
        </details>
      )}
    </div>
  );
}
