package research

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ephemeralMCPConfig builds the JSON passed to `claude --mcp-config`. It points
// the "fde-knowledge-engine" server at this binary's serve command. The file lives in
// a temp dir, NOT in ~/.claude.json, and is removed after the run. Combined with
// --strict-mcp-config + --setting-sources "" this guarantees the user's claude
// settings are neither read nor written (DESIGN.md §1, §6).
func ephemeralMCPConfig(serverCmd string, args []string) ([]byte, error) {
	type mcpServer struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	cfg := struct {
		MCPServers map[string]mcpServer `json:"mcpServers"`
	}{
		MCPServers: map[string]mcpServer{
			"fde-knowledge-engine": {Command: serverCmd, Args: args},
		},
	}
	return json.MarshalIndent(cfg, "", "  ")
}

// writeTempFile writes content to a uniquely-named file under dir and returns
// its path. dir is expected to be a temp dir owned by the caller.
func writeTempFile(dir, name string, content []byte) (string, error) {
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	return path, nil
}

// codexServerArgs renders the `-c key=value` overrides that register the
// fde-knowledge-engine MCP server for a codex run, WITHOUT editing ~/.codex/config.toml.
// These `-c` overrides are CLI-only and never persisted, so the user's real
// config is untouched. default_tools_approval_mode="approve" auto-approves our
// MCP tool calls so the exec run is fully non-interactive (otherwise codex
// treats an unattended MCP call as "user cancelled").
func codexServerArgs(serverCmd string, args []string) []string {
	return []string{
		"-c", fmt.Sprintf("mcp_servers.fde-knowledge-engine.command=%s", tomlString(serverCmd)),
		"-c", fmt.Sprintf("mcp_servers.fde-knowledge-engine.args=%s", tomlStrArray(args)),
		"-c", `mcp_servers.fde-knowledge-engine.default_tools_approval_mode="approve"`,
	}
}

// tomlString renders a Go string as a TOML basic string (quoted, escaped).
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// tomlStrArray renders a string slice as a TOML inline array, e.g. ["serve","--agent-mode"].
func tomlStrArray(items []string) string {
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = tomlString(it)
	}
	return "[" + strings.Join(parts, ",") + "]"
}
