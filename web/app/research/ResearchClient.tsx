"use client";

import { useCallback, useEffect, useState } from "react";
import { Card, Badge, Empty } from "@/components/ui";

// Client-side research console: start a research Job, watch active/finished Jobs
// (polled), and (re)authenticate codex via the device-code flow. It talks only
// to the /api/research and /api/codex-auth routes — the web Pod creates the
// actual K8s Jobs; this is just the control surface.

// ResearchPhase mirrors lib/research/view.ts: queue-only phases (queued/canceled)
// plus the live K8s phases.
type ResearchPhase =
  | "queued"
  | "pending"
  | "running"
  | "succeeded"
  | "failed"
  | "canceled"
  | "unknown";

// ResearchItem is the unified queue row from GET /api/research, keyed by the
// research_jobs row id.
interface ResearchItem {
  id: string;
  status: "queued" | "dispatched" | "succeeded" | "failed" | "canceled";
  freeText: string;
  phase: ResearchPhase;
  queuePosition: number | null; // 1-based FIFO position when queued
  k8sJobName: string | null;
  error: string | null;
  createdAt: string;
  startedAt: string | null;
  finishedAt: string | null;
}

type AuthStatus =
  | "authenticated"
  | "unauthenticated"
  | "in_progress"
  | "unknown";

const POLL_MS = 3000;

function phaseTone(
  phase: ResearchPhase,
): "green" | "amber" | "red" | "blue" | "neutral" {
  switch (phase) {
    case "succeeded":
      return "green";
    case "running":
    case "pending":
      return "blue";
    case "queued":
      return "amber";
    case "failed":
      return "red";
    default:
      return "neutral";
  }
}

function phaseLabel(phase: ResearchPhase): string {
  switch (phase) {
    case "queued":
      return "待機中";
    case "pending":
      return "起動中";
    case "running":
      return "実行中";
    case "succeeded":
      return "完了";
    case "failed":
      return "失敗";
    case "canceled":
      return "キャンセル";
    default:
      return phase;
  }
}

export default function ResearchClient() {
  return (
    <div className="space-y-6">
      <CodexAuthPanel />
      <ResearchForm />
      <JobList />
    </div>
  );
}

// ---- codex auth (device-code) ----

