package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// LogInteraction records a real-world outcome (human/CLI only). It validates
// the optional email/opportunity references belong to the same company.
func (r *Repo) LogInteraction(ctx context.Context, in domain.InteractionInput) (string, error) {
	if !validInteractionKind(in.Kind) {
		return "", fmt.Errorf("%w: invalid interaction kind %q", domain.ErrValidation, in.Kind)
	}
	if !validOutcome(in.Outcome) {
		return "", fmt.Errorf("%w: invalid outcome %q", domain.ErrValidation, in.Outcome)
	}
	var occurred any = in.OccurredAt
	if strings.TrimSpace(in.OccurredAt) == "" {
		occurred = now()
	}
	var id string
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := getCompany(ctx, tx, in.CompanyID); err != nil {
			return err
		}
		if in.EmailID != "" {
			var ec string
			err := tx.QueryRowContext(ctx, `SELECT company_id FROM outreach_email WHERE id = $1`, in.EmailID).Scan(&ec)
			if err == sql.ErrNoRows {
				return fmt.Errorf("%w: email %s not found", domain.ErrNotFound, in.EmailID)
			}
			if err != nil {
				return err
			}
			if ec != in.CompanyID {
				return fmt.Errorf("%w: email %s belongs to a different company", domain.ErrCrossCompany, in.EmailID)
			}
		}
		raw, err := marshalJSONObject(in.Raw)
		if err != nil {
			return err
		}
		id = domain.NewID()
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO interaction (id, company_id, email_id, kind, outcome, occurred_at, notes, raw, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			id, in.CompanyID, nullStr(in.EmailID), in.Kind, in.Outcome, occurred,
			nullStr(in.Notes), raw, now()); err != nil {
			return fmt.Errorf("insert interaction: %w", err)
		}
		for _, oppID := range in.OpportunityIDs {
			var oc string
			err := tx.QueryRowContext(ctx, `SELECT company_id FROM improvement_opportunity WHERE id = $1`, oppID).Scan(&oc)
			if err == sql.ErrNoRows {
				return fmt.Errorf("%w: opportunity %s not found", domain.ErrNotFound, oppID)
			}
			if err != nil {
				return err
			}
			if oc != in.CompanyID {
				return fmt.Errorf("%w: opportunity %s belongs to a different company", domain.ErrCrossCompany, oppID)
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO interaction_opportunity (interaction_id, opportunity_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
				id, oppID); err != nil {
				return fmt.Errorf("link interaction opportunity: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func validInteractionKind(k string) bool {
	switch k {
	case "sent", "opened", "replied", "meeting", "call", "won", "lost", "no_response":
		return true
	}
	return false
}

func validOutcome(o string) bool {
	switch o {
	case "pending", "positive", "neutral", "negative":
		return true
	}
	return false
}

// RollUpLessons reads v_lesson_rollup and upserts lessons_learned. For each
// (industry, region, workflow_type) group with n>=minSupport, the dominant
// polarity (landed vs failed) becomes a lesson with support_count=n. Lessons
// are keyed by scope so repeated roll-ups update rather than duplicate.
func (r *Repo) RollUpLessons(ctx context.Context, minSupport int) (int, error) {
	if minSupport <= 0 {
		minSupport = 3
	}
	var upserted int
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		// v_lesson_rollup already applies HAVING n>=3; re-filter for higher thresholds.
		rows, err := tx.QueryContext(ctx, `
			SELECT COALESCE(industry,''), COALESCE(region,''), COALESCE(workflow_type,''), landed, failed, n
			FROM v_lesson_rollup WHERE n >= $1`, minSupport)
		if err != nil {
			return fmt.Errorf("read v_lesson_rollup: %w", err)
		}
		type rollup struct {
			industry, region, wfType string
			landed, failed, n        int
		}
		var groups []rollup
		for rows.Next() {
			var g rollup
			if err := rows.Scan(&g.industry, &g.region, &g.wfType, &g.landed, &g.failed, &g.n); err != nil {
				rows.Close()
				return err
			}
			groups = append(groups, g)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		now := now()
		for _, g := range groups {
			polarity := "neutral"
			switch {
			case g.landed > g.failed:
				polarity = "what_landed"
			case g.failed > g.landed:
				polarity = "what_failed"
			}
			lessonText := fmt.Sprintf("industry=%s region=%s workflow_type=%s: %d landed / %d failed (n=%d)",
				orWild(g.industry), orWild(g.region), orWild(g.wfType), g.landed, g.failed, g.n)

			// Upsert by scope triple (NULL-aware match).
			var existingID string
			err := tx.QueryRowContext(ctx, `
				SELECT id FROM lessons_learned
				WHERE COALESCE(scope_industry,'') = $1 AND COALESCE(scope_region,'') = $2 AND COALESCE(scope_workflow_type,'') = $3`,
				g.industry, g.region, g.wfType).Scan(&existingID)
			if err == sql.ErrNoRows {
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO lessons_learned
						(id, scope_industry, scope_region, scope_workflow_type, lesson, polarity, support_count, last_seen_at, created_at, updated_at)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
					domain.NewID(), nullStr(g.industry), nullStr(g.region), nullStr(g.wfType),
					lessonText, polarity, g.n, now, now, now); err != nil {
					return fmt.Errorf("insert lesson: %w", err)
				}
			} else if err != nil {
				return err
			} else {
				if _, err := tx.ExecContext(ctx, `
					UPDATE lessons_learned SET lesson = $1, polarity = $2, support_count = $3, last_seen_at = $4, updated_at = $5
					WHERE id = $6`, lessonText, polarity, g.n, now, now, existingID); err != nil {
					return fmt.Errorf("update lesson: %w", err)
				}
			}
			upserted++
		}
		return nil
	})
	return upserted, err
}

func orWild(s string) string {
	if s == "" {
		return "*"
	}
	return s
}
