package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// now returns the current time in UTC. Timestamps are generated in Go and bound
// directly to timestamptz columns via pgx (DESIGN.md §4 規約).
func now() time.Time { return time.Now().UTC() }

// marshalJSON serializes v to a compact JSON string. pgx accepts a string for a
// jsonb parameter. nil slices/maps become "[]"/"{}".
func marshalJSONArray(v []string) (string, error) {
	if v == nil {
		v = []string{}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("marshal json array: %w", err)
	}
	return string(b), nil
}

func marshalJSONObject(v map[string]any) (string, error) {
	if v == nil {
		return "{}", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("marshal json object: %w", err)
	}
	return string(b), nil
}

func unmarshalJSONArray(s string) ([]string, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var v []string
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil, fmt.Errorf("unmarshal json array: %w", err)
	}
	return v, nil
}

func unmarshalJSONObject(s string) (map[string]any, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil, fmt.Errorf("unmarshal json object: %w", err)
	}
	return v, nil
}

// nullStr wraps a Go string as a sql.NullString ("" => NULL) for nullable cols.
func nullStr(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

// nullInt wraps a non-zero int as sql.NullInt64 (0 => NULL).
func nullInt(i int) sql.NullInt64 {
	if i == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(i), Valid: true}
}

// strOf returns the string value of a sql.NullString ("" if NULL).
func strOf(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}

// intOf returns the int value of a sql.NullInt64 (0 if NULL).
func intOf(ni sql.NullInt64) int {
	if ni.Valid {
		return int(ni.Int64)
	}
	return 0
}

// ---- dedup key normalization (DESIGN.md §2 dedup 戦略) ----

var (
	corpSuffixes = []string{
		"株式会社", "(株)", "（株）", "有限会社", "(有)", "（有）",
		"合同会社", "合資会社", "合名会社", "一般社団法人", "公益社団法人",
	}
	wsRe = regexp.MustCompile(`[\s\p{Zs}]+`)
)

// normalizeName strips corporate suffixes and whitespace and lowercases for the
// fallback (name_norm, prefecture) dedup key. Full/half-width folding is best
// handled with x/text in a later pass; this covers the common cases.
func normalizeName(name string) string {
	s := strings.TrimSpace(name)
	for _, suf := range corpSuffixes {
		s = strings.ReplaceAll(s, suf, "")
	}
	s = wsRe.ReplaceAllString(s, "")
	return strings.ToLower(s)
}

// websiteHost extracts a normalized registrable host from a URL or bare domain
// for the intermediate dedup fallback. Strips scheme, leading "www.", port, and
// path; lowercases. Returns "" when nothing host-like is present.
func websiteHost(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	host = strings.TrimPrefix(host, "www.")
	return host
}
