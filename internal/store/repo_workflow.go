package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// ActiveWorkflowTypes returns the active reference-table codes (handler uses
// this to validate input and to inject the current vocabulary into the prompt).
func (r *Repo) ActiveWorkflowTypes(ctx context.Context) ([]domain.WorkflowType, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT code, label, wf_group, is_active FROM workflow_type WHERE is_active = TRUE ORDER BY wf_group, code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.WorkflowType
	for rows.Next() {
		var wt domain.WorkflowType
		if err := rows.Scan(&wt.Code, &wt.Label, &wt.WFGroup, &wt.IsActive); err != nil {
			return nil, err
		}
		out = append(out, wt)
	}
	return out, rows.Err()
}

// SaveWorkflowOpportunities persists the whole D2 tree in one transaction:
// workflow (deduped by company+type+name_norm) → opportunity → 1:1 solution →
// evidence. It validates every workflow_type against the active reference set,
// every score ∈ 1..5, and that every evidence fact belongs to this company
// (cross-company guard). The whole tree commits atomically; a validation error
// aborts with a structured message naming the offending workflow/opportunity.
func (r *Repo) SaveWorkflowOpportunities(ctx context.Context, in domain.SaveWorkflowOpps) (domain.SaveWorkflowOppsResult, error) {
	res := domain.SaveWorkflowOppsResult{
		OpportunityIDsByWorkflow: map[string][]string{},
		Priorities:               map[string]int{},
	}
	if len(in.Workflows) == 0 {
		return res, fmt.Errorf("%w: no workflows provided", domain.ErrValidation)
	}

	err := r.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := getCompany(ctx, tx, in.CompanyID); err != nil {
			return err
		}
		activeTypes, err := activeTypeSet(ctx, tx)
		if err != nil {
			return err
		}
		companyFacts, err := companyFactSet(ctx, tx, in.CompanyID)
		if err != nil {
			return err
		}
		now := now()

		for wi, wf := range in.Workflows {
			if strings.TrimSpace(wf.Name) == "" {
				return fmt.Errorf("%w: workflow #%d: name is required", domain.ErrValidation, wi)
			}
			if !activeTypes[wf.WorkflowType] {
				return fmt.Errorf("%w: workflow %q: unknown/inactive workflow_type %q", domain.ErrValidation, wf.Name, wf.WorkflowType)
			}
			scope := wf.Scope
			if scope == "" {
				scope = "internal_ops"
			}
			if !validScope(scope) {
				return fmt.Errorf("%w: workflow %q: invalid scope %q", domain.ErrValidation, wf.Name, scope)
			}
			if strings.TrimSpace(wf.Description) == "" {
				return fmt.Errorf("%w: workflow %q: description is required", domain.ErrValidation, wf.Name)
			}
			if len(wf.Opportunities) == 0 {
				return fmt.Errorf("%w: workflow %q: at least one opportunity is required", domain.ErrValidation, wf.Name)
			}

			workflowID, err := upsertWorkflow(ctx, tx, in.CompanyID, wf, scope, now)
			if err != nil {
				return err
			}

			for oi, op := range wf.Opportunities {
				if msg := validateOpportunity(op); msg != "" {
					return fmt.Errorf("%w: workflow %q opportunity #%d (%q): %s", domain.ErrValidation, wf.Name, oi, op.Title, msg)
				}
				// Cross-company guard: every evidence fact must belong here.
				for _, fid := range op.EvidenceFactIDs {
					if !companyFacts[fid] {
						return fmt.Errorf("%w: workflow %q opportunity %q: evidence fact %s does not belong to company %s",
							domain.ErrCrossCompany, wf.Name, op.Title, fid, in.CompanyID)
					}
				}
				oppID := domain.NewID()
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO improvement_opportunity
						(id, workflow_id, company_id, title, rationale, impact, confidence, feasibility, created_at, updated_at)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
					oppID, workflowID, in.CompanyID, op.Title, op.Rationale,
					op.Impact, op.Confidence, op.Feasibility, now, now); err != nil {
					return fmt.Errorf("insert opportunity %q: %w", op.Title, err)
				}
				// 1:1 solution.
				comps, err := marshalJSONArray(op.Solution.Components)
				if err != nil {
					return err
				}
				stack, err := marshalJSONArray(op.Solution.TechStack)
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO proposed_solution
						(id, opportunity_id, headline, detail, components, tech_stack, est_effort, created_at)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
					domain.NewID(), oppID, op.Solution.Headline, op.Solution.Detail,
					comps, stack, nullStr(op.Solution.EstEffort), now); err != nil {
					return fmt.Errorf("insert solution for %q: %w", op.Title, err)
				}
				// Evidence links.
				for _, fid := range op.EvidenceFactIDs {
					if _, err := tx.ExecContext(ctx, `
						INSERT INTO opportunity_evidence (opportunity_id, fact_id, created_at)
						VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, oppID, fid, now); err != nil {
						return fmt.Errorf("insert evidence: %w", err)
					}
				}

				res.OpportunityIDsByWorkflow[wf.Name] = append(res.OpportunityIDsByWorkflow[wf.Name], oppID)
				res.Priorities[oppID] = computePriority(op.Impact, op.Confidence, op.Feasibility)
			}
		}
		return nil
	})
	if err != nil {
		return domain.SaveWorkflowOppsResult{}, err
	}
	return res, nil
}

// upsertWorkflow finds an active workflow by (company, type, name_norm) or
// inserts a new one, returning its id.
func upsertWorkflow(ctx context.Context, tx *sql.Tx, companyID string, wf domain.WorkflowInput, scope string, now time.Time) (string, error) {
	nameNorm := normalizeName(wf.Name)
	var id string
	err := tx.QueryRowContext(ctx, `
		SELECT id FROM workflow
		WHERE company_id = $1 AND workflow_type = $2 AND name_norm = $3 AND is_active = TRUE`,
		companyID, wf.WorkflowType, nameNorm).Scan(&id)
	if err == nil {
		// Refresh mutable fields.
		if _, err := tx.ExecContext(ctx, `
			UPDATE workflow SET scope = $1, description = $2, current_state = $3, updated_at = $4
			WHERE id = $5`, scope, wf.Description, nullStr(wf.CurrentState), now, id); err != nil {
			return "", fmt.Errorf("update workflow %q: %w", wf.Name, err)
		}
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("lookup workflow %q: %w", wf.Name, err)
	}
	id = domain.NewID()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO workflow
			(id, company_id, name, name_norm, workflow_type, scope, description, current_state, is_active, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,TRUE,$9,$10)`,
		id, companyID, wf.Name, nameNorm, wf.WorkflowType, scope, wf.Description,
		nullStr(wf.CurrentState), now, now); err != nil {
		return "", fmt.Errorf("insert workflow %q: %w", wf.Name, err)
	}
	return id, nil
}

func validateOpportunity(op domain.OpportunityInput) string {
	if strings.TrimSpace(op.Title) == "" {
		return "title is required"
	}
	if strings.TrimSpace(op.Rationale) == "" {
		return "rationale is required"
	}
	if !inRange(op.Impact) || !inRange(op.Confidence) || !inRange(op.Feasibility) {
		return "impact/confidence/feasibility must each be an integer 1..5"
	}
	if len(op.EvidenceFactIDs) == 0 {
		return "at least one evidence_fact_id is required"
	}
	if strings.TrimSpace(op.Solution.Headline) == "" || strings.TrimSpace(op.Solution.Detail) == "" {
		return "solution headline and detail are required"
	}
	if op.Solution.EstEffort != "" && !validEffort(op.Solution.EstEffort) {
		return fmt.Sprintf("invalid est_effort %q", op.Solution.EstEffort)
	}
	return ""
}

func inRange(n int) bool { return n >= 1 && n <= 5 }

func validScope(s string) bool {
	switch s {
	case "internal_ops", "client_delivered", "product_embedded":
		return true
	}
	return false
}

func validEffort(e string) bool {
	switch e {
	case "S", "M", "L", "XL":
		return true
	}
	return false
}

// computePriority mirrors the generated column: ((impact*2+conf+feas)*5)/4
// with integer division, matching SQLite's STORED computation.
func computePriority(impact, confidence, feasibility int) int {
	return ((impact*2 + confidence + feasibility) * 5) / 4
}

// activeTypeSet returns the set of active workflow_type codes.
func activeTypeSet(ctx context.Context, tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT code FROM workflow_type WHERE is_active = TRUE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	set := map[string]bool{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		set[code] = true
	}
	return set, rows.Err()
}

// companyFactSet returns the set of fact ids belonging to a company (any
// version — evidence may cite a superseded fact).
func companyFactSet(ctx context.Context, tx *sql.Tx, companyID string) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM fact WHERE company_id = $1`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	set := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		set[id] = true
	}
	return set, rows.Err()
}
