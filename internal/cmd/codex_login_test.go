package cmd

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

// collect runs the scanner over the given lines (as one reader) and returns the
// emitted events.
func collectLogin(t *testing.T, lines ...string) []codexLoginEvent {
	t.Helper()
	var mu sync.Mutex
	var out []codexLoginEvent
	s := &loginScanner{emit: func(ev codexLoginEvent) {
		mu.Lock()
		out = append(out, ev)
		mu.Unlock()
	}}
	s.scan(strings.NewReader(strings.Join(lines, "\n")))
	return out
}

func firstPrompt(evs []codexLoginEvent) (codexLoginEvent, bool) {
	for _, ev := range evs {
		if ev.Kind == "prompt" {
			return ev, true
		}
	}
	return codexLoginEvent{}, false
}

// The real codex v0.139 device-auth output: URL and code on separate lines,
// each wrapped in ANSI color codes. The parser must strip the escapes and emit
// a clean prompt. (Captured from a live run.)
func TestCodexLoginRealFormat(t *testing.T) {
	evs := collectLogin(t,
		"Welcome to Codex [v\x1b[90m0.139.0\x1b[0m]",
		"Follow these steps to sign in with ChatGPT using device code authorization:",
		"1. Open this link in your browser and sign in to your account",
		"\x1b[94mhttps://auth.openai.com/codex/device\x1b[0m",
		"2. Enter this one-time code \x1b[90m(expires in 15 minutes)\x1b[0m",
		"\x1b[94mR1LA-BWTYP\x1b[0m",
	)
	p, ok := firstPrompt(evs)
	if !ok {
		t.Fatal("expected a prompt event from the real codex format")
	}
	if p.URL != "https://auth.openai.com/codex/device" {
		t.Errorf("URL = %q, want clean https://auth.openai.com/codex/device (ANSI stripped)", p.URL)
	}
	if p.Code != "R1LA-BWTYP" {
		t.Errorf("code = %q, want R1LA-BWTYP", p.Code)
	}
}

// A noisy banner line before the URL must NOT seed a bogus code: the first
// prompt must carry the real hyphenated code, never "WARNING"/"ERROR"/etc.
func TestCodexLoginNoStaleCode(t *testing.T) {
	evs := collectLogin(t,
		"WARNING: deprecated FLAG used",
		"Open https://chatgpt.com/device to continue",
		"Then enter code: QRST-7788",
	)
	p, ok := firstPrompt(evs)
	if !ok {
		t.Fatal("expected a prompt event")
	}
	if p.Code != "QRST-7788" {
		t.Errorf("first prompt code = %q, want QRST-7788 (no stale token)", p.Code)
	}
	if !strings.Contains(p.URL, "chatgpt.com/device") {
		t.Errorf("prompt URL = %q, want the verification URL", p.URL)
	}
}

// The URL on one stream and the code on another must still pair: a single
// loginScanner is fed by both, sharing state under the mutex.
func TestCodexLoginPairsAcrossReaders(t *testing.T) {
	var mu sync.Mutex
	var out []codexLoginEvent
	s := &loginScanner{emit: func(ev codexLoginEvent) {
		mu.Lock()
		out = append(out, ev)
		mu.Unlock()
	}}
	// Feed sequentially (deterministic) but through the shared scanner, as the
	// two goroutines would. URL first, then code on the "other" stream.
	s.scan(strings.NewReader("Visit https://auth.openai.com/activate"))
	s.scan(strings.NewReader("code WXYZ-1234"))

	p, ok := firstPrompt(out)
	if !ok {
		t.Fatal("expected a prompt once both URL and code are seen")
	}
	if p.Code != "WXYZ-1234" || !strings.Contains(p.URL, "auth.openai.com/activate") {
		t.Errorf("prompt = %+v, want URL auth.openai.com/activate + code WXYZ-1234", p)
	}
}

// Ordinary log words must not be misread as the device code.
func TestCodexLoginCodeRegexRejectsNoise(t *testing.T) {
	for _, noise := range []string{"WARNING", "ERROR", "HTTP", "TLS1234", "15T12"} {
		if codeRe.MatchString(noise) {
			t.Errorf("codeRe matched non-code token %q", noise)
		}
	}
	for _, code := range []string{"ABCD-EFGH", "QRST-7788", "WXYZ-1234"} {
		if !codeRe.MatchString(code) {
			t.Errorf("codeRe failed to match real code %q", code)
		}
	}
}

// A bare "auth" substring in an unrelated URL must not be taken as the
// verification link.
func TestLooksLikeAuthURL(t *testing.T) {
	yes := []string{
		"https://auth.openai.com/activate",
		"https://chatgpt.com/device",
		"https://example.com/device/activate",
	}
	no := []string{
		"https://example.com/troubleshooting-authentication",
		"https://docs.example.com/help",
	}
	for _, u := range yes {
		if !looksLikeAuthURL(u) {
			t.Errorf("looksLikeAuthURL(%q) = false, want true", u)
		}
	}
	for _, u := range no {
		if looksLikeAuthURL(u) {
			t.Errorf("looksLikeAuthURL(%q) = true, want false", u)
		}
	}
}

// Every emitted line must be valid single-line JSON (the web layer parses it as
// JSONL); a duplicate prompt for the same pair must not be re-emitted.
func TestCodexLoginEmitsCleanJSONLAndDedupes(t *testing.T) {
	evs := collectLogin(t,
		"Open https://chatgpt.com/device and enter ABCD-EFGH",
		"Open https://chatgpt.com/device and enter ABCD-EFGH", // restated
	)
	// Re-encode each event and confirm it round-trips (single object per line).
	prompts := 0
	for _, ev := range evs {
		b, err := json.Marshal(ev)
		if err != nil {
			t.Fatalf("event not JSON-encodable: %v", err)
		}
		if strings.Contains(string(b), "\n") {
			t.Errorf("event JSON contains a newline: %s", b)
		}
		if ev.Kind == "prompt" {
			prompts++
		}
	}
	if prompts != 1 {
		t.Errorf("got %d prompt events for a restated pair, want 1 (deduped)", prompts)
	}
}
