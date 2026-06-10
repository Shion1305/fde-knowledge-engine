import { getDataSource } from "@/lib/db";
import {
  Card,
  ConfidenceBadge,
  StatusBadge,
  CompanyLink,
  Empty,
  Badge,
} from "@/components/ui";

export const dynamic = "force-dynamic";

export default async function Home({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | undefined>>;
}) {
  const sp = await searchParams;
  const ds = await getDataSource();
  const [companies, facets] = await Promise.all([
    ds.listCompanies({
      industryGroup: sp.industry_group,
      prefecture: sp.prefecture,
      status: sp.status,
      q: sp.q,
    }),
    ds.facets(),
  ]);

  return (
    <div className="space-y-4">
      <div className="flex items-baseline justify-between">
        <h1 className="text-lg font-semibold">企業一覧</h1>
        <span className="text-sm text-neutral-500">{companies.length} 社</span>
      </div>

      <form className="flex flex-wrap gap-2" method="get">
        <input
          name="q"
          defaultValue={sp.q ?? ""}
          placeholder="企業名で検索"
          className="rounded border border-neutral-300 bg-white px-3 py-1.5 text-sm dark:border-neutral-700 dark:bg-neutral-900"
        />
        <Select name="industry_group" value={sp.industry_group} options={facets.industryGroups} placeholder="業種グループ" />
        <Select name="prefecture" value={sp.prefecture} options={facets.prefectures} placeholder="地域" />
        <Select name="status" value={sp.status} options={facets.statuses} placeholder="ステータス" />
        <button
          type="submit"
          className="rounded bg-blue-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-blue-700"
        >
          絞り込み
        </button>
        <a
          href="/"
          className="rounded px-3 py-1.5 text-sm text-neutral-500 hover:text-neutral-900 dark:hover:text-neutral-100"
        >
          リセット
        </a>
      </form>

      {companies.length === 0 ? (
        <Empty>
          該当する企業がありません。<br />
          <span className="text-xs">
            CLI で <code>fde-knowledge-engine research &quot;...&quot;</code> を実行するとデータが蓄積されます。
          </span>
        </Empty>
      ) : (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {companies.map((c) => (
            <Card key={c.id}>
              <div className="flex items-start justify-between gap-2">
                <CompanyLink id={c.id}>{c.canonical_name}</CompanyLink>
                <StatusBadge status={c.status} />
              </div>
              <div className="mt-2 flex flex-wrap gap-1.5">
                {c.industry_group && <Badge tone="neutral">{c.industry_group}</Badge>}
                {c.prefecture && <Badge tone="neutral">{c.prefecture}</Badge>}
                <ConfidenceBadge value={c.identity_confidence} />
              </div>
              {c.industry_norm && (
                <p className="mt-2 line-clamp-1 text-xs text-neutral-500">
                  {c.industry_norm}
                </p>
              )}
              <dl className="mt-3 grid grid-cols-2 gap-1 text-xs text-neutral-500">
                {c.employee_count != null && (
                  <div>従業員 {c.employee_count}名</div>
                )}
                {c.founded_year != null && <div>設立 {c.founded_year}</div>}
                {c.representative && (
                  <div className="col-span-2 truncate">代表 {c.representative}</div>
                )}
              </dl>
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
