import type { DataSource } from "./datasource";
import { resolveDatabaseUrl } from "./env";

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

  const url = resolveDatabaseUrl();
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
