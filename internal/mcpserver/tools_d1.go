package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

func (s *Server) upsertCompany(ctx context.Context, _ *mcp.CallToolRequest, in UpsertCompanyIn) (*mcp.CallToolResult, UpsertCompanyOut, error) {
	tags := make([]domain.TagInput, 0, len(in.Tags))
	for _, t := range in.Tags {
		tags = append(tags, domain.TagInput{Kind: t.Kind, Value: t.Value})
	}
	res, err := s.repo.UpsertCompany(ctx, domain.UpsertCompany{
		Name:               in.Name,
		CorporateNumber:    in.CorporateNumber,
		Domain:             in.Domain,
		Prefecture:         in.Prefecture,
		Industry:           in.Industry,
		IndustryNorm:       in.IndustryNorm,
		IndustryGroup:      in.IndustryGroup,
		IdentityConfidence: in.IdentityConfidence,
		Aliases:            in.Aliases,
		Tags:               tags,
		Raw:                in.Raw,
	})
	if err != nil {
		return fail[UpsertCompanyOut](err)
	}
	return ok(UpsertCompanyOut{CompanyID: res.CompanyID, Created: res.Created, Gated: res.Gated})
}

func (s *Server) saveFacts(ctx context.Context, _ *mcp.CallToolRequest, in SaveFactsIn) (*mcp.CallToolResult, SaveFactsOut, error) {
	facts := make([]domain.FactInput, 0, len(in.Facts))
	for _, f := range in.Facts {
		facts = append(facts, domain.FactInput{
			Category:   f.Category,
			Claim:      f.Claim,
			Value:      f.Value,
			SourceURL:  f.SourceURL,
			SourceKind: f.SourceKind,
			Confidence: f.Confidence,
			ObservedAt: f.ObservedAt,
		})
	}
	res, err := s.repo.SaveFacts(ctx, in.CompanyID, facts)
	if err != nil {
		return fail[SaveFactsOut](err)
	}
	// Surface per-item errors only when at least one occurred.
	out := SaveFactsOut{FactIDs: res.FactIDs}
	for _, e := range res.ItemErrors {
		if e != "" {
			out.ItemErrors = res.ItemErrors
			break
		}
	}
	return ok(out)
}

func (s *Server) saveAnalysis(ctx context.Context, _ *mcp.CallToolRequest, in SaveAnalysisIn) (*mcp.CallToolResult, SaveAnalysisOut, error) {
	id, version, err := s.repo.SaveAnalysis(ctx, domain.AnalysisInput{
		CompanyID:     in.CompanyID,
		Summary:       in.Summary,
		BusinessModel: in.BusinessModel,
		TechMaturity:  in.TechMaturity,
		Structured:    in.Structured,
	})
	if err != nil {
		return fail[SaveAnalysisOut](err)
	}
	return ok(SaveAnalysisOut{AnalysisID: id, Version: version})
}
