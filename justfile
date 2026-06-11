# justfile — build/run tasks for fde-knowledge-engine.
# `just` docs: https://github.com/casey/just

# Output binary name and the ldflags symbol that receives the baked-in DSN.
binary := "fde-knowledge-engine"
db_url_sym := "github.com/shion1305/fde-knowledge-engine/internal/config.embeddedDatabaseURL"

# DATABASE_URL resolved at recipe-eval time: env var first, else the repo-root
# .env (same key the binary reads at runtime). Used to preload the DSN into the
# binary so a standalone deploy needs no env var and no .env on the host.
database_url := env_var_or_default("DATABASE_URL", `sed -n 's/^DATABASE_URL=//p' .env 2>/dev/null | head -1 | tr -d '"'"'"'"'`)

# Default recipe: list available recipes.
default:
    @just --list

# Build with DATABASE_URL preloaded via ldflags (production default)
build:
    #!/usr/bin/env bash
    set -euo pipefail
    if [ -z "{{database_url}}" ]; then
      echo "error: DATABASE_URL is empty — set it in the environment or repo-root .env" >&2
      exit 1
    fi
    echo "building {{binary}} with DATABASE_URL preloaded (host: $(echo '{{database_url}}' | sed -E 's#^[a-z]+://[^@]*@##; s#[/?].*$##'))"
    go build -ldflags "-X '{{db_url_sym}}={{database_url}}'" -o {{binary}} .

# Build without embedding a DSN; binary reads DATABASE_URL at runtime (dev)
build-bare:
    go build -o {{binary}} .

# Build then run research, e.g. just research "株式会社… https://x.co.jp/"
research *ARGS: build
    ./{{binary}} research {{ARGS}}

# Run the Go test suite (race detector on, matching CI).
test:
    go test -race ./...

# Format + vet, matching CI gates.
check:
    gofmt -l .
    go vet ./...

# Remove the built binary.
clean:
    rm -f {{binary}}
