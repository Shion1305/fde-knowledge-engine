import type { DataSource } from "./datasource";

// getDataSource returns a singleton DataSource selected by environment:
//   DB_DRIVER=sqlite   (default) -> SQLITE_PATH (default ../data/firm.db)
//   DB_DRIVER=postgres           -> DATABASE_URL (supports sslnegotiate=direct)
//
// The instance is cached on globalThis to survive Next.js hot-reload in dev and
// to share one pool/handle across requests.
declare global {
  // eslint-disable-next-line no-var
  var __fdeDataSource: DataSource | undefined;
}

export async function getDataSource(): Promise<DataSource> {
  if (globalThis.__fdeDataSource) return globalThis.__fdeDataSource;

  const driver = (process.env.DB_DRIVER ?? "sqlite").toLowerCase();
  let ds: DataSource;

  if (driver === "postgres" || driver === "pg") {
    const url = process.env.DATABASE_URL;
    if (!url) {
      throw new Error("DB_DRIVER=postgres requires DATABASE_URL");
    }
    const { PostgresDataSource } = await import("./postgres");
    ds = new PostgresDataSource(url);
  } else {
    const path = process.env.SQLITE_PATH ?? defaultSqlitePath();
    const { SqliteDataSource } = await import("./sqlite");
    ds = new SqliteDataSource(path);
  }

  globalThis.__fdeDataSource = ds;
  return ds;
}

// defaultSqlitePath points at the Go-managed DB relative to the web/ dir.
function defaultSqlitePath(): string {
  // web/ lives beside data/; default to ../data/firm.db from the process cwd.
  return process.env.SQLITE_PATH ?? "../data/firm.db";
}
