package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/spf13/cobra"
)

// newCodexLoginCmd authenticates codex via the ChatGPT device-code flow and
// persists the resulting auth.json under CODEX_HOME. It exists so the
// authentication can be driven from a headless environment (a K8s Job launched
// by the web app): codex prints a verification URL + one-time code, the user
// approves it in a browser on their own machine, and codex then writes
// auth.json to CODEX_HOME — which in the cluster is a shared PVC the research
// Jobs also mount.
//
// We surface the URL/code as structured JSONL on stdout so the web layer can
// scrape them from the Job's logs without parsing human prose. Every raw codex
// line (from both its stdout and stderr) is ALSO re-emitted as a {"kind":"raw"}
// JSONL event on this command's stdout, so nothing is lost if the formats drift
// (the device-auth flow is beta and its exact wording is not contractual).
func newCodexLoginCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "codex-login",
		Short: "Authenticate codex via the ChatGPT device-code flow (headless)",
		Long: "codex-login runs `codex login --device-auth` and emits the verification\n" +
			"URL and one-time code as JSONL on stdout so a headless caller (e.g. a web\n" +
			"app driving a K8s Job) can show them to the user. On approval, codex writes\n" +
			"auth.json under CODEX_HOME. Set CODEX_HOME to a persistent path so the\n" +
			"credentials survive the Job and are shared with research runs.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runCodexLogin(cmd.Context(), cmd.OutOrStdout())
		},
	}
	return c
}

// codexLoginEvent is one structured line emitted on stdout. Kind is one of:
//
//	"prompt"   — verification URL + user code the user must enter in a browser
//	"status"   — informational progress (e.g. "waiting for approval")
//	"success"  — login completed; auth.json written under CODEX_HOME
//	"raw"      — an unclassified codex output line (kept so nothing is lost)
type codexLoginEvent struct {
	Kind string `json:"kind"`
	URL  string `json:"url,omitempty"`
	Code string `json:"code,omitempty"`
	Text string `json:"text,omitempty"`
}

// runCodexLogin launches `codex login --device-auth`, scrapes the verification
// URL + code from its combined output, and reports progress as JSONL on out.
// It returns the command's exit error (non-nil if codex failed or was denied).
func runCodexLogin(ctx context.Context, out io.Writer) error {
	if _, err := exec.LookPath("codex"); err != nil {
		return fmt.Errorf("codex CLI not found on PATH: %w", err)
	}

	// A single scanner owns all output coordination. Both the stdout and stderr
	// readers feed it; it serializes JSONL writes (json.Encoder is not safe for
	// concurrent use) and shares URL/code pairing state across both fds (codex
	// may print the URL on one stream and the code on the other).
	enc := json.NewEncoder(out)
	s := &loginScanner{
		emit: func(ev codexLoginEvent) {
			// A failed encode must not abort the login; the flow can still
			// complete and write auth.json. Best-effort surfacing only.
			_ = enc.Encode(ev)
		},
	}

	cmd := exec.CommandContext(ctx, "codex", "login", "--device-auth")
	// Inherit the environment so CODEX_HOME points at the persistent volume.
	cmd.Env = os.Environ()
	// The device-code flow needs no interactive stdin: the user approves in a
	// browser, and codex polls for completion. Close stdin so codex does not
	// block waiting for terminal input.
	cmd.Stdin = strings.NewReader("")

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start codex login: %w", err)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); s.scan(stdout) }()
	go func() { defer wg.Done(); s.scan(stderr) }()
	wg.Wait()

	if err := cmd.Wait(); err != nil {
		s.emitLocked(codexLoginEvent{Kind: "raw", Text: "codex login exited: " + err.Error()})
		return fmt.Errorf("codex login failed: %w", err)
	}
	// Exit 0 alone does not prove credentials were persisted (codex's device-auth
	// flow is beta; a future no-op could exit 0). Confirm auth.json exists and is
	// non-empty before reporting success, so the web layer is not told login
	// succeeded when no usable credential reached the PVC.
	if path, err := authJSONPath(); err != nil || !fileNonEmpty(path) {
		s.emitLocked(codexLoginEvent{Kind: "raw",
			Text: "codex login exited 0 but auth.json is missing/empty under CODEX_HOME"})
		return fmt.Errorf("codex login produced no auth.json under CODEX_HOME")
	}
	s.emitLocked(codexLoginEvent{Kind: "success", Text: "auth.json written under CODEX_HOME"})
	return nil
}

// authJSONPath resolves $CODEX_HOME/auth.json, defaulting CODEX_HOME to
// ~/.codex (codex's own default) when unset.
func authJSONPath() (string, error) {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = filepath.Join(h, ".codex")
	}
	return filepath.Join(home, "auth.json"), nil
}

