package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

func (s *Server) logInteraction(ctx context.Context, _ *mcp.CallToolRequest, in LogInteractionIn) (*mcp.CallToolResult, LogInteractionOut, error) {
	id, err := s.repo.LogInteraction(ctx, domain.InteractionInput{
		CompanyID:      in.CompanyID,
		EmailID:        in.EmailID,
		Kind:           in.Kind,
		Outcome:        in.Outcome,
		OccurredAt:     in.OccurredAt,
		Notes:          in.Notes,
		OpportunityIDs: in.OpportunityIDs,
		Raw:            in.Raw,
	})
	if err != nil {
		return fail[LogInteractionOut](err)
	}
	return ok(LogInteractionOut{InteractionID: id})
}

func (s *Server) rollUpLessons(ctx context.Context, _ *mcp.CallToolRequest, in RollUpLessonsIn) (*mcp.CallToolResult, RollUpLessonsOut, error) {
	n, err := s.repo.RollUpLessons(ctx, in.MinSupport)
	if err != nil {
		return fail[RollUpLessonsOut](err)
	}
	return ok(RollUpLessonsOut{LessonsUpserted: n})
}
