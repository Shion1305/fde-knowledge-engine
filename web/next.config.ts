import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // Standalone output bundles a minimal server (+ traced node_modules) so the
  // Docker runtime stage stays small and does not need the full dep tree.
  output: "standalone",
  // pg is a Node-only module used exclusively in server components / route
  // handlers. Keep it external so Next does not try to bundle it into the
  // server build.
  serverExternalPackages: ["pg"],
};

export default nextConfig;
