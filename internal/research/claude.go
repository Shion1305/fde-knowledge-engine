package research

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
)

func init() { Register(&ClaudeRunner{}) }

// ClaudeRunner drives the `claude` CLI in headless mode. It wires the MCP server
// via an EPHEMERAL --mcp-config file and isolates from user settings with
// --strict-mcp-config + --setting-sources "" (DESIGN.md §6). ~/.claude.json is
// never read or written.
type ClaudeRunner struct{}

func (*ClaudeRunner) Name() string { return "claude" }

func (*ClaudeRunner) Available(ctx context.Context) error {
	if _, err := exec.LookPath("claude"); err != nil {
		return fmt.Errorf("claude CLI not found on PATH: %w", err)
	}
	return nil
}

func (*ClaudeRunner) Run(ctx context.Context, req RunRequest, onEvent func(ResearchEvent)) error {
	// All engine config lives in a process-local temp dir, removed on return.
	tmp, err := os.MkdirTemp("", "firm-claude-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmp)

	serveArgs := append([]string{}, req.ServerArgs...)
	serveArgs = append(serveArgs, req.ExtraServeArgs...)
	mcpJSON, err := ephemeralMCPConfig(req.ServerCommand, serveArgs)
	if err != nil {
		return err
	}
	cfgPath, err := writeTempFile(tmp, "mcp-config.json", mcpJSON)
	if err != nil {
		return err
	}

	args := []string{
		"-p", req.Prompt,
		"--mcp-config", cfgPath,
		"--strict-mcp-config",   // ignore any other MCP config source
		"--setting-sources", "", // do not load user/project/local settings
		"--output-format", "stream-json",
		"--verbose",
		"--allowedTools", "mcp__fde-knowledge-engine", // permit the MCP server's tools non-interactively
		"--permission-mode", "acceptEdits",
	}

	cmd := exec.CommandContext(ctx, "claude", args...)
	// Inherit env but do NOT point at user config; the ephemeral --mcp-config +
	// --setting-sources "" already isolate it. A clean HOME is unnecessary and
	// would break the CLI's own auth, so we leave the environment intact.
	cmd.Env = os.Environ()
	return runStreaming(cmd, onEvent)
}

// runStreaming runs cmd, parsing its stdout as JSONL into events and forwarding
// stderr as error/text events. It returns the command's exit error if any. The
// command is already bound to a context via exec.CommandContext.
func runStreaming(cmd *exec.Cmd, onEvent func(ResearchEvent)) error {
	// Close stdin explicitly: the engine CLIs wait several seconds for piped
	// stdin when it is an inherited pipe (e.g. under `go test`), which adds
	// latency and nondeterminism. The prompt is passed via flags, so the child
	// needs no stdin.
	if cmd.Stdin == nil {
		cmd.Stdin = bytes.NewReader(nil)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start engine: %w", err)
	}

	done := make(chan struct{}, 2)
	go func() { _ = streamJSONL(stdout, onEvent); done <- struct{}{} }()
	go func() { streamStderr(stderr, onEvent); done <- struct{}{} }()
	<-done
	<-done

	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("engine exited with error: %w", err)
	}
	return nil
}
