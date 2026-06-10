package mcpserver

import (
	"regexp"
	"strings"
)

// tokenRe matches {{name}} or {{name|fallback}} (name = ^[a-z][a-z0-9_]*$,
// single optional |fallback level). Mirrors the store-side grammar.
var tokenRe = regexp.MustCompile(`\{\{\s*([a-z][a-z0-9_]*)\s*(?:\|([^}]*))?\}\}`)

// RenderValues holds the substitution values for a render pass. A missing key
// (empty string) triggers the token's |fallback; if there is no fallback, the
// token is reported as unsubstituted.
type RenderValues struct {
	SenderOrg     string
	SenderName    string
	SenderTitle   string
	SenderContact string
	RecipientName string
	CompanyName   string
}

// lookup returns the value for a reserved token name, or ("", false) if unknown.
func (v RenderValues) lookup(name string) (string, bool) {
	switch name {
	case "sender_org":
		return v.SenderOrg, true
	case "sender_name":
		return v.SenderName, true
	case "sender_title":
		return v.SenderTitle, true
	case "sender_contact":
		return v.SenderContact, true
	case "recipient_name":
		return v.RecipientName, true
	case "company_name":
		return v.CompanyName, true
	}
	return "", false
}

// Render substitutes every {{token}} in s using v. Resolution per token:
//  1. if the reserved value is non-empty, use it;
//  2. else if the token has a |fallback, use the fallback;
//  3. else leave the raw token in place and report its name in unsubstituted.
//
// Render is pure and read-only — it never touches the database, so a rendered
// email is not a new version (DESIGN.md §6.5, D-E7).
func Render(s string, v RenderValues) (out string, unsubstituted []string) {
	seen := map[string]bool{}
	out = tokenRe.ReplaceAllStringFunc(s, func(raw string) string {
		m := tokenRe.FindStringSubmatch(raw)
		name := m[1]
		hasFallback := strings.Contains(raw, "|")
		fallback := m[2]

		if val, ok := v.lookup(name); ok && val != "" {
			return val
		}
		if hasFallback {
			return fallback
		}
		if !seen[name] {
			seen[name] = true
			unsubstituted = append(unsubstituted, name)
		}
		return raw // leave the token visible so the failure is obvious
	})
	return out, unsubstituted
}
