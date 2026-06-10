package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

func (s *Server) saveWorkflowOpps(ctx context.Context, _ *mcp.CallToolRequest, in SaveWorkflowOppsIn) (*mcp.CallToolResult, SaveWorkflowOppsOut, error) {
	workflows := make([]domain.WorkflowInput, 0, len(in.Workflows))
	for _, w := range in.Workflows {
		opps := make([]domain.OpportunityInput, 0, len(w.Opportunities))
		for _, o := range w.Opportunities {
			opps = append(opps, domain.OpportunityInput{
				Title:           o.Title,
				Rationale:       o.Rationale,
				Impact:          o.Impact,
				Confidence:      o.Confidence,
				Feasibility:     o.Feasibility,
				EvidenceFactIDs: o.EvidenceFactIDs,
				Solution: domain.SolutionInput{
					Headline:   o.Solution.Headline,
					Detail:     o.Solution.Detail,
					Components: o.Solution.Components,
					TechStack:  o.Solution.TechStack,
					EstEffort:  o.Solution.EstEffort,
				},
			})
		}
		workflows = append(workflows, domain.WorkflowInput{
			Name:          w.Name,
			WorkflowType:  w.WorkflowType,
			Scope:         w.Scope,
			Description:   w.Description,
			CurrentState:  w.CurrentState,
			Opportunities: opps,
		})
	}
	res, err := s.repo.SaveWorkflowOpportunities(ctx, domain.SaveWorkflowOpps{
		CompanyID: in.CompanyID,
		Workflows: workflows,
	})
	if err != nil {
		return fail[SaveWorkflowOppsOut](err)
	}
	return ok(SaveWorkflowOppsOut{
		OpportunityIDsByWorkflow: res.OpportunityIDsByWorkflow,
		Priorities:               res.Priorities,
	})
}
