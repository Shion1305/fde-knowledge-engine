package store

import (
	"regexp"
	"strings"
)

// Placeholder token grammar (DESIGN.md §4 D-E1): {{name}} or {{name|fallback}}
// where name matches ^[a-z][a-z0-9_]*$ and |fallback is a single optional level.
// The reserved word set is closed (v1): sender_*/recipient_name/company_name.
var tokenRe = regexp.MustCompile(`\{\{\s*([a-z][a-z0-9_]*)\s*(?:\|([^}]*))?\}\}`)

// reservedTokens is the closed set of placeholder names allowed in a body.
var reservedTokens = map[string]bool{
	"sender_org":     true,
	"sender_name":    true,
	"sender_title":   true,
	"sender_contact": true,
	"recipient_name": true,
	"company_name":   true,
}

// token is one parsed placeholder occurrence.
type token struct {
	Name        string
	Fallback    string
	HasFallback bool
}

// parseTokens returns every placeholder occurrence found in s. The presence of
// a fallback is determined by a "|" in the raw match (an empty fallback after
// "|" still counts as having one).
func parseTokens(s string) []token {
	matches := tokenRe.FindAllStringSubmatch(s, -1)
	out := make([]token, 0, len(matches))
	for _, m := range matches {
		out = append(out, token{
			Name:        m[1],
			Fallback:    m[2],
			HasFallback: strings.Contains(m[0], "|"),
		})
	}
	return out
}

// tokenNames returns the distinct token names present in s.
func tokenNames(s string) map[string]bool {
	set := map[string]bool{}
	for _, t := range parseTokens(s) {
		set[t.Name] = true
	}
	return set
}