// fileNonEmpty reports whether path exists and has non-zero size.
func fileNonEmpty(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Size() > 0
}

// ansiRe matches ANSI/VT escape sequences (color codes etc.). codex colorizes
// its device-auth output, wrapping the URL and code in \x1b[..m sequences, which
// would otherwise corrupt URL/code extraction. We strip them per line.
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// stripANSI removes ANSI escape sequences from s.
func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

// urlRe matches any https URL on a line; looksLikeAuthURL then decides whether
// it is the verification link.
var urlRe = regexp.MustCompile(`https?://\S+`)

// codeRe matches a device user code: two groups of uppercase alphanumerics
// joined by a hyphen, e.g. ABCD-EFGH. Requiring the hyphenated two-group shape
// (rather than any 4+ char uppercase token) keeps ordinary log words like
// "WARNING", "ERROR", "HTTP" and timestamp fragments from being misread as the
// code. If codex's (beta, non-contractual) format ever omits the hyphen, the
// raw lines are still emitted so the operator can recover the code by hand.
var codeRe = regexp.MustCompile(`\b[A-Z0-9]{3,}-[A-Z0-9]{3,}\b`)

// loginScanner coordinates the two output readers (codex stdout + stderr). All
// state is guarded by mu: the JSON encoder (not safe for concurrent use) AND the
// URL/code pairing state, so a URL seen on one stream pairs with a code seen on
// the other, and JSONL lines never interleave.
type loginScanner struct {
	mu           sync.Mutex
	emit         func(codexLoginEvent) // called under mu
	pendingURL   string
	pendingCode  string
	promptedURL  string // last (url,code) pair already emitted, to dedupe
	promptedCode string
}

// emitLocked emits an event with mu held (used for terminal success/error).
func (s *loginScanner) emitLocked(ev codexLoginEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emit(ev)
}

// scan reads codex output line by line, re-emitting each as a "raw" event and
// pairing the verification URL with the one-time code (across both fds). It is
// deliberately tolerant: it never drops a line and only emits a "prompt" once it
// holds both a plausible auth URL and a hyphenated code.
func (s *loginScanner) scan(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1*1024*1024)
	for sc.Scan() {
		// Strip ANSI color codes first: codex wraps the URL and code in escape
		// sequences, which would corrupt extraction and clutter the raw output.
		line := strings.TrimSpace(stripANSI(sc.Text()))
		if line == "" {
			continue
		}
		s.mu.Lock()
		s.emit(codexLoginEvent{Kind: "raw", Text: line})

		if u := urlRe.FindString(line); u != "" && looksLikeAuthURL(u) {
			newURL := strings.TrimRight(u, ".,)")
			// A genuinely new verification URL invalidates any code paired with a
			// previous one, so a stale code never rides along with a fresh URL.
			if newURL != s.pendingURL {
				s.pendingURL = newURL
				s.pendingCode = ""
			}
		}
		// Look for a code, ignoring anything inside a URL (so a path segment is
		// not misread as the code).
		if m := codeRe.FindString(stripURLs(line)); m != "" {
			s.pendingCode = m
		}
		// Emit a prompt only when we hold both, and only when this pair differs
		// from the last one emitted (dedupe restated lines across both fds).
		if s.pendingURL != "" && s.pendingCode != "" &&
			(s.pendingURL != s.promptedURL || s.pendingCode != s.promptedCode) {
			s.emit(codexLoginEvent{Kind: "prompt", URL: s.pendingURL, Code: s.pendingCode,
				Text: "Open the URL in a browser, sign in, and enter the code"})
			s.promptedURL = s.pendingURL
			s.promptedCode = s.pendingCode
		}
		s.mu.Unlock()
	}
}

// looksLikeAuthURL reports whether u is plausibly the device-auth verification
// link (an OpenAI/ChatGPT auth host or a device/activation path), filtering out
// incidental URLs (docs links, etc.). It intentionally does NOT match a bare
// "auth" substring, which would accept unrelated links like
// ".../troubleshooting-authentication".
func looksLikeAuthURL(u string) bool {
	l := strings.ToLower(u)
	return strings.Contains(l, "auth.openai.com") ||
		strings.Contains(l, "chatgpt.com") ||
		strings.Contains(l, "openai.com/auth") ||
		strings.Contains(l, "/activate") ||
		strings.Contains(l, "/device")
}

// stripURLs removes URL substrings from a line so code detection does not match
// inside a URL path.
func stripURLs(line string) string {
	return urlRe.ReplaceAllString(line, " ")
}
