package cmd

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/shion1305/fde-knowledge-engine/internal/research"
	"github.com/shion1305/fde-knowledge-engine/internal/store"
	"github.com/shion1305/fde-knowledge-engine/internal/testsupport"
)

// TestUserConfigUntouched proves the hard constraint (DESIGN.md §1): a live
// research run must not add or modify any MCP-server / settings content in the
// user's config files.
//
//   - ~/.codex/config.toml: byte-identical (codex uses ephemeral CODEX_HOME).
//   - ~/.claude.json: no new/changed mcpServers or top-level settings keys
//     attributable to us. The claude CLI rewrites its own internal cache fields
//     (e.g. cachedGrowthBookFeaturesAt) on every run — those are the CLI's, not
//     ours — so we compare semantically and ignore CLI-managed bookkeeping.
//
// This test launches the real engine; it is skipped unless FIRM_LIVE_TEST=1 and
// the configured engine is available.
func TestUserConfigUntouched(t *testing.T) {
	if os.Getenv("FIRM_LIVE_TEST") != "1" {
		t.Skip("set FIRM_LIVE_TEST=1 to run the live config-safety test")
	}
	ctx := context.Background()
	runner, err := research.Get("claude")
	if err != nil || runner.Available(ctx) != nil {
		t.Skip("claude engine not available")
	}

	home, _ := os.UserHomeDir()
	codexCfg := filepath.Join(home, ".codex", "config.toml")
	claudeCfg := filepath.Join(home, ".claude.json")

	codexBefore := readFileOrNil(t, codexCfg)
	claudeBefore := readJSONOrNil(t, claudeCfg)

	// Build the real binary: under `go test`, os.Executable() is the TEST binary
	// (which has no `serve` subcommand), so the agent's MCP server would never
	// start. Build fde-knowledge-engine into a temp path and point the agent at that.
	self := buildBinary(t)
	dbPath := testsupport.SchemaDSN(t)
	req := research.RunRequest{
		Prompt: `You are connected to an MCP server "fde-knowledge-engine". Call upsert_company once ` +
			`with name="config safety probe", prefecture="東京都", identity_confidence=0.95, ` +
			`industry_group="other". Then stop. No web research, no other tools.`,
		ServerCommand:  self,
		ServerArgs:     []string{"serve", "--agent-mode"},
		ExtraServeArgs: []string{"--database-url", dbPath, "--log-level", "warn"},
	}
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	calledUpsert := false
	runErr := runner.Run(runCtx, req, func(ev research.ResearchEvent) {
		if ev.Kind == research.EventToolCall && ev.Tool == "upsert_company" {
			calledUpsert = true
		}
	})
	// The claude CLI can exit non-zero for benign reasons (e.g. hitting a turn
	// limit) AFTER the tool call has already landed. What matters for this test
	// is that the work happened AND config is untouched — both are observable
	// regardless of exit code. So only fail if the probe row was never written.
	if !calledUpsert || !probeRowWritten(t, ctx, dbPath) {
		t.Fatalf("live probe did not complete (run err: %v)", runErr)
	}

	// codex config must be byte-identical.
	if codexBefore != nil {
		if after := readFileOrNil(t, codexCfg); !reflect.DeepEqual(codexBefore, after) {
			t.Errorf("~/.codex/config.toml was modified by a claude run (must be untouched)")
		}
	}

	// claude.json: no mcpServers/settings change attributable to us.
	if claudeBefore != nil {
		claudeAfter := readJSONOrNil(t, claudeCfg)
		assertNoOurChanges(t, claudeBefore, claudeAfter)
	}
}

// assertNoOurChanges fails if any key WE would write (mcpServers or a
// fde-knowledge-engine entry) appeared or changed. CLI-internal cache fields are ignored.
func assertNoOurChanges(t *testing.T, before, after map[string]any) {
	t.Helper()
	// mcpServers must be structurally identical (we never add our server here).
	if !reflect.DeepEqual(before["mcpServers"], after["mcpServers"]) {
		t.Errorf("~/.claude.json mcpServers changed — our ephemeral wiring leaked into user config")
	}
	// No top-level "fde-knowledge-engine" key anywhere.
	for k := range after {
		if k == "fde-knowledge-engine" {
			t.Errorf("~/.claude.json gained a fde-knowledge-engine key")
		}
	}
	// Projects map (where per-dir MCP config would land) must be unchanged.
	if !reflect.DeepEqual(before["projects"], after["projects"]) {
		t.Errorf("~/.claude.json projects changed — per-project MCP config may have leaked")
	}
}

// buildBinary compiles the fde-knowledge-engine binary into a temp path so the spawned
// agent's `<binary> serve` MCP server is the real CLI, not the go-test binary.
func buildBinary(t *testing.T) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "fde-knowledge-engine")
	cmd := exec.Command("go", "build", "-o", out, "github.com/shion1305/fde-knowledge-engine")
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("build binary: %v", err)
	}
	return out
}

// probeRowWritten reports whether the probe wrote a company row to dbPath.
func probeRowWritten(t *testing.T, ctx context.Context, dbPath string) bool {
	t.Helper()
	db, err := store.Open(ctx, dbPath, store.Options{AutoMigrate: false})
	if err != nil {
		return false
	}
	defer db.Close()
	var n int
	if err := db.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM company`).Scan(&n); err != nil {
		return false
	}
	return n >= 1
}

func readFileOrNil(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

func readJSONOrNil(t *testing.T, path string) map[string]any {
	t.Helper()
	b := readFileOrNil(t, path)
	if b == nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return m
}
