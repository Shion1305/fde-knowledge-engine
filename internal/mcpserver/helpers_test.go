package mcpserver

import (
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// resultJSON extracts the structured output from a CallToolResult as a generic
// map. The SDK populates StructuredContent from the typed Out value; when it is
// already a map (in-memory transport) we use it directly, otherwise we round-trip
// through JSON.
func resultJSON(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	if res.StructuredContent != nil {
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatalf("marshal structured content: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("unmarshal structured content: %v", err)
		}
		return m
	}
	// Fallback: parse the first text content as JSON.
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			var m map[string]any
			if json.Unmarshal([]byte(tc.Text), &m) == nil {
				return m
			}
		}
	}
	t.Fatalf("no structured content in result: %+v", res)
	return nil
}

func structField(t *testing.T, res *mcp.CallToolResult, key string) string {
	t.Helper()
	m := resultJSON(t, res)
	v, _ := m[key].(string)
	return v
}

func structFieldSlice(t *testing.T, res *mcp.CallToolResult, key string) []string {
	t.Helper()
	m := resultJSON(t, res)
	raw, _ := m[key].([]any)
	out := make([]string, len(raw))
	for i, x := range raw {
		out[i], _ = x.(string)
	}
	return out
}

func structFieldMapSlice(t *testing.T, res *mcp.CallToolResult, key string) map[string][]string {
	t.Helper()
	m := resultJSON(t, res)
	raw, _ := m[key].(map[string]any)
	out := map[string][]string{}
	for k, v := range raw {
		arr, _ := v.([]any)
		for _, x := range arr {
			if s, ok := x.(string); ok {
				out[k] = append(out[k], s)
			}
		}
	}
	return out
}
