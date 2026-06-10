import { getDataSource } from "@/lib/db";
import {
  Card,
  Badge,
  PriorityBar,
  AxisDots,
  CompanyLink,
  Empty,
} from "@/components/ui";

export const dynamic = "force-dynamic";

const SCOPES = ["internal_ops", "client_delivered", "product_embedded"];

export default async function OpportunitiesPage({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | undefined>>;
}) {
  const sp = await searchParams;
  const ds = await getDataSource();
  const [opportunities, facets] = await Promise.all([
    ds.listOpportunities({
      industryGroup: sp.industry_group,
      workflowType: sp.workflow_type,
      scope: sp.scope,
    }),
    ds.facets(),
  ]);

  return (
    <div className="space-y-4">
      <div className="flex items-baseline justify-between">
        <h1 className="text-lg font-semibold">機会スコア（priority 順）</h1>
        <span className="text-sm text-neutral-500">{opportunities.length} 件</span>
      </div>

      <form className="flex flex-wrap gap-2" method="get">
        <Select name="industry_group" value={sp.industry_group} options={facets.industryGroups} placeholder="業種グループ" />
        <Select name="workflow_type" value={sp.workflow_type} options={facets.workflowTypes} placeholder="workflow_type" />
        <Select name="scope" value={sp.scope} options={SCOPES} placeholder="scope" />
        <button type="submit" className="rounded bg-blue-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-blue-700">
          絞り込み
        </button>
        <a href="/opportunities" className="rounded px-3 py-1.5 text-sm text-neutral-500 hover:text-neutral-900 dark:hover:text-neutral-100">
          リセット
        </a>
      </form>

      {opportunities.length === 0 ? (
        <Empty>該当する機会がありません。</Empty>
      ) : (
        <div className="space-y-2">
          {opportunities.map((o) => (
            <Card key={o.id}>
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div className="min-w-0">
                  <h3 className="font-medium">{o.title}</h3>
                  <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs text-neutral-500">
                    {o.company_id && o.company_name && (
                      <CompanyLink id={o.company_id}>{o.company_name}</CompanyLink>
                    )}
                    <Badge>{o.workflow_type}</Badge>
                    <Badge tone="neutral">{o.scope}</Badge>
                  </div>
                </div>
                <PriorityBar value={o.priority} />
              </div>
              <div className="mt-2 grid grid-cols-1 gap-1 sm:grid-cols-3">
                <AxisDots label="impact" value={o.impact} />
                <AxisDots label="confidence" value={o.confidence} />
                <AxisDots label="feasibility" value={o.feasibility} />
              </div>
            </Card>
          ))}
        </div>
      )}
    </div>
  );
}

function Select({
  name,
  value,
  options,
  placeholder,
}: {
  name: string;
  value?: string;
  options: string[];
  placeholder: string;
}) {
  return (
    <select
      name={name}
      defaultValue={value ?? ""}
      className="rounded border border-neutral-300 bg-white px-3 py-1.5 text-sm dark:border-neutral-700 dark:bg-neutral-900"
    >
      <option value="">{placeholder}（すべて）</option>
      {options.map((o) => (
        <option key={o} value={o}>
          {o}
        </option>
      ))}
    </select>
  );
}
