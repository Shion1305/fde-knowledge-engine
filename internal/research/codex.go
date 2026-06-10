package research

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

// codex research defaults. Research is an external-investigation task, so the
// run MUST be able to reach the internet: we enable the native web_search tool
// AND grant the workspace-write sandbox network access (so the agent can both
// search and fetch/read pages). Without this the agent only knows the URL it
// was handed and cannot actually research the company. Each is overridable via
// env so a run can be tuned without a rebuild.
const (
	defaultCodexModel           = "gpt-5.5"
	defaultCodexReasoningEffort = "high" // research needs deep reasoning
)

// codexResearchConfig resolves the model/reasoning/sandbox overrides, applying
// env overrides on top of the defaults. Returns the `-c key=value` arg pairs.
func codexResearchConfig() []string {
	model := envOr("FDE_CODEX_MODEL", defaultCodexModel)
	effort := envOr("FDE_CODEX_REASONING_EFFORT", defaultCodexReasoningEffort)
	return []string{
		"-c", fmt.Sprintf("model=%s", tomlString(model)),
		"-c", fmt.Sprintf("model_reasoning_effort=%s", tomlString(effort)),
		// Enable the native Responses web_search tool (codex >=0.139).
		"-c", `web_search="live"`,
		// Allow the sandbox's shell to reach the network so the agent can fetch
		// and read the pages it finds (official site, 会社概要, 採用, 登記...).
		"-c", `sandbox_workspace_write.network_access=true`,
	}
}

// envOr returns the env var value if set and non-empty, else fallback.
func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func init() { Register(&CodexRunner{}) }

// CodexRunner drives the `codex` CLI in non-interactive exec mode. It registers
// the MCP server via ephemeral `-c` overrides (which are CLI-only and never
// written back to ~/.codex/config.toml) and runs non-interactively. The real
// CODEX_HOME is kept so auth (auth.json) still works — only the *config* must
// stay untouched, and `-c` overrides do not persist (DESIGN.md §1, §6).
type CodexRunner struct{}

func (*CodexRunner) Name() string { return "codex" }

func (*CodexRunner) Available(ctx context.Context) error {
	if _, err := exec.LookPath("codex"); err != nil {
		return fmt.Errorf("codex CLI not found on PATH: %w", err)
	}
	return nil
}

func (*CodexRunner) Run(ctx context.Context, req RunRequest, onEvent func(ResearchEvent)) error {
	serveArgs := append([]string{}, req.ServerArgs...)
	serveArgs = append(serveArgs, req.ExtraServeArgs...)

	// Global `-c` overrides (must precede the `exec` subcommand):
	//   - register our MCP server (ephemeral, non-persisting)
	//   - approval_policy=never + sandbox so the run is fully non-interactive
	//   - model/reasoning + web_search + sandbox network access for real research
	args := codexServerArgs(req.ServerCommand, serveArgs)
	args = append(args,
		"-c", `approval_policy="never"`,
		"-c", `sandbox_mode="workspace-write"`,
	)
	args = append(args, codexResearchConfig()...)
	args = append(args,
		"exec",
		"--json",
		"--skip-git-repo-check", // run anywhere, not only inside a git repo
		req.Prompt,
	)

	cmd := exec.CommandContext(ctx, "codex", args...)
	// Inherit the environment (incl. real CODEX_HOME for auth). The `-c`
	// overrides above are CLI-only and never written to config.toml, so user
	// config stays untouched.
	cmd.Env = os.Environ()
	return runStreaming(cmd, onEvent)
}
