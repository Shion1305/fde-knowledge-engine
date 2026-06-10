# syntax=docker/dockerfile:1

# Multi-stage build for the Next.js web app. better-sqlite3 is a native addon,
# so the build stage needs a C/C++ toolchain (python3, make, g++); the runtime
# stage carries only the standalone server + traced node_modules (which include
# the prebuilt better-sqlite3 binary and pg).

# ---- deps: install production-resolvable deps with the native toolchain ----
FROM node:22-bookworm-slim AS deps
WORKDIR /app
RUN apt-get update && apt-get install -y --no-install-recommends \
      python3 make g++ \
    && rm -rf /var/lib/apt/lists/*
COPY package.json package-lock.json* ./
# Full install (dev deps needed to build); better-sqlite3 compiles here.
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

# Default DB config — override at run time.
#   DB_DRIVER=sqlite (default): mount the DB and set SQLITE_PATH
#   DB_DRIVER=postgres: set DATABASE_URL (supports ...?sslnegotiate=direct)
ENV DB_DRIVER=sqlite
ENV SQLITE_PATH=/data/firm.db

RUN groupadd --system --gid 1001 nodejs \
    && useradd --system --uid 1001 --gid nodejs nextjs

# Standalone output: server.js + minimal node_modules (incl. native addons).
COPY --from=build --chown=nextjs:nodejs /app/.next/standalone ./
COPY --from=build --chown=nextjs:nodejs /app/.next/static ./.next/static
COPY --from=build --chown=nextjs:nodejs /app/public ./public

USER nextjs
EXPOSE 3000

# server.js is emitted by Next standalone output at the app root.
CMD ["node", "server.js"]
