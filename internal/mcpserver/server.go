// Package mcpserver exposes the Repository over MCP tools (go-sdk). It is a thin
// wrapper: handlers validate/marshal and delegate to domain.Repository. Logical
// failures become an IsError CallToolResult (so the model self-corrects); system
// failures are returned as Go errors (DESIGN.md §5).
package mcpserver

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// Options configures which tools are exposed.
type Options struct {
	// WithholdLearningTools hides the human/CLI-only tools (log_interaction,
	// roll_up_lessons, get_rendered_email) from the research agent so it cannot
	// fabricate outcomes or read/forge sender credentials (DESIGN.md §5).
	WithholdLearningTools bool
}

// Server wraps the MCP server plus its backing repository.
type Server struct {
	repo domain.Repository
	mcp  *mcp.Server
	opts Options
}

// New builds a configured MCP server with the appropriate tool set registered.
func New(repo domain.Repository, opts Options) *Server {
	s := &Server{
		repo: repo,
		opts: opts,
		mcp: mcp.NewServer(&mcp.Implementation{
			Name:    "fde-knowledge-engine",
			Title:   "Firm Analysis MCP",
			Version: "0.1.0",
		}, nil),
	}
	s.register()
	return s
}

// Run serves the MCP protocol over stdio until the context is cancelled.
func (s *Server) Run(ctx context.Context) error {
	return s.mcp.Run(ctx, &mcp.StdioTransport{})
}

// MCP exposes the underlying server (used by in-process test transports).
func (s *Server) MCP() *mcp.Server { return s.mcp }

// register adds every tool. Agent-visible tools are always added; learning/
// render tools are added only when not withheld.
func (s *Server) register() {
	// orient (read)
	mcp.AddTool(s.mcp, &mcp.Tool{Name: "find_company", Description: "Dedup probe before creating a company. Returns candidate matches; no writes."}, s.findCompany)
	mcp.AddTool(s.mcp, &mcp.Tool{Name: "get_research_brief", Description: "One-shot 'where am I' read: company + current analysis + workflows + opportunities + current email + recent interactions + relevant lessons. No writes."}, s.getResearchBrief)
	mcp.AddTool(s.mcp, &mcp.Tool{Name: "find_similar_companies", Description: "Cross-company orientation by industry_group/prefecture/workflow_type. Works as a cold-start fallback (analysis-only). No writes."}, s.findSimilar)
	mcp.AddTool(s.mcp, &mcp.Tool{Name: "search_lessons", Description: "Recall generalized cross-company lessons (empty scope = wildcard). No writes."}, s.searchLessons)
	mcp.AddTool(s.mcp, &mcp.Tool{Name: "what_landed", Description: "Lead-pitch angles that landed (positive interactions), to inform the email angle. No writes."}, s.whatLanded)

	// D1
	mcp.AddTool(s.mcp, &mcp.Tool{Name: "upsert_company", Description: "Identify/create the SMB (idempotent two-tier dedup: corporate_number -> website_host -> name+prefecture). identity_confidence<0.70 gates email generation. Returns company_id used by all later calls."}, s.upsertCompany)
	mcp.AddTool(s.mcp, &mcp.Tool{Name: "save_facts", Description: "Batch-write sourced, immutable facts. EVERY fact needs a real source_url (a fact with no source is not a fact). Returns fact_ids in input order; invalid items get a per-item error but valid items still commit."}, s.saveFacts)
	mcp.AddTool(s.mcp, &mcp.Tool{Name: "save_analysis", Description: "Write a new analysis version (objective synthesis; it_digital_signals/tech_maturity live here, not in facts). Previous current version is superseded."}, s.saveAnalysis)
	mcp.AddTool(s.mcp, &mcp.Tool{Name: "save_workflow_opportunities", Description: s.workflowToolDesc()}, s.saveWorkflowOpps)

	// D3
	mcp.AddTool(s.mcp, &mcp.Tool{Name: "save_outreach_email", Description: "Save a versioned outreach-email DRAFT TEMPLATE. The body must keep placeholder tokens ({{sender_org}}/{{sender_name}}/{{sender_title}}/{{recipient_name|ご担当者様}}) and NEVER hardcode real sender/recipient names. Requires non-empty grounding (exactly one rank=1) and non-empty cited_fact_ids; the rank=1 body_anchor must be a verbatim substring of body."}, s.saveOutreachEmail)

	if !s.opts.WithholdLearningTools {
		mcp.AddTool(s.mcp, &mcp.Tool{Name: "get_rendered_email", Description: "Render an email template by substituting sender_profile + recipient. Read-only: never writes, never creates a new version. CLI/human only."}, s.getRenderedEmail)
		mcp.AddTool(s.mcp, &mcp.Tool{Name: "log_interaction", Description: "Record a real-world outreach outcome. CLI/human only."}, s.logInteraction)
		mcp.AddTool(s.mcp, &mcp.Tool{Name: "roll_up_lessons", Description: "Aggregate interactions into generalized lessons_learned. CLI/cron only."}, s.rollUpLessons)
	}
}

// workflowToolDesc injects the current active workflow_type vocabulary into the
// tool description so the agent picks a real code (the schema does not freeze
// the enum — it is an open reference table, §9 D1).
func (s *Server) workflowToolDesc() string {
	base := "Save the WHOLE D2 tree in one call: workflow(s) -> opportunity(ies) (3-axis score 1..5) -> 1:1 solution + evidence(fact ids). " +
		"Every evidence fact must belong to this company. Returns opportunity_ids_by_workflow (use these ids in save_outreach_email grounding). " +
		"Pick the closest workflow_type code; use 'other' only when nothing fits, keeping the real name in 'name'. scope: internal_ops|client_delivered|product_embedded. "
	types, err := s.repo.ActiveWorkflowTypes(context.Background())
	if err != nil || len(types) == 0 {
		return base
	}
	base += "Current workflow_type codes: "
	for i, t := range types {
		if i > 0 {
			base += ", "
		}
		base += t.Code
	}
	return base + "."
}

// ---- error mapping ----

// logicalErr reports whether err is a caller-correctable (logical) failure that
// should become an IsError result rather than a transport error.
func logicalErr(err error) bool {
	return errors.Is(err, domain.ErrValidation) ||
		errors.Is(err, domain.ErrNotFound) ||
		errors.Is(err, domain.ErrCrossCompany) ||
		errors.Is(err, domain.ErrImmutable)
}

// errResult builds an IsError CallToolResult carrying the message so the model
// can read it and self-correct (the SDK's equivalent of res.SetError).
func errResult(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
	}
}

// fail routes an error: logical -> IsError result (nil Go error); system -> Go
// error. Out is returned as the zero value in both cases.
func fail[Out any](err error) (*mcp.CallToolResult, Out, error) {
	var zero Out
	if logicalErr(err) {
		return errResult(err), zero, nil
	}
	return nil, zero, fmt.Errorf("system error: %w", err)
}

// ok wraps a successful structured output. Content is left nil so the SDK
// populates it from the structured Out value.
func ok[Out any](out Out) (*mcp.CallToolResult, Out, error) {
	return nil, out, nil
}
