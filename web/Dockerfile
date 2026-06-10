# syntax=docker/dockerfile:1

# Multi-stage build for the Next.js web app. The only datasource is Postgres
# (via pg, a pure-JS client), so no native toolchain is needed. The runtime
# stage carries only the standalone server + traced node_modules.

# ---- deps: install build-resolvable deps ----
FROM node:22-bookworm-slim AS deps
WORKDIR /app
COPY package.json package-lock.json* ./
# Full install (dev deps needed to build).
RUN npm ci

# ---- build: compile the Next.js standalone output ----
FROM node:22-bookworm-slim AS build
WORKDIR /app
COPY --from=deps /app/node_modules ./node_modules
COPY . .
ENV NEXT_TELEMETRY_DISABLED=1
RUN npm run build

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
