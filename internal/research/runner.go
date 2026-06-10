// Package research drives a coding-agent CLI (claude/codex) to perform one
// research task. The agent connects back to this binary's `serve` MCP server.
// User-level config is NEVER mutated: each engine is wired with ephemeral,
// process-local configuration only (DESIGN.md §1, §6). New engines are added by
// dropping in one file that self-registers via init().
package research

import (
	"context"
	"fmt"
	"sort"
)

// EventKind classifies a ResearchEvent.
type EventKind string

const (
	EventToolCall EventKind = "tool_call" // the agent invoked an MCP tool
	EventText     EventKind = "text"      // assistant/system text
	EventError    EventKind = "error"     // an error line from the engine
	EventRaw      EventKind = "raw"       // an unparsed JSONL line
)

// ResearchEvent is a normalized event streamed from an engine's stdout.
type ResearchEvent struct {
	Kind EventKind
	// Tool is the MCP tool name when Kind == EventToolCall.
	Tool string
	// Text is human-readable content (assistant text, error message, raw line).
	Text string
}

// RunRequest is the input to a ResearchRunner.
type RunRequest struct {
	// Prompt is the fully-augmented research prompt.
	Prompt string
	// ServerCommand is the absolute path to this binary (the agent runs
	// "<ServerCommand> serve --agent-mode" as the MCP server).
	ServerCommand string
	// ServerArgs are the args passed to ServerCommand to start the MCP server.
	ServerArgs []string
	// DBPath/LogLevel are propagated to the spawned serve process via flags so
	// the agent writes to the same database the CLI manages.
	ExtraServeArgs []string
}

// ResearchRunner drives one engine. Implementations must not touch user config.
type ResearchRunner interface {
	// Name is the engine identifier (matches --engine).
	Name() string
	// Available reports whether the engine CLI is installed and usable.
	Available(ctx context.Context) error
	// Run executes the research task, streaming normalized events to onEvent.
	Run(ctx context.Context, req RunRequest, onEvent func(ResearchEvent)) error
}

// registry holds engines registered via init().
var registry = map[string]ResearchRunner{}

// Register adds a runner; called from each engine file's init(). It panics on a
// duplicate name (a programmer error).
func Register(r ResearchRunner) {
	if _, dup := registry[r.Name()]; dup {
		panic(fmt.Sprintf("research: duplicate engine %q", r.Name()))
	}
	registry[r.Name()] = r
}

// Get returns the runner for an engine name.
func Get(name string) (ResearchRunner, error) {
	r, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("unknown engine %q (available: %v)", name, Names())
	}
	return r, nil
}

// Names lists registered engine names, sorted.
func Names() []string {
	names := make([]string, 0, len(registry))
	for n := range registry {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
