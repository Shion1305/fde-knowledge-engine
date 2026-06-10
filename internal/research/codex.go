package research

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

func init() { Register(&CodexRunner{}) }

// CodexRunner drives the `codex` CLI in non-interactive exec mode. It points
// CODEX_HOME at an EPHEMERAL temp dir and registers the MCP server via `-c`
// overrides, so ~/.codex/config.toml is never read or written (DESIGN.md §6).
type CodexRunner struct{}

func (*CodexRunner) Name() string { return "codex" }

func (*CodexRunner) Available(ctx context.Context) error {
	if _, err := exec.LookPath("codex"); err != nil {
		return fmt.Errorf("codex CLI not found on PATH: %w", err)
	}
	return nil
}

func (*CodexRunner) Run(ctx context.Context, req RunRequest, onEvent func(ResearchEvent)) error {
	tmp, err := os.MkdirTemp("", "firm-codex-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmp)

	serveArgs := append([]string{}, req.ServerArgs...)
	serveArgs = append(serveArgs, req.ExtraServeArgs...)

	args := codexServerArgs(req.ServerCommand, serveArgs)
	args = append(args, "exec", "--json", req.Prompt)

	cmd := exec.CommandContext(ctx, "codex", args...)
	// CODEX_HOME points config resolution at the throwaway dir; the real config
	// is untouched. Everything else is inherited.
	cmd.Env = append(os.Environ(), "CODEX_HOME="+tmp)
	return runStreaming(cmd, onEvent)
}
