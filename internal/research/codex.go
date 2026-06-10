package research

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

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
	args := codexServerArgs(req.ServerCommand, serveArgs)
	args = append(args,
		"-c", `approval_policy="never"`,
		"-c", `sandbox_mode="workspace-write"`,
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
