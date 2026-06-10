import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // Standalone output bundles a minimal server (+ traced node_modules) so the
  // Docker runtime stage stays small and does not need the full dep tree.
  output: "standalone",
  // better-sqlite3 and pg are native/Node-only modules used exclusively in
  // server components / route handlers. Keep them external so Next does not try
  // to bundle the native addon into the server build.
  serverExternalPackages: ["better-sqlite3", "pg"],
};

export default nextConfig;
