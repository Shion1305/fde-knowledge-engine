package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

func (s *Server) findCompany(ctx context.Context, _ *mcp.CallToolRequest, in FindCompanyIn) (*mcp.CallToolResult, FindCompanyOut, error) {
	matches, err := s.repo.FindCompany(ctx, domain.CompanyProbe{
		Name:            in.Name,
		CorporateNumber: in.CorporateNumber,
		Domain:          in.Domain,
		Prefecture:      in.Prefecture,
	})
	if err != nil {
		return fail[FindCompanyOut](err)
	}
	out := FindCompanyOut{Matches: make([]CompanyMatchOut, 0, len(matches))}
	for _, m := range matches {
		out.Matches = append(out.Matches, CompanyMatchOut{CompanyID: m.CompanyID, Name: m.Name, Score: m.Score})
	}
	return ok(out)
}

func (s *Server) getResearchBrief(ctx context.Context, _ *mcp.CallToolRequest, in GetResearchBriefIn) (*mcp.CallToolResult, GetResearchBriefOut, error) {
	if in.CompanyID == "" {
		return ok(GetResearchBriefOut{IsNew: true})
	}
	brief, err := s.repo.GetResearchBrief(ctx, in.CompanyID)
	if err != nil {
		if err == domain.ErrNotFound {
			return ok(GetResearchBriefOut{IsNew: true})
		}
		return fail[GetResearchBriefOut](err)
	}
	out := GetResearchBriefOut{IsNew: false}
	if brief.Company != nil {
		out.Company = companyToOut(brief.Company)
	}
	if brief.CurrentAnalysis != nil {
		out.CurrentAnalysis = analysisToOut(brief.CurrentAnalysis)
	}
	for _, w := range brief.Workflows {
		out.Workflows = append(out.Workflows, workflowToOut(w))
	}
	for _, o := range brief.Opportunities {
		out.Opportunities = append(out.Opportunities, opportunityToOut(o))
	}
	if brief.CurrentEmail != nil {
		out.CurrentEmail = emailToOut(brief.CurrentEmail)
	}
	for _, i := range brief.RecentInteractions {
		out.RecentInteractions = append(out.RecentInteractions, InteractionOut{
			InteractionID: i.ID, Kind: i.Kind, Outcome: i.Outcome, OccurredAt: i.OccurredAt.Format("2006-01-02"),
		})
	}
	for _, l := range brief.RelevantLessons {
		out.RelevantLessons = append(out.RelevantLessons, lessonToOut(l))
	}
	return ok(out)
}

func (s *Server) findSimilar(ctx context.Context, _ *mcp.CallToolRequest, in FindSimilarIn) (*mcp.CallToolResult, FindSimilarOut, error) {
	cs, err := s.repo.FindSimilarCompanies(ctx, domain.SimilarQuery{
		Industry:     in.Industry,
		Prefecture:   in.Prefecture,
		WorkflowType: in.WorkflowType,
		Tags:         in.Tags,
		Limit:        in.Limit,
	})
	if err != nil {
		return fail[FindSimilarOut](err)
	}
	out := FindSimilarOut{Companies: make([]SimilarCompanyOut, 0, len(cs))}
	for _, c := range cs {
		out.Companies = append(out.Companies, SimilarCompanyOut{
			CompanyID: c.CompanyID, Name: c.Name, IndustryGroup: c.IndustryGroup, TopWorkflowType: c.TopWorkflowType,
		})
	}
	return ok(out)
}

func (s *Server) searchLessons(ctx context.Context, _ *mcp.CallToolRequest, in SearchLessonsIn) (*mcp.CallToolResult, SearchLessonsOut, error) {
	ls, err := s.repo.SearchLessons(ctx, domain.LessonQuery{
		ScopeIndustry:     in.ScopeIndustry,
		ScopeRegion:       in.ScopeRegion,
		ScopeWorkflowType: in.ScopeWorkflowType,
		Polarity:          in.Polarity,
		Limit:             in.Limit,
	})
	if err != nil {
		return fail[SearchLessonsOut](err)
	}
	out := SearchLessonsOut{Lessons: make([]LessonOut, 0, len(ls))}
	for _, l := range ls {
		out.Lessons = append(out.Lessons, lessonToOut(l))
	}
	return ok(out)
}

func (s *Server) whatLanded(ctx context.Context, _ *mcp.CallToolRequest, in WhatLandedIn) (*mcp.CallToolResult, WhatLandedOut, error) {
	angles, err := s.repo.WhatLanded(ctx, domain.LandedQuery{
		Industry:     in.Industry,
		Region:       in.Region,
		WorkflowType: in.WorkflowType,
	})
	if err != nil {
		return fail[WhatLandedOut](err)
	}
	out := WhatLandedOut{Angles: make([]LandedAngleOut, 0, len(angles))}
	for _, a := range angles {
		out.Angles = append(out.Angles, LandedAngleOut{PitchAngle: a.PitchAngle, Components: a.Components, Landed: a.Landed, N: a.N})
	}
	return ok(out)
}

// ---- DTO mappers ----

func companyToOut(c *domain.Company) *CompanyOut {
	return &CompanyOut{
		CompanyID: c.ID, CanonicalName: c.CanonicalName, CorporateNumber: c.CorporateNumber,
		Website: c.Website, Prefecture: c.Prefecture, Industry: c.Industry,
		IndustryNorm: c.IndustryNorm, IndustryGroup: c.IndustryGroup, EmployeeCount: c.EmployeeCount,
		Representative: c.Representative, IdentityConfidence: c.IdentityConfidence, Status: c.Status, Gated: c.Gated(),
	}
}

func analysisToOut(a *domain.Analysis) *AnalysisOut {
	return &AnalysisOut{AnalysisID: a.ID, Version: a.Version, Summary: a.Summary, BusinessModel: a.BusinessModel, TechMaturity: a.TechMaturity}
}

func workflowToOut(w domain.Workflow) WorkflowOut {
	return WorkflowOut{WorkflowID: w.ID, Name: w.Name, WorkflowType: w.WorkflowType, Scope: w.Scope, Description: w.Description}
}

func opportunityToOut(o domain.Opportunity) OpportunityOut {
	return OpportunityOut{OpportunityID: o.ID, WorkflowID: o.WorkflowID, Title: o.Title, Impact: o.Impact, Confidence: o.Confidence, Feasibility: o.Feasibility, Priority: o.Priority}
}

func emailToOut(e *domain.OutreachEmail) *EmailOut {
	return &EmailOut{EmailID: e.ID, Version: e.Version, Subject: e.Subject, Body: e.Body, IsTemplate: e.IsTemplate, Status: e.Status}
}

func lessonToOut(l domain.Lesson) LessonOut {
	return LessonOut{
		ScopeIndustry: l.ScopeIndustry, ScopeRegion: l.ScopeRegion, ScopeWorkflowType: l.ScopeWorkflowType,
		Lesson: l.Lesson, Polarity: l.Polarity, SupportCount: l.SupportCount,
	}
}
