package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// SaveFacts inserts N sourced facts in one transaction. Each item is validated
// (non-empty claim + source_url, valid source_kind) before insert; an invalid
// item gets a per-item error in the result and is skipped, but the valid items
// still commit (partial success). Representative-value mirror columns
// (employee_count, representative) are synced from the strongest matching fact.
func (r *Repo) SaveFacts(ctx context.Context, companyID string, facts []domain.FactInput) (domain.SaveFactsResult, error) {
	res := domain.SaveFactsResult{
		FactIDs:    make([]string, len(facts)),
		ItemErrors: make([]string, len(facts)),
	}
	if len(facts) == 0 {
		return res, fmt.Errorf("%w: no facts provided", domain.ErrValidation)
	}

	err := r.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := getCompany(ctx, tx, companyID); err != nil {
			return err // ErrNotFound if company missing
		}
		now := now()
		for i, f := range facts {
			if msg := validateFact(f); msg != "" {
				res.ItemErrors[i] = msg
				continue
			}
			id := domain.NewID()
			kind := f.SourceKind
			if kind == "" {
				kind = "web"
			}
			conf := f.Confidence
			if conf == 0 {
				conf = 0.8
			}
			_, err := tx.ExecContext(ctx, `
				INSERT INTO fact
					(id, company_id, category, claim, value, source_url, source_kind,
					 confidence, observed_at, is_current, created_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,TRUE,$10)`,
				id, companyID, f.Category, f.Claim, nullStr(f.Value), f.SourceURL, kind,
				conf, nullStr(f.ObservedAt), now)
			if err != nil {
				// A CHECK violation (e.g. bad source_kind) becomes a per-item error
				// rather than aborting the whole batch.
				res.ItemErrors[i] = err.Error()
				continue
			}
			res.FactIDs[i] = id
		}
		return syncRepresentativeMirror(ctx, tx, companyID)
	})
	if err != nil {
		return domain.SaveFactsResult{}, err
	}
	return res, nil
}

// validateFact returns a non-empty message if the input is invalid.
func validateFact(f domain.FactInput) string {
	if strings.TrimSpace(f.Category) == "" {
		return "category is required"
	}
	if strings.TrimSpace(f.Claim) == "" {
		return "claim is required"
	}
	if strings.TrimSpace(f.SourceURL) == "" {
		return "source_url is required (a fact with no source is not a fact)"
	}
	if f.SourceKind != "" && !validSourceKind(f.SourceKind) {
		return fmt.Sprintf("invalid source_kind %q", f.SourceKind)
	}
	if f.Confidence < 0 || f.Confidence > 1 {
		return "confidence must be 0..1"
	}
	return ""
}

func validSourceKind(k string) bool {
	switch k {
	case "web", "doc", "registry", "filing", "social", "interview", "observation", "manual":
		return true
	}
	return false
}

// SupersedeFact is the only permitted fact "change": append a new fact, point
// the old one's superseded_by at it, and clear the old is_current flag. The
// immutability trigger forbids editing the old fact's content, so superseded_by
// and is_current are the only fields the UPDATE touches.
func (r *Repo) SupersedeFact(ctx context.Context, oldFactID string, newFact domain.FactInput) (string, error) {
	if msg := validateFact(newFact); msg != "" {
		return "", fmt.Errorf("%w: %s", domain.ErrValidation, msg)
	}
	var newID string
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var companyID string
		var isCurrent bool
		err := tx.QueryRowContext(ctx, `SELECT company_id, is_current FROM fact WHERE id = $1`, oldFactID).
			Scan(&companyID, &isCurrent)
		if err == sql.ErrNoRows {
			return fmt.Errorf("%w: old fact %s", domain.ErrNotFound, oldFactID)
		}
		if err != nil {
			return err
		}
		now := now()
		newID = domain.NewID()
		kind := newFact.SourceKind
		if kind == "" {
			kind = "web"
		}
		conf := newFact.Confidence
		if conf == 0 {
			conf = 0.8
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO fact
				(id, company_id, category, claim, value, source_url, source_kind,
				 confidence, observed_at, is_current, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,TRUE,$10)`,
			newID, companyID, newFact.Category, newFact.Claim, nullStr(newFact.Value),
			newFact.SourceURL, kind, conf, nullStr(newFact.ObservedAt), now); err != nil {
			return fmt.Errorf("insert superseding fact: %w", err)
		}
		// Only bookkeeping columns change on the old row (trigger-safe).
		if _, err := tx.ExecContext(ctx,
			`UPDATE fact SET superseded_by = $1, is_current = FALSE WHERE id = $2`, newID, oldFactID); err != nil {
			return fmt.Errorf("mark old fact superseded: %w", err)
		}
		return syncRepresentativeMirror(ctx, tx, companyID)
	})
	if err != nil {
		return "", err
	}
	return newID, nil
}

// syncRepresentativeMirror refreshes company.employee_count and .representative
// from the strongest current fact (highest confidence, then latest observed_at)
// — the selection rule fixed in DESIGN.md §9.3. The mirror is a display/filter
// cache; the facts remain the source of truth.
func syncRepresentativeMirror(ctx context.Context, tx *sql.Tx, companyID string) error {
	// employee_count: parse the strongest current employee_count fact's value/claim.
	if v, ok := strongestFactValue(ctx, tx, companyID, "employee_count"); ok {
		if n := firstInt(v); n > 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE company SET employee_count = $1, updated_at = $2 WHERE id = $3`,
				n, now(), companyID); err != nil {
				return fmt.Errorf("sync employee_count mirror: %w", err)
			}
		}
	}
	// representative: take the strongest current representative fact's claim/value.
	if v, ok := strongestFactValue(ctx, tx, companyID, "representative"); ok && strings.TrimSpace(v) != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE company SET representative = $1, updated_at = $2 WHERE id = $3`,
			strings.TrimSpace(v), now(), companyID); err != nil {
			return fmt.Errorf("sync representative mirror: %w", err)
		}
	}
	return nil
}

// strongestFactValue returns the value (falling back to claim) of the strongest
// current fact in a category: highest confidence, then latest observed_at.
func strongestFactValue(ctx context.Context, tx *sql.Tx, companyID, category string) (string, bool) {
	var value, claim sql.NullString
	err := tx.QueryRowContext(ctx, `
		SELECT value, claim FROM fact
		WHERE company_id = $1 AND category = $2 AND is_current = TRUE
		ORDER BY confidence DESC, COALESCE(observed_at,'') DESC, created_at DESC
		LIMIT 1`, companyID, category).Scan(&value, &claim)
	if err != nil {
		return "", false
	}
	if value.Valid && strings.TrimSpace(value.String) != "" {
		return value.String, true
	}
	return strOf(claim), true
}

// firstInt extracts the first run of digits from s as an int (e.g. "433名" -> 433).
func firstInt(s string) int {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			break
		}
	}
	if b.Len() == 0 {
		return 0
	}
	n, _ := strconv.Atoi(b.String())
	return n
}
