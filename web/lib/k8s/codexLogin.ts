// Parser for the JSONL the `fde-knowledge-engine codex-login` command emits on
// stdout (see internal/cmd/codex_login.go). Each line is one event:
//   {"kind":"prompt","url":"https://...","code":"ABCD-EFGH","text":"..."}
//   {"kind":"raw","text":"..."}            — mirrored codex output
//   {"kind":"status","text":"..."}
//   {"kind":"success","text":"..."}
// We surface the most recent prompt (URL + code) and whether login finished.

export interface CodexLoginState {
  // The verification URL + one-time code to show the user, if seen yet.
  url?: string;
  code?: string;
  // Login outcome derived from the log + Job phase.
  done: boolean;
  // Raw codex lines, newest last (handy for debugging in the UI).
  raw: string[];
}

interface RawEvent {
  kind?: string;
  url?: string;
  code?: string;
  text?: string;
}

// parseCodexLoginLogs folds the JSONL log into a CodexLoginState. Non-JSON lines
// (e.g. an early crash before our command runs) are kept as raw text so nothing
// is hidden from the operator.
export function parseCodexLoginLogs(log: string): CodexLoginState {
  const state: CodexLoginState = { done: false, raw: [] };
  if (!log) return state;

  for (const line of log.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed) continue;

    let ev: RawEvent | null = null;
    if (trimmed.startsWith("{")) {
      try {
        ev = JSON.parse(trimmed) as RawEvent;
      } catch {
        ev = null;
      }
    }
    if (!ev) {
      state.raw.push(trimmed);
      continue;
    }

    switch (ev.kind) {
      case "prompt":
        if (ev.url) state.url = ev.url;
        if (ev.code) state.code = ev.code;
        break;
      case "success":
        state.done = true;
        break;
      case "raw":
      case "status":
      default:
        if (ev.text) state.raw.push(ev.text);
        break;
    }
  }
  return state;
}
