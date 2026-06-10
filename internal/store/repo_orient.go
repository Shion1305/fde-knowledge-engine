package store

import (
	"context"
	"strings"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// GetResearchBrief returns the one-shot "where am I" read for a company.
func (r *Repo) GetResearchBrief(ctx context.Context, companyID string) (*domain.ResearchBrief, error) {
	c, err := getCompany(ctx, r.db, companyID)
	if err != nil {
		return nil, err
	}
	brief := &domain.ResearchBrief{IsNew: false, Company: c}

	if brief.CurrentAnalysis, err = getCurrentAnalysis(ctx, r.db, companyID); err != nil {
		return nil, err
	}
	if brief.Workflows, err = listWorkflows(ctx, r.db, companyID); err != nil {
		return nil, err
	}
	if brief.Opportunities, err = listOpportunities(ctx, r.db, companyID); err != nil {
		return nil, err
	}
	if brief.Solutions, err = listSolutions(ctx, r.db, companyID); err != nil {
		return nil, err
	}
	if brief.CurrentEmail, err = r.GetOutreachEmail(ctx, companyID, 0); err != nil && err != domain.ErrNotFound {
		return nil, err
	} else if err == domain.ErrNotFound {
		brief.CurrentEmail = nil
	}
	if brief.RecentInteractions, err = listRecentInteractions(ctx, r.db, companyID, 10); err != nil {
		return nil, err
	}
	// Relevant lessons keyed by this company's industry_group / prefecture.
	brief.RelevantLessons, err = r.SearchLessons(ctx, domain.LessonQuery{
		ScopeIndustry: c.IndustryGroup,
		ScopeRegion:   c.Prefecture,
		Limit:         10,
	})
	if err != nil {
		return nil, err
	}
	return brief, nil
}

func listWorkflows(ctx context.Context, q queryer, companyID string) ([]domain.Workflow, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, company_id, name, name_norm, workflow_type, scope, description,
		       COALESCE(current_state,''), is_active, created_at, updated_at
		FROM workflow WHERE company_id = ? AND is_active = 1 ORDER BY created_at`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Workflow
	for rows.Next() {
		var w domain.Workflow
		var active int
		var created, updated string
		if err := rows.Scan(&w.ID, &w.CompanyID, &w.Name, &w.NameNorm, &w.WorkflowType,
			&w.Scope, &w.Description, &w.CurrentState, &active, &created, &updated); err != nil {
			return nil, err
		}
		w.IsActive = i2b(active)
		w.CreatedAt = parseTime(created)
		w.UpdatedAt = parseTime(updated)
		out = append(out, w)
	}
	return out, rows.Err()
}

func listOpportunities(ctx context.Context, q queryer, companyID string) ([]domain.Opportunity, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, workflow_id, company_id, title, rationale, impact, confidence,
		       feasibility, priority, status, created_at, updated_at
		FROM improvement_opportunity WHERE company_id = ? ORDER BY priority DESC, created_at`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Opportunity
	for rows.Next() {
		var o domain.Opportunity
		var created, updated string
		if err := rows.Scan(&o.ID, &o.WorkflowID, &o.CompanyID, &o.Title, &o.Rationale,
			&o.Impact, &o.Confidence, &o.Feasibility, &o.Priority, &o.Status, &created, &updated); err != nil {
			return nil, err
		}
		o.CreatedAt = parseTime(created)
		o.UpdatedAt = parseTime(updated)
		out = append(out, o)
	}
	return out, rows.Err()
}

func listSolutions(ctx context.Context, q queryer, companyID string) ([]domain.Solution, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT s.id, s.opportunity_id, s.headline, s.detail, s.components, s.tech_stack,
		       COALESCE(s.est_effort,''), s.created_at
		FROM proposed_solution s
		JOIN improvement_opportunity o ON o.id = s.opportunity_id
		WHERE o.company_id = ?`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Solution
	for rows.Next() {
		var s domain.Solution
		var comps, stack, created string
		if err := rows.Scan(&s.ID, &s.OpportunityID, &s.Headline, &s.Detail, &comps, &stack, &s.EstEffort, &created); err != nil {
			return nil, err
		}
		s.CreatedAt = parseTime(created)
		if s.Components, err = unmarshalJSONArray(comps); err != nil {
			return nil, err
		}
		if s.TechStack, err = unmarshalJSONArray(stack); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func listRecentInteractions(ctx context.Context, q queryer, companyID string, limit int) ([]domain.Interaction, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, company_id, COALESCE(email_id,''), kind, outcome, occurred_at, COALESCE(notes,''), raw, created_at
		FROM interaction WHERE company_id = ? ORDER BY occurred_at DESC LIMIT ?`, companyID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Interaction
	for rows.Next() {
		var in domain.Interaction
		var occurred, created, raw string
		if err := rows.Scan(&in.ID, &in.CompanyID, &in.EmailID, &in.Kind, &in.Outcome, &occurred, &in.Notes, &raw, &created); err != nil {
			return nil, err
		}
		in.OccurredAt = parseTime(occurred)
		in.CreatedAt = parseTime(created)
		if in.Raw, err = unmarshalJSONObject(raw); err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// FindSimilarCompanies delegates to the SQL Similarity implementation.
func (r *Repo) FindSimilarCompanies(ctx context.Context, q domain.SimilarQuery) ([]domain.SimilarCompany, error) {
	return r.Similar(ctx, q)
}

// Similar is the SQL implementation of domain.Similarity: a deterministic
// filter+rank by industry_group/prefecture/workflow_type affinity.
func (r *Repo) Similar(ctx context.Context, q domain.SimilarQuery) ([]domain.SimilarCompany, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 10
	}
	var (
		where []string
		args  []any
	)
	if q.Industry != "" {
		where = append(where, "c.industry_group = ?")
		args = append(args, q.Industry)
	}
	if q.Prefecture != "" {
		where = append(where, "c.prefecture = ?")
		args = append(args, q.Prefecture)
	}
	if q.WorkflowType != "" {
		where = append(where, "EXISTS (SELECT 1 FROM workflow w WHERE w.company_id = c.id AND w.workflow_type = ?)")
		args = append(args, q.WorkflowType)
	}
	sqlStr := `
		SELECT c.id, c.canonical_name, COALESCE(c.industry_group,''),
		       COALESCE((SELECT w.workflow_type FROM workflow w WHERE w.company_id = c.id ORDER BY w.created_at LIMIT 1),'')
		FROM company c`
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY c.updated_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.SimilarCompany
	for rows.Next() {
		var s domain.SimilarCompany
		if err := rows.Scan(&s.CompanyID, &s.Name, &s.IndustryGroup, &s.TopWorkflowType); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SearchLessons recalls generalized lessons. Empty scope filters act as
// wildcards; a lesson with a NULL scope column matches any value for that scope.
func (r *Repo) SearchLessons(ctx context.Context, q domain.LessonQuery) ([]domain.Lesson, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	var (
		where []string
		args  []any
	)
	// scope_x IS NULL (wildcard lesson) OR matches the queried value.
	if q.ScopeIndustry != "" {
		where = append(where, "(scope_industry IS NULL OR scope_industry = ?)")
		args = append(args, q.ScopeIndustry)
	}
	if q.ScopeRegion != "" {
		where = append(where, "(scope_region IS NULL OR scope_region = ?)")
		args = append(args, q.ScopeRegion)
	}
	if q.ScopeWorkflowType != "" {
		where = append(where, "(scope_workflow_type IS NULL OR scope_workflow_type = ?)")
		args = append(args, q.ScopeWorkflowType)
	}
	if q.Polarity != "" {
		where = append(where, "polarity = ?")
		args = append(args, q.Polarity)
	}
	sqlStr := `SELECT id, COALESCE(scope_industry,''), COALESCE(scope_region,''),
		COALESCE(scope_workflow_type,''), lesson, polarity, support_count,
		COALESCE(source_interaction_id,''), last_seen_at, created_at, updated_at
		FROM lessons_learned`
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY support_count DESC, last_seen_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Lesson
	for rows.Next() {
		var l domain.Lesson
		var lastSeen, created, updated string
		if err := rows.Scan(&l.ID, &l.ScopeIndustry, &l.ScopeRegion, &l.ScopeWorkflowType,
			&l.Lesson, &l.Polarity, &l.SupportCount, &l.SourceInteractionID, &lastSeen, &created, &updated); err != nil {
			return nil, err
		}
		l.LastSeenAt = parseTime(lastSeen)
		l.CreatedAt = parseTime(created)
		l.UpdatedAt = parseTime(updated)
		out = append(out, l)
	}
	return out, rows.Err()
}

// WhatLanded returns lead-pitch angles that landed (positive interactions),
// aggregated from email_grounding(rank=1) → opportunity → solution.
func (r *Repo) WhatLanded(ctx context.Context, q domain.LandedQuery) ([]domain.LandedAngle, error) {
	var (
		where = []string{"i.outcome = 'positive'", "g.rank = 1"}
		args  []any
	)
	if q.Industry != "" {
		where = append(where, "c.industry_group = ?")
		args = append(args, q.Industry)
	}
	if q.Region != "" {
		where = append(where, "c.prefecture = ?")
		args = append(args, q.Region)
	}
	if q.WorkflowType != "" {
		where = append(where, "w.workflow_type = ?")
		args = append(args, q.WorkflowType)
	}
	sqlStr := `
		SELECT COALESCE(g.pitch_angle,''), COALESCE(ps.components,'[]'),
		       COUNT(*) AS landed
		FROM interaction i
		JOIN outreach_email          e ON e.id = i.email_id
		JOIN email_grounding         g ON g.email_id = e.id
		JOIN improvement_opportunity o ON o.id = g.opportunity_id
		JOIN workflow                w ON w.id = o.workflow_id
		JOIN company                 c ON c.id = i.company_id
		LEFT JOIN proposed_solution  ps ON ps.opportunity_id = o.id
		WHERE ` + strings.Join(where, " AND ") + `
		GROUP BY g.pitch_angle, ps.components
		ORDER BY landed DESC`

	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.LandedAngle
	for rows.Next() {
		var a domain.LandedAngle
		var comps string
		if err := rows.Scan(&a.PitchAngle, &comps, &a.Landed); err != nil {
			return nil, err
		}
		a.N = a.Landed
		if a.Components, err = unmarshalJSONArray(comps); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