function CodexAuthPanel() {
  const [status, setStatus] = useState<AuthStatus>("unknown");
  const [lastSuccessAt, setLastSuccessAt] = useState<string | null>(null);
  const [loginJob, setLoginJob] = useState<string | null>(null);
  const [prompt, setPrompt] = useState<{ url: string; code: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const refreshStatus = useCallback(async () => {
    try {
      const res = await fetch("/api/codex-auth", { cache: "no-store" });
      const data = await res.json();
      if (res.ok) {
        setStatus(data.status);
        setLastSuccessAt(data.lastSuccessAt ?? null);
      }
    } catch {
      /* transient; next poll retries */
    }
  }, []);

  useEffect(() => {
    refreshStatus();
    const t = setInterval(refreshStatus, POLL_MS);
    return () => clearInterval(t);
  }, [refreshStatus]);

  // Poll the running login Job for the URL+code and completion.
  useEffect(() => {
    if (!loginJob) return;
    let stop = false;
    const tick = async () => {
      try {
        const res = await fetch(`/api/codex-auth/login/${loginJob}`, {
          cache: "no-store",
        });
        const data = await res.json();
        if (stop) return;
        if (res.ok) {
          if (data.url && data.code) setPrompt({ url: data.url, code: data.code });
          if (data.done) {
            setLoginJob(null);
            setPrompt(null);
            refreshStatus();
            return;
          }
          if (data.failed) {
            setError("認証に失敗しました。もう一度お試しください。");
            setLoginJob(null);
            setPrompt(null);
            return;
          }
        }
      } catch {
        /* transient */
      }
      if (!stop) setTimeout(tick, POLL_MS);
    };
    const id = setTimeout(tick, 500);
    return () => {
      stop = true;
      clearTimeout(id);
    };
  }, [loginJob, refreshStatus]);

  const startLogin = async () => {
    setBusy(true);
    setError(null);
    try {
      const res = await fetch("/api/codex-auth/login", { method: "POST" });
      const data = await res.json();
      if (res.status === 409) {
        setError("別のジョブが実行中です。完了してから認証してください。");
      } else if (res.ok) {
        setLoginJob(data.job);
      } else {
        setError(data.error ?? "認証ジョブの起動に失敗しました。");
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card>
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="text-sm font-semibold">codex 認証</span>
          <AuthBadge status={status} />
        </div>
        <button
          onClick={startLogin}
          disabled={busy || status === "in_progress" || loginJob !== null}
          className="rounded bg-neutral-800 px-3 py-1.5 text-sm font-medium text-white hover:bg-neutral-700 disabled:opacity-50 dark:bg-neutral-200 dark:text-neutral-900 dark:hover:bg-neutral-300"
        >
          {loginJob ? "認証中…" : "認証する / 再認証"}
        </button>
      </div>

      {lastSuccessAt && status === "authenticated" && (
        <p className="mt-2 text-xs text-neutral-500">
          最終認証: {new Date(lastSuccessAt).toLocaleString("ja-JP")}
        </p>
      )}

      {prompt && (
        <div className="mt-3 rounded border border-blue-200 bg-blue-50 p-3 text-sm dark:border-blue-900 dark:bg-blue-950/40">
          <p className="font-medium">ブラウザで認証してください:</p>
          <ol className="mt-1 list-decimal space-y-1 pl-5 text-neutral-700 dark:text-neutral-300">
            <li>
              <a
                href={prompt.url}
                target="_blank"
                rel="noreferrer"
                className="text-blue-600 underline dark:text-blue-400"
              >
                {prompt.url}
              </a>{" "}
              を開く
            </li>
            <li>
              コードを入力:{" "}
              <code className="rounded bg-white px-1.5 py-0.5 font-mono text-base font-semibold tracking-wider dark:bg-neutral-800">
                {prompt.code}
              </code>
            </li>
            <li>承認すると自動で「認証済み」に変わります。</li>
          </ol>
        </div>
      )}

      {error && <p className="mt-2 text-xs text-red-600">{error}</p>}

      {status === "unknown" && !loginJob && (
        <p className="mt-2 text-xs text-neutral-500">
          認証状態は不明です(まだ認証していないか、認証ジョブが GC 済み)。リサーチが認証エラーになる場合は「認証する」を押してください。
        </p>
      )}
    </Card>
  );
}

function AuthBadge({ status }: { status: AuthStatus }) {
  const map: Record<AuthStatus, { tone: "green" | "red" | "blue" | "neutral"; label: string }> = {
    authenticated: { tone: "green", label: "認証済み" },
    unauthenticated: { tone: "red", label: "未認証" },
    in_progress: { tone: "blue", label: "認証中" },
    unknown: { tone: "neutral", label: "不明" },
  };
  const { tone, label } = map[status];
  return <Badge tone={tone}>{label}</Badge>;
}

// ---- research form ----

function ResearchForm() {
  const [freeText, setFreeText] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [message, setMessage] = useState<{ tone: "ok" | "err"; text: string } | null>(
    null,
  );

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const text = freeText.trim();
    if (!text) return;
    setSubmitting(true);
    setMessage(null);
    try {
      const res = await fetch("/api/research", {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ freeText: text }),
      });
      const data = await res.json();
      if (res.ok) {
        // 202 Accepted: queued. It dispatches (FIFO) when the shared storage is
        // free — no more "busy, try later".
        setMessage({ tone: "ok", text: "リサーチをキューに追加しました。" });
        setFreeText("");
        // Nudge the job list to refresh sooner.
        window.dispatchEvent(new CustomEvent("fde:jobs-refresh"));
      } else {
        setMessage({ tone: "err", text: data.error ?? "投入に失敗しました。" });
      }
    } catch (err) {
      setMessage({
        tone: "err",
        text: err instanceof Error ? err.message : String(err),
      });
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Card>
      <span className="text-sm font-semibold">リサーチを投入</span>
      <form onSubmit={submit} className="mt-2 space-y-2">
        <textarea
          value={freeText}
          onChange={(e) => setFreeText(e.target.value)}
          rows={3}
          placeholder={'例: 株式会社サンプル https://example.co.jp/'}
          className="w-full rounded border border-neutral-300 bg-white px-3 py-2 text-sm dark:border-neutral-700 dark:bg-neutral-900"
        />
        <div className="flex items-center gap-3">
          <button
            type="submit"
            disabled={submitting || !freeText.trim()}
            className="rounded bg-blue-600 px-4 py-1.5 text-sm font-medium text-white hover:bg-blue-700 disabled:opacity-50"
          >
            {submitting ? "投入中…" : "キューに追加"}
          </button>
          {message && (
            <span
              className={`text-xs ${message.tone === "ok" ? "text-green-600" : "text-red-600"}`}
            >
              {message.text}
            </span>
          )}
        </div>
      </form>
      <p className="mt-2 text-xs text-neutral-500">
        企業名と公式サイト URL を入れてください。実行は1件ずつ(共有ストレージのため直列)。混雑時はキューで順番待ちになります。
      </p>
    </Card>
  );
}

// ---- job list (polled) ----

function JobList() {
  const [jobs, setJobs] = useState<ResearchItem[] | null>(null);
  const [expanded, setExpanded] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    try {
      const res = await fetch("/api/research", { cache: "no-store" });
      const data = await res.json();
      if (res.ok) setJobs(data.jobs ?? []);
    } catch {
      /* transient */
    }
  }, []);

  useEffect(() => {
    refresh();
    const t = setInterval(refresh, POLL_MS);
    const onNudge = () => refresh();
    window.addEventListener("fde:jobs-refresh", onNudge);
    return () => {
      clearInterval(t);
      window.removeEventListener("fde:jobs-refresh", onNudge);
    };
  }, [refresh]);

  return (
    <div className="space-y-2">
      <div className="flex items-baseline justify-between">
        <span className="text-sm font-semibold">リサーチジョブ</span>
        {jobs && (
          <span className="text-xs text-neutral-500">{jobs.length} 件</span>
        )}
      </div>
      {jobs && jobs.length === 0 ? (
        <Empty>まだリサーチジョブはありません。</Empty>
      ) : (
        <div className="space-y-2">
          {(jobs ?? []).map((job) => (
            <JobRow
              key={job.id}
              job={job}
              expanded={expanded === job.id}
              onToggle={() => setExpanded(expanded === job.id ? null : job.id)}
              onChanged={refresh}
            />
          ))}
        </div>
      )}
    </div>
  );
}

