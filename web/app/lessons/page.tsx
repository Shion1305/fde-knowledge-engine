import { getDataSource } from "@/lib/db";
import { Card, SectionTitle, Badge, Empty } from "@/components/ui";

export const dynamic = "force-dynamic";

function polarityTone(p: string): "green" | "red" | "neutral" {
  return p === "what_landed" ? "green" : p === "what_failed" ? "red" : "neutral";
}

export default async function LessonsPage() {
  const ds = await getDataSource();
  const [lessons, rollup] = await Promise.all([
    ds.listLessons(),
    ds.lessonRollup(),
  ]);

  const wildcard = (v: string | null) => v ?? "*";

  return (
    <div className="space-y-6">
      <h1 className="text-lg font-semibold">学習ダッシュボード</h1>

      <p className="rounded-lg border border-neutral-200 bg-neutral-50 px-4 py-3 text-sm text-neutral-600 dark:border-neutral-800 dark:bg-neutral-900 dark:text-neutral-400">
        実際の商談結果（interaction）を <code>log-interaction</code> で記録し、
        <code>roll-up-lessons</code> で集計すると、ここに企業横断の学習が蓄積されます
        （支持 n≥3 で一般化）。蓄積前は空です。
      </p>

      <section>
        <SectionTitle>一般化された lessons（{lessons.length}）</SectionTitle>
        {lessons.length === 0 ? (
          <Empty>まだ lessons はありません。</Empty>
        ) : (
          <div className="space-y-2">
            {lessons.map((l, i) => (
              <Card key={i}>
                <div className="flex items-start justify-between gap-2">
                  <p className="text-sm">{l.lesson}</p>
                  <Badge tone={polarityTone(l.polarity)}>{l.polarity}</Badge>
                </div>
                <div className="mt-1.5 flex flex-wrap gap-1.5 text-xs text-neutral-500">
                  <Badge tone="neutral">業種 {wildcard(l.scope_industry)}</Badge>
                  <Badge tone="neutral">地域 {wildcard(l.scope_region)}</Badge>
                  <Badge tone="neutral">
                    WF {wildcard(l.scope_workflow_type)}
                  </Badge>
                  <span>支持 {l.support_count}</span>
                </div>
              </Card>
            ))}
          </div>
        )}
      </section>

      <section>
        <SectionTitle>
          rollup（lead-pitch 別 landed / failed・n≥3）
        </SectionTitle>
        {rollup.length === 0 ? (
          <Empty>集計対象の interaction がまだありません。</Empty>
        ) : (
          <div className="overflow-hidden rounded-lg border border-neutral-200 dark:border-neutral-800">
            <table className="w-full text-sm">
              <thead className="bg-neutral-50 text-left text-xs uppercase text-neutral-500 dark:bg-neutral-900">
                <tr>
                  <th className="px-3 py-2">業種</th>
                  <th className="px-3 py-2">地域</th>
                  <th className="px-3 py-2">workflow_type</th>
                  <th className="px-3 py-2 text-right">landed</th>
                  <th className="px-3 py-2 text-right">failed</th>
                  <th className="px-3 py-2 text-right">n</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-neutral-200 dark:divide-neutral-800">
                {rollup.map((r, i) => (
                  <tr key={i} className="bg-white dark:bg-neutral-900">
                    <td className="px-3 py-2">{wildcard(r.industry)}</td>
                    <td className="px-3 py-2">{wildcard(r.region)}</td>
                    <td className="px-3 py-2">{wildcard(r.workflow_type)}</td>
                    <td className="px-3 py-2 text-right text-green-600">
                      {r.landed}
                    </td>
                    <td className="px-3 py-2 text-right text-red-600">
                      {r.failed}
                    </td>
                    <td className="px-3 py-2 text-right tabular-nums">{r.n}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}
