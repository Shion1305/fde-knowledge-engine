import ResearchClient from "./ResearchClient";

export const dynamic = "force-dynamic";

export default function ResearchPage() {
  return (
    <div className="space-y-4">
      <div className="flex items-baseline justify-between">
        <h1 className="text-lg font-semibold">リサーチ実行</h1>
        <span className="text-sm text-neutral-500">
          codex を隔離環境(K8s Job)で実行
        </span>
      </div>
      <ResearchClient />
    </div>
  );
}
