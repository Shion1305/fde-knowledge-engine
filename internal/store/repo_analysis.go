package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// SaveAnalysis writes a new analysis version: it flips the prior current row to
// is_current=0 and inserts the new row as version N+1, is_current=1. The
// partial unique index ux_analysis_current enforces exactly one current row.
func (r *Repo) SaveAnalysis(ctx context.Context, in domain.AnalysisInput) (string, int, error) {
	if strings.TrimSpace(in.Summary) == "" {
		return "", 0, fmt.Errorf("%w: summary is required", domain.ErrValidation)
	}
	if in.TechMaturity != "" && !validTechMaturity(in.TechMaturity) {
		return "", 0, fmt.Errorf("%w: invalid tech_maturity %q", domain.ErrValidation, in.TechMaturity)
	}

	var (
		id      string
		version int
	)
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := getCompany(ctx, tx, in.CompanyID); err != nil {
			return err
		}
		// Next version = max(version)+1.
		var maxV sql.NullInt64
		if err := tx.QueryRowContext(ctx,
			`SELECT MAX(version) FROM analysis WHERE company_id = ?`, in.CompanyID).Scan(&maxV); err != nil {
			return fmt.Errorf("max analysis version: %w", err)
		}
		version = intOf(maxV) + 1
		// Clear the prior current row before inserting the new current row so the
		// partial unique index never sees two current rows mid-transaction.
		if _, err := tx.ExecContext(ctx,
			`UPDATE analysis SET is_current = 0 WHERE company_id = ? AND is_current = 1`, in.CompanyID); err != nil {
			return fmt.Errorf("clear current analysis: %w", err)
		}
		structured, err := marshalJSONObject(in.Structured)
		if err != nil {
			return err
		}
		id = domain.NewID()
		_, err = tx.ExecContext(ctx, `
			INSERT INTO analysis
				(id, company_id, version, is_current, summary, business_model, tech_maturity, structured, created_at)
			VALUES (?,?,?,1,?,?,?,?,?)`,
			id, in.CompanyID, version, in.Summary, nullStr(in.BusinessModel),
			nullStr(in.TechMaturity), structured, nowRFC3339())
		if err != nil {
			return fmt.Errorf("insert analysis: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	return id, version, nil
}

func validTechMaturity(m string) bool {
	switch m {
	case "low", "medium", "high", "unknown":
		return true
	}
	return false
}

// getCurrentAnalysis loads the current analysis for a company (nil if none).
func getCurrentAnalysis(ctx context.Context, q queryer, companyID string) (*domain.Analysis, error) {
	row := q.QueryRowContext(ctx, `
		SELECT id, company_id, version, is_current, summary, business_model, tech_maturity, structured, created_at
		FROM analysis WHERE company_id = ? AND is_current = 1`, companyID)
	var (
		a                     domain.Analysis
		isCurrent             int
		bizModel, techMat     sql.NullString
		structured, createdAt string
	)
	err := row.Scan(&a.ID, &a.CompanyID, &a.Version, &isCurrent, &a.Summary,
		&bizModel, &techMat, &structured, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a.IsCurrent = i2b(isCurrent)
	a.BusinessModel = strOf(bizModel)
	a.TechMaturity = strOf(techMat)
	a.CreatedAt = parseTime(createdAt)
	if a.Structured, err = unmarshalJSONObject(structured); err != nil {
		return nil, err
	}
	return &a, nil
}
