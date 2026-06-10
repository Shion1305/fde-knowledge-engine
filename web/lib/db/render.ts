// TS port of the Go render engine (internal/mcpserver/render.go). The outreach
// email body is stored as a TEMPLATE with placeholder tokens; this substitutes
// the sender profile + recipient at view time. Render is pure/read-only — it
// never writes and does not create a new version.

const TOKEN_RE = /\{\{\s*([a-z][a-z0-9_]*)\s*(?:\|([^}]*))?\}\}/g;

export interface RenderValues {
  sender_org?: string;
  sender_name?: string;
  sender_title?: string;
  sender_contact?: string;
  recipient_name?: string;
  company_name?: string;
}

export interface RenderResult {
  text: string;
  unsubstituted: string[];
}

// render substitutes every {{token}} in s using values. Resolution per token:
//  1. if the reserved value is non-empty, use it;
//  2. else if the token has a |fallback, use the fallback;
//  3. else leave the raw token in place and report it as unsubstituted.
export function render(s: string, values: RenderValues): RenderResult {
  const seen = new Set<string>();
  const unsubstituted: string[] = [];

  const text = s.replace(TOKEN_RE, (raw, name: string, fallback?: string) => {
    const val = (values as Record<string, string | undefined>)[name];
    if (val !== undefined && val !== "") return val;
    if (raw.includes("|")) return fallback ?? "";
    if (!seen.has(name)) {
      seen.add(name);
      unsubstituted.push(name);
    }
    return raw;
  });

  return { text, unsubstituted };
}
