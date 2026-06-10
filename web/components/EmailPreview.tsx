"use client";

import { useEffect, useState, useCallback } from "react";

interface SenderProfile {
  slug: string;
  sender_org: string;
  sender_name: string;
  sender_title: string;
  is_default: boolean;
}
interface Grounding {
  rank: number;
  pitch_angle: string | null;
  opportunity_title: string;
  workflow_type: string;
}
interface Citation {
  fact_id: string;
  claim: string;
  source_url: string;
}
interface EmailResponse {
  template: { subject: string; body: string };
  rendered: { subject: string; body: string };
  unsubstituted: string[];
  sender: SenderProfile | null;
  grounding: Grounding[];
  citations: Citation[];
  email: {
    version: number;
    status: string;
    cta_type: string | null;
    cta_meeting_min: number | null;
    is_template: boolean;
  };
}

// EmailPreview renders the stored outreach-email TEMPLATE and lets the user pick
// a sender profile + recipient; substitution happens server-side via the render
// engine (read-only). It also shows grounding (ranked opportunities) and fact
// citations so the provenance of the email is visible.
export function EmailPreview({ companyId }: { companyId: string }) {
  const [senders, setSenders] = useState<SenderProfile[]>([]);
  const [sender, setSender] = useState<string>("");
  const [recipient, setRecipient] = useState<string>("");
  const [data, setData] = useState<EmailResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [notFound, setNotFound] = useState(false);

  useEffect(() => {
    fetch("/api/senders")
      .then((r) => r.json())
      .then((d) => {
        setSenders(d.senders ?? []);
        const def = (d.senders ?? []).find((s: SenderProfile) => s.is_default);
        if (def) setSender(def.slug);
      })
      .catch(() => setSenders([]));
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    const params = new URLSearchParams();
    if (sender) params.set("sender", sender);
    if (recipient) params.set("recipient", recipient);
    const res = await fetch(
      `/api/companies/${companyId}/email?${params.toString()}`,
    );
    if (res.status === 404) {
      setNotFound(true);
      setData(null);
    } else {
      setNotFound(false);
      setData(await res.json());
    }
    setLoading(false);
  }, [companyId, sender, recipient]);

  useEffect(() => {
    load();
  }, [load]);

  if (notFound) {
    return (
      <p className="text-sm text-neutral-500">
        この企業の営業メール下書きはまだありません。
      </p>
    );
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end gap-2">
        <label className="text-xs text-neutral-500">
          送信者プロファイル
          <select
            value={sender}
            onChange={(e) => setSender(e.target.value)}
            className="mt-1 block rounded border border-neutral-300 bg-white px-2 py-1 text-sm dark:border-neutral-700 dark:bg-neutral-900"
          >
            <option value="">（デフォルト）</option>
            {senders.map((s) => (
              <option key={s.slug} value={s.slug}>
                {s.slug}{s.is_default ? " ★" : ""}
              </option>
            ))}
          </select>
        </label>
        <label className="text-xs text-neutral-500">
          宛名（空でフォールバック）
          <input
            value={recipient}
            onChange={(e) => setRecipient(e.target.value)}
            placeholder="例: 平松"
            className="mt-1 block rounded border border-neutral-300 bg-white px-2 py-1 text-sm dark:border-neutral-700 dark:bg-neutral-900"
          />
        </label>
      </div>

      {loading && <p className="text-sm text-neutral-400">読み込み中…</p>}

      {data && (
        <>
          {senders.length === 0 && (
            <p className="rounded bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:bg-amber-900/30 dark:text-amber-300">
              送信者プロファイル未設定です。CLI で
              <code> sender-profile set --default </code>
              を実行すると差し込めます。
            </p>
          )}
          {data.unsubstituted.length > 0 && (
            <p className="rounded bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:bg-amber-900/30 dark:text-amber-300">
              未置換トークン: {data.unsubstituted.join(", ")}
            </p>
          )}

          <div className="rounded-lg border border-neutral-200 bg-white dark:border-neutral-800 dark:bg-neutral-900">
            <div className="border-b border-neutral-200 px-4 py-2 text-sm font-medium dark:border-neutral-800">
              件名: {data.rendered.subject}
            </div>
            <pre className="whitespace-pre-wrap px-4 py-3 font-sans text-sm leading-relaxed">
              {data.rendered.body}
            </pre>
            <div className="flex flex-wrap gap-2 border-t border-neutral-200 px-4 py-2 text-xs text-neutral-500 dark:border-neutral-800">
              <span>v{data.email.version}</span>
              <span>{data.email.status}</span>
              {data.email.is_template && <span>template</span>}
              {data.email.cta_type && (
                <span>
                  CTA: {data.email.cta_type}
                  {data.email.cta_meeting_min ? ` (${data.email.cta_meeting_min}分)` : ""}
                </span>
              )}
            </div>
          </div>

          <details className="text-sm">
            <summary className="cursor-pointer text-neutral-500">
              テンプレート原文（トークン未置換）
            </summary>
            <pre className="mt-2 whitespace-pre-wrap rounded bg-neutral-100 px-3 py-2 text-xs dark:bg-neutral-800">
              {data.template.body}
            </pre>
          </details>

          {data.grounding.length > 0 && (
            <div>
              <h4 className="mb-1 text-xs font-semibold uppercase text-neutral-500">
                grounding（売り込む機会・ランク順）
              </h4>
              <ul className="space-y-1 text-sm">
                {data.grounding.map((g) => (
                  <li key={g.rank} className="flex gap-2">
                    <span className="font-mono text-xs text-neutral-400">
                      #{g.rank}
                    </span>
                    <span>
                      {g.opportunity_title}
                      <span className="ml-1 text-xs text-neutral-400">
                        [{g.workflow_type}]
                      </span>
                      {g.pitch_angle && (
                        <span className="block text-xs text-neutral-500">
                          {g.pitch_angle}
                        </span>
                      )}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          )}

          {data.citations.length > 0 && (
            <div>
              <h4 className="mb-1 text-xs font-semibold uppercase text-neutral-500">
                引用した出典付き fact
              </h4>
              <ul className="space-y-1 text-sm">
                {data.citations.map((c) => (
                  <li key={c.fact_id}>
                    {c.claim}{" "}
                    <a
                      href={c.source_url}
                      target="_blank"
                      rel="noreferrer"
                      className="text-xs text-blue-600 hover:underline dark:text-blue-400"
                    >
                      出典
                    </a>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </>
      )}
    </div>
  );
}
