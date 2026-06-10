import Link from "next/link";

// Small presentational primitives shared across pages.

export function Card({
  children,
  className = "",
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <div
      className={`rounded-lg border border-neutral-200 bg-white p-4 dark:border-neutral-800 dark:bg-neutral-900 ${className}`}
    >
      {children}
    </div>
  );
}

export function SectionTitle({ children }: { children: React.ReactNode }) {
  return (
    <h2 className="mb-3 text-sm font-semibold uppercase tracking-wide text-neutral-500">
      {children}
    </h2>
  );
}

export function Badge({
  children,
  tone = "neutral",
}: {
  children: React.ReactNode;
  tone?: "neutral" | "green" | "amber" | "red" | "blue";
}) {
  const tones: Record<string, string> = {
    neutral: "bg-neutral-100 text-neutral-700 dark:bg-neutral-800 dark:text-neutral-300",
    green: "bg-green-100 text-green-800 dark:bg-green-900/40 dark:text-green-300",
    amber: "bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300",
    red: "bg-red-100 text-red-800 dark:bg-red-900/40 dark:text-red-300",
    blue: "bg-blue-100 text-blue-800 dark:bg-blue-900/40 dark:text-blue-300",
  };
  return (
    <span
      className={`inline-flex items-center rounded px-2 py-0.5 text-xs font-medium ${tones[tone]}`}
    >
      {children}
    </span>
  );
}

// ConfidenceBadge colors identity_confidence against the email gate (0.70).
export function ConfidenceBadge({ value }: { value: number }) {
  const tone = value < 0.7 ? "red" : value < 0.85 ? "amber" : "green";
  return <Badge tone={tone}>確信度 {value.toFixed(2)}</Badge>;
}

export function StatusBadge({ status }: { status: string }) {
  const tone =
    status === "email_gated"
      ? "amber"
      : status === "ready"
        ? "green"
        : status === "archived"
          ? "neutral"
          : "blue";
  return <Badge tone={tone}>{status}</Badge>;
}

// PriorityBar renders the 0..100 generated priority as a thin meter.
export function PriorityBar({ value }: { value: number }) {
  const pct = Math.max(0, Math.min(100, value));
  return (
    <div className="flex items-center gap-2">
      <div className="h-1.5 w-24 overflow-hidden rounded-full bg-neutral-200 dark:bg-neutral-700">
        <div
          className="h-full bg-blue-500"
          style={{ width: `${pct}%` }}
        />
      </div>
      <span className="tabular-nums text-xs text-neutral-500">{value}</span>
    </div>
  );
}

// AxisDots renders a 1..5 score as filled/empty dots.
export function AxisDots({ label, value }: { label: string; value: number }) {
  return (
    <div className="flex items-center gap-1.5">
      <span className="w-16 text-xs text-neutral-500">{label}</span>
      <span className="flex gap-0.5">
        {[1, 2, 3, 4, 5].map((i) => (
          <span
            key={i}
            className={`h-2 w-2 rounded-full ${
              i <= value
                ? "bg-blue-500"
                : "bg-neutral-200 dark:bg-neutral-700"
            }`}
          />
        ))}
      </span>
    </div>
  );
}

export function CompanyLink({
  id,
  children,
}: {
  id: string;
  children: React.ReactNode;
}) {
  return (
    <Link
      href={`/companies/${id}`}
      className="font-medium text-blue-600 hover:underline dark:text-blue-400"
    >
      {children}
    </Link>
  );
}

export function Empty({ children }: { children: React.ReactNode }) {
  return (
    <div className="rounded-lg border border-dashed border-neutral-300 p-8 text-center text-sm text-neutral-500 dark:border-neutral-700">
      {children}
    </div>
  );
}
