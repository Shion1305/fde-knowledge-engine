package research

import (
	"strings"
	"testing"
)

func TestBuildResearchPrompt(t *testing.T) {
	p, err := BuildResearchPrompt(PromptData{FreeText: "ACME Co", Date: "2026-06-03"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"対象: ACME Co",
		"本日は 2026-06-03",
		"{{recipient_name|ご担当者様}}",
		"{{sender_org}}",
		`placeholders = ["sender_org","sender_name","sender_title","recipient_name"]`,
		"(なし)", // empty PitchHints
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	// The literal token braces must survive templating (not be interpreted).
	if strings.Contains(p, "<no value>") {
		t.Error("template produced <no value> — a token leaked into template execution")
	}
}

func TestEphemeralMCPConfig(t *testing.T) {
	b, err := ephemeralMCPConfig("/path/to/fde-knowledge-engine", []string{"serve", "--agent-mode"})
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`"fde-knowledge-engine"`, `"/path/to/fde-knowledge-engine"`, `"serve"`, `"--agent-mode"`, `"mcpServers"`} {
		if !strings.Contains(s, want) {
			t.Errorf("mcp config missing %q in:\n%s", want, s)
		}
	}
}

func TestCodexServerArgs(t *testing.T) {
	args := codexServerArgs("/bin/fa", []string{"serve", "--agent-mode"})
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, `mcp_servers.fde-knowledge-engine.command="/bin/fa"`) {
		t.Errorf("missing command override: %v", args)
	}
	if !strings.Contains(joined, `mcp_servers.fde-knowledge-engine.args=["serve","--agent-mode"]`) {
		t.Errorf("missing args override: %v", args)
	}
	// MCP tool calls must auto-approve so unattended exec runs are non-interactive.
	if !strings.Contains(joined, `mcp_servers.fde-knowledge-engine.default_tools_approval_mode="approve"`) {
		t.Errorf("missing MCP tool approval override: %v", args)
	}
}

func TestCodexSandboxMode(t *testing.T) {
	// Unset → the local-CLI default.
	t.Setenv("FDE_CODEX_SANDBOX_MODE", "")
	if got := codexSandboxMode(); got != defaultCodexSandboxMode {
		t.Errorf("unset: got %q, want %q", got, defaultCodexSandboxMode)
	}
	// The container/runner value must pass through verbatim.
	t.Setenv("FDE_CODEX_SANDBOX_MODE", "danger-full-access")
	if got := codexSandboxMode(); got != "danger-full-access" {
		t.Errorf("override: got %q, want danger-full-access", got)
	}
	// read-only is also valid.
	t.Setenv("FDE_CODEX_SANDBOX_MODE", "read-only")
	if got := codexSandboxMode(); got != "read-only" {
		t.Errorf("read-only: got %q, want read-only", got)
	}
	// An invalid value must fall back to the default, never reach codex.
	t.Setenv("FDE_CODEX_SANDBOX_MODE", "bogus")
	if got := codexSandboxMode(); got != defaultCodexSandboxMode {
		t.Errorf("invalid: got %q, want fallback %q", got, defaultCodexSandboxMode)
	}
}

func TestStreamClassify(t *testing.T) {
	var events []ResearchEvent
	on := func(e ResearchEvent) { events = append(events, e) }

	// Anthropic stream-json style tool_use.
	input := strings.Join([]string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__fde-knowledge-engine__upsert_company"},{"type":"text","text":"working"}]}}`,
		`not json — plain progress line`,
		`{"type":"item.started","item":{"type":"mcp_tool_call","tool":"fde-knowledge-engine__save_facts","status":"in_progress"}}`,
		`{"type":"item.completed","item":{"type":"mcp_tool_call","tool":"fde-knowledge-engine__save_facts","status":"completed"}}`,
		`{"type":"error","error":"boom"}`,
	}, "\n")
	if err := streamJSONL(strings.NewReader(input), on); err != nil {
		t.Fatal(err)
	}

	var tools []string
	var sawText, sawError bool
	for _, e := range events {
		switch e.Kind {
		case EventToolCall:
			tools = append(tools, e.Tool)
		case EventText:
			if e.Text == "working" || strings.Contains(e.Text, "plain progress") {
				sawText = true
			}
		case EventError:
			if e.Text == "boom" {
				sawError = true
			}
		}
	}
	wantTools := map[string]bool{"upsert_company": true, "save_facts": true}
	for _, tool := range tools {
		if !wantTools[tool] {
			t.Errorf("unexpected tool %q (server prefix not stripped?)", tool)
		}
		delete(wantTools, tool)
	}
	if len(wantTools) != 0 {
		t.Errorf("missing tool events: %v", wantTools)
	}
	if !sawText {
		t.Error("expected a text event")
	}
	if !sawError {
		t.Error("expected an error event")
	}
}