function JobRow({
  job,
  expanded,
  onToggle,
  onChanged,
}: {
  job: ResearchItem;
  expanded: boolean;
  onToggle: () => void;
  onChanged: () => void;
}) {
  const [logs, setLogs] = useState<string>("");
  const [canceling, setCanceling] = useState(false);
  const active = job.phase === "pending" || job.phase === "running";
  const queued = job.status === "queued";
  // Logs only exist once a K8s Job was dispatched.
  const hasLogs = job.k8sJobName !== null;

  // Poll logs while expanded (and keep polling an active job). Skipped for queued
  // rows, which have no Job/Pod yet.
  useEffect(() => {
    if (!expanded || !hasLogs) return;
    let stop = false;
    const tick = async () => {
      try {
        const res = await fetch(`/api/research/${job.id}?tail=200`, {
          cache: "no-store",
        });
        const data = await res.json();
        if (!stop && res.ok) setLogs(data.logs ?? "");
      } catch {
        /* transient */
      }
      if (!stop && active) setTimeout(tick, POLL_MS);
    };
    const id = setTimeout(tick, 200);
    return () => {
      stop = true;
      clearTimeout(id);
    };
  }, [expanded, job.id, active, hasLogs]);

  const cancel = async (e: React.MouseEvent) => {
    e.stopPropagation(); // don't toggle the row open
    setCanceling(true);
    try {
      await fetch(`/api/research/${job.id}`, { method: "DELETE" });
    } catch {
      /* the next poll reflects the real state regardless */
    } finally {
      setCanceling(false);
      onChanged();
    }
  };

  // Header label: the freeText preview reads better than the opaque id; fall back
  // to the Job name for older rows.
  const title = job.freeText || job.k8sJobName || job.id;

  return (
    <Card>
      <button
        onClick={onToggle}
        className="flex w-full items-center justify-between gap-2 text-left"
      >
        <div className="flex min-w-0 items-center gap-2">
          {active && <Spinner />}
          <Badge tone={phaseTone(job.phase)}>{phaseLabel(job.phase)}</Badge>
          {queued && job.queuePosition !== null && (
            <span className="shrink-0 text-xs text-amber-700 dark:text-amber-400">
              {job.queuePosition} 番目
            </span>
          )}
          <span className="truncate text-xs text-neutral-600 dark:text-neutral-400">
            {title}
          </span>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {queued && (
            <button
              onClick={cancel}
              disabled={canceling}
              className="rounded border border-neutral-300 px-2 py-0.5 text-xs text-neutral-600 hover:bg-neutral-100 disabled:opacity-50 dark:border-neutral-700 dark:text-neutral-300 dark:hover:bg-neutral-800"
            >
              {canceling ? "取消中…" : "取消"}
            </button>
          )}
          <span className="text-xs text-neutral-400">
            {job.startedAt
              ? new Date(job.startedAt).toLocaleString("ja-JP")
              : new Date(job.createdAt).toLocaleString("ja-JP")}
          </span>
        </div>
      </button>

      {job.phase === "succeeded" && (
        <p className="mt-2 text-xs text-green-700 dark:text-green-400">
          完了しました。{" "}
          <a href="/" className="underline">
            企業一覧
          </a>{" "}
          /{" "}
          <a href="/opportunities" className="underline">
            機会スコア
          </a>{" "}
          に反映されています。
        </p>
      )}

      {job.phase === "failed" && job.error && (
        <p className="mt-2 text-xs text-red-600 dark:text-red-400">{job.error}</p>
      )}

      {expanded && hasLogs && (
        <pre className="mt-3 max-h-72 overflow-auto rounded bg-neutral-950 p-3 text-[11px] leading-relaxed text-neutral-200">
          {logs || "(ログ取得中…)"}
        </pre>
      )}
      {expanded && !hasLogs && (
        <p className="mt-3 text-xs text-neutral-500">
          まだ実行されていません(順番待ち)。実行が始まるとログが表示されます。
        </p>
      )}
    </Card>
  );
}

function Spinner() {
  return (
    <span className="inline-block h-3 w-3 animate-spin rounded-full border-2 border-blue-500 border-t-transparent" />
  );
}
