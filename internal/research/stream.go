package research

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
)

// streamStderr forwards stderr lines as events. Engines log diagnostics here;
// we surface them as EventText so the user sees progress, and as EventError when
// the line looks like an error.
func streamStderr(r io.Reader, onEvent func(ResearchEvent)) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		kind := EventText
		if l := strings.ToLower(line); strings.Contains(l, "error") || strings.Contains(l, "panic") {
			kind = EventError
		}
		onEvent(ResearchEvent{Kind: kind, Text: line})
	}
}

// streamJSONL reads JSONL from r and emits normalized ResearchEvents. The two
// engines use different stream schemas, so the parser is intentionally lenient:
// it recognizes a handful of common shapes and falls back to EventRaw for lines
// it cannot classify. A non-JSON line is surfaced as EventText so progress is
// never silently dropped.
func streamJSONL(r io.Reader, onEvent func(ResearchEvent)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024) // tolerate large lines
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "{") {
			onEvent(ResearchEvent{Kind: EventText, Text: line})
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			onEvent(ResearchEvent{Kind: EventRaw, Text: line})
			continue
		}
		for _, ev := range classify(obj) {
			onEvent(ev)
		}
	}
	return sc.Err()
}

// classify extracts events from a parsed JSONL object. It walks known shapes:
//   - Anthropic stream-json: {type:"assistant", message:{content:[{type:"tool_use", name:...}]}}
//   - codex exec --json:     {type:"item.completed", item:{type:"tool_call"|..., ...}} or function_call entries
//   - generic:               {role/type:"...", text/content:"..."}
func classify(obj map[string]any) []ResearchEvent {
	var out []ResearchEvent

	// Anthropic-style: message.content[] with tool_use / text blocks.
	if msg, ok := obj["message"].(map[string]any); ok {
		if content, ok := msg["content"].([]any); ok {
			for _, c := range content {
				cm, ok := c.(map[string]any)
				if !ok {
					continue
				}
				switch cm["type"] {
				case "tool_use":
					if name, _ := cm["name"].(string); name != "" {
						out = append(out, ResearchEvent{Kind: EventToolCall, Tool: stripServerPrefix(name)})
					}
				case "text":
					if txt, _ := cm["text"].(string); strings.TrimSpace(txt) != "" {
						out = append(out, ResearchEvent{Kind: EventText, Text: txt})
					}
				}
			}
		}
	}

	// codex-style direct fields (e.g. exec --json function_call entries).
	if name := firstString(obj, "tool_name", "tool", "name"); name != "" && isToolEvent(obj) {
		out = append(out, ResearchEvent{Kind: EventToolCall, Tool: stripServerPrefix(name)})
	}

	// codex-style nested item. codex emits each item twice (item.started then
	// item.completed); emit the tool event only on completion to avoid dupes,
	// and surface a tool error only when the call actually failed.
	if item, ok := obj["item"].(map[string]any); ok {
		topType, _ := obj["type"].(string)
		isCompleted := strings.Contains(topType, "completed") ||
			strings.Contains(strings.ToLower(firstString(item, "status")), "completed")
		if name := firstString(item, "tool_name", "tool", "name"); name != "" && isToolEvent(item) && isCompleted {
			out = append(out, ResearchEvent{Kind: EventToolCall, Tool: stripServerPrefix(name)})
		}
		if errObj, ok := item["error"].(map[string]any); ok {
			if msg := firstString(errObj, "message"); msg != "" {
				out = append(out, ResearchEvent{Kind: EventError, Text: msg})
			}
		}
		// Only surface item text on completion to avoid duplicate prose.
		if isCompleted {
			if txt := firstString(item, "text"); txt != "" {
				out = append(out, ResearchEvent{Kind: EventText, Text: txt})
			}
		}
	}

	// Top-level error (string form).
	if errMsg := firstString(obj, "error"); errMsg != "" {
		out = append(out, ResearchEvent{Kind: EventError, Text: errMsg})
	}

	if len(out) == 0 {
		// Surface unclassified objects as raw so nothing is lost.
		if t := firstString(obj, "type"); t != "" {
			out = append(out, ResearchEvent{Kind: EventRaw, Text: t})
		}
	}
	return out
}

// isToolEvent heuristically reports whether obj describes a tool/function call.
func isToolEvent(obj map[string]any) bool {
	t, _ := obj["type"].(string)
	t = strings.ToLower(t)
	return strings.Contains(t, "tool") || strings.Contains(t, "function_call") || strings.Contains(t, "mcp")
}

// stripServerPrefix removes a leading "fde-knowledge-engine__"/"mcp__fde-knowledge-engine__"
// style server prefix some engines prepend to MCP tool names.
func stripServerPrefix(name string) string {
	if i := strings.LastIndex(name, "__"); i >= 0 {
		return name[i+2:]
	}
	return name
}

// firstString returns the first non-empty string value among the given keys.
func firstString(obj map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := obj[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}
