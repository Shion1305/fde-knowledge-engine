import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type { DataSource } from "./datasource";

// getDataSource returns a singleton Postgres DataSource. Postgres is the only
// backend (SQLite support was removed); the connection string comes from
// DATABASE_URL and supports sslnegotiate=direct (see ./postgres buildConfig).
//
// The instance is cached on globalThis to survive Next.js hot-reload in dev and
// to share one pool across requests.
declare global {
  // eslint-disable-next-line no-var
  var __fdeDataSource: DataSource | undefined;
}

export async function getDataSource(): Promise<DataSource> {
  if (globalThis.__fdeDataSource) return globalThis.__fdeDataSource;

  const url = databaseUrl();
  if (!url) {
    throw new Error(
      "DATABASE_URL is not set. Copy .env.example to .env (repo root) and set " +
        "the Postgres connection string, or pass DATABASE_URL in the environment.",
    );
  }

  const { PostgresDataSource } = await import("./postgres");
  const ds = new PostgresDataSource(url);

  globalThis.__fdeDataSource = ds;
  return ds;
}

// databaseUrl resolves DATABASE_URL from the process environment first (set by
// Docker, CI, or the shell), falling back to the repo-root .env. The web app
// runs from web/, so Next's own .env auto-loading only sees web/.env — the
// canonical credential lives in the repo-root .env, which we read here so the
// app "always defaults to this" without duplicating the secret.
function databaseUrl(): string | undefined {
  if (process.env.DATABASE_URL) return process.env.DATABASE_URL;
  const fromFile = readRootEnv("DATABASE_URL");
  if (fromFile) process.env.DATABASE_URL = fromFile; // cache for downstream reads
  return fromFile;
}

// readRootEnv finds the repo-root .env and returns one KEY's value. The web app
// runs from different cwds (web/ in dev, .next/standalone/ in the Docker/build
// runtime), so cwd alone can't locate the root .env. We search upward from both
// the cwd and this module's own location, taking the first .env that defines the
// key. Returns undefined if none is found — the caller then errors clearly.
// Intentionally tiny parser: trims surrounding quotes (a DSN has none) and never
// throws on a missing file.
function readRootEnv(key: string): string | undefined {
  for (const dir of searchRoots()) {
    const value = readKeyFrom(resolve(dir, ".env"), key);
    if (value !== undefined) return value;
  }
  return undefined;
}

// searchRoots yields directories to probe for a .env, nearest-first: each
// ancestor of the cwd, then each ancestor of this module's directory. Walking
// up covers the standalone layout (.next/standalone/server.js several levels
// below the repo root) without hardcoding depth.
function searchRoots(): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  const starts = [process.cwd()];
  try {
    starts.push(dirname(fileURLToPath(import.meta.url)));
  } catch {
    // import.meta.url unavailable (e.g. CJS bundle); cwd-based search still runs.
  }
  for (const start of starts) {
    let dir = start;
    // Walk to the filesystem root; resolve("/", "..") === "/" terminates it.
    for (;;) {
      if (!seen.has(dir)) {
        seen.add(dir);
        out.push(dir);
      }
      const parent = dirname(dir);
      if (parent === dir) break;
      dir = parent;
    }
  }
  return out;
}

function readKeyFrom(path: string, key: string): string | undefined {
  let text: string;
  try {
    text = readFileSync(path, "utf8");
  } catch {
    return undefined;
  }
  for (const line of text.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) continue;
    const eq = trimmed.indexOf("=");
    if (eq === -1) continue;
    if (trimmed.slice(0, eq).trim() !== key) continue;
    let value = trimmed.slice(eq + 1).trim();
    if (
      (value.startsWith('"') && value.endsWith('"')) ||
      (value.startsWith("'") && value.endsWith("'"))
    ) {
      value = value.slice(1, -1);
    }
    return value || undefined;
  }
  return undefined;
}
