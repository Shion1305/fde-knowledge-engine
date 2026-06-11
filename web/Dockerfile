# syntax=docker/dockerfile:1

# Multi-stage build for the Next.js web app. The only datasource is Postgres
# (via pg, a pure-JS client), so no native toolchain is needed. The runtime
# stage carries only the standalone server + traced node_modules.
#
# Package manager is pnpm (pinned via package.json "packageManager" and
# activated by corepack), so the build is reproducible from pnpm-lock.yaml.

# ---- deps: install build-resolvable deps ----
FROM node:22-bookworm-slim AS deps
WORKDIR /app
# corepack ships with Node 22; `enable` installs the pnpm shim, which then
# self-resolves to the exact version named in package.json "packageManager".
RUN corepack enable
# Copy only the manifest + lockfile + workspace config so this layer is cached
# unless dependencies change.
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
# Full install (dev deps needed to build); --frozen-lockfile fails if the
# lockfile is out of sync, keeping CI builds reproducible.
RUN pnpm install --frozen-lockfile

# ---- build: compile the Next.js standalone output ----
FROM node:22-bookworm-slim AS build
WORKDIR /app
RUN corepack enable
COPY --from=deps /app/node_modules ./node_modules
COPY . .
ENV NEXT_TELEMETRY_DISABLED=1
RUN pnpm run build

# ---- runtime: minimal image running the standalone server ----
FROM node:22-bookworm-slim AS runner
WORKDIR /app
ENV NODE_ENV=production
ENV NEXT_TELEMETRY_DISABLED=1
ENV PORT=3000
ENV HOSTNAME=0.0.0.0

# The web app connects to Postgres via DATABASE_URL — the only datasource.
# Provide it at run time (it carries credentials, so it is NOT baked into the
# image): -e DATABASE_URL="postgresql://user:pass@host:5432/fde?sslnegotiate=direct"

RUN groupadd --system --gid 1001 nodejs \
    && useradd --system --uid 1001 --gid nodejs nextjs

# Standalone output: server.js + minimal traced node_modules.
COPY --from=build --chown=nextjs:nodejs /app/.next/standalone ./
COPY --from=build --chown=nextjs:nodejs /app/.next/static ./.next/static
COPY --from=build --chown=nextjs:nodejs /app/public ./public

USER nextjs
EXPOSE 3000

# server.js is emitted by Next standalone output at the app root.
CMD ["node", "server.js"]
