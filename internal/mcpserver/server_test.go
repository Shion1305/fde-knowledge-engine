package mcpserver

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shion1305/fde-knowledge-engine/internal/store"
	"github.com/shion1305/fde-knowledge-engine/internal/testsupport"
)

// connect spins up an in-memory MCP client/server pair backed by a fresh DB
// (its own Postgres schema). Skips when FIRM_TEST_DATABASE_URL is unset.
func connect(t *testing.T, opts Options) (*mcp.ClientSession, context.Context) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, testsupport.SchemaDSN(t), store.Options{AutoMigrate: true})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	srv := New(store.NewRepo(db), opts)
	st, ct := mcp.NewInMemoryTransports()
	if _, err := srv.MCP().Connect(ctx, st, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs, ctx
}

func toolNames(t *testing.T, cs *mcp.ClientSession, ctx context.Context) map[string]bool {
	t.Helper()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	names := map[string]bool{}
	for _, tool := range res.Tools {
		names[tool.Name] = true
	}
	return names
}

// TestToolWithholding verifies the agent tool set excludes the human-only tools.
func TestToolWithholding(t *testing.T) {
	withheld := []string{"get_rendered_email", "log_interaction", "roll_up_lessons"}

	agentCS, ctx := connect(t, Options{WithholdLearningTools: true})
	agent := toolNames(t, agentCS, ctx)
	for _, w := range withheld {
		if agent[w] {
			t.Errorf("agent-mode must NOT expose %q", w)
		}
	}
	// Agent must still have the 9 D1/D2/D3 + orient tools.
	for _, want := range []string{"find_company", "get_research_brief", "find_similar_companies",
		"search_lessons", "what_landed", "upsert_company", "save_facts", "save_analysis",
		"save_workflow_opportunities", "save_outreach_email"} {
		if !agent[want] {
			t.Errorf("agent-mode missing required tool %q", want)
		}
	}
	if len(agent) != 10 {
		t.Errorf("agent-mode tool count = %d, want 10", len(agent))
	}

	cliCS, ctx2 := connect(t, Options{WithholdLearningTools: false})
	cli := toolNames(t, cliCS, ctx2)
	for _, w := range withheld {
		if !cli[w] {
			t.Errorf("cli-mode must expose %q", w)
		}
	}
	if len(cli) != 13 {
		t.Errorf("cli-mode tool count = %d, want 13", len(cli))
	}
}

// callTool calls a tool and returns the result.
func callTool(t *testing.T, cs *mcp.ClientSession, ctx context.Context, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s (transport error): %v", name, err)
	}
	return res
}

// TestRoundTripAndValidation drives the full chain through MCP and confirms
// validation surfaces as IsError (not a transport error).
func TestRoundTripAndValidation(t *testing.T) {
	cs, ctx := connect(t, Options{WithholdLearningTools: true})

	// upsert_company
	up := callTool(t, cs, ctx, "upsert_company", map[string]any{
		"name": "株式会社テスト", "corporate_number": "1234567890123",
		"domain": "https://t.test", "prefecture": "神奈川県",
		"industry_group": "construction_setsubi", "identity_confidence": 0.95,
	})
	if up.IsError {
		t.Fatalf("upsert_company errored: %v", up.Content)
	}
	companyID := structField(t, up, "company_id")

	// save_facts with one sourceless (invalid) item -> partial success, not transport error.
	sf := callTool(t, cs, ctx, "save_facts", map[string]any{
		"company_id": companyID,
		"facts": []map[string]any{
			{"category": "cert", "claim": "横浜型地域貢献企業", "source_url": "https://t.test/cert"},
			{"category": "employee_count", "claim": "30名", "source_url": ""}, // invalid
		},
	})
	if sf.IsError {
		t.Fatalf("save_facts should not be a tool error (partial success): %v", sf.Content)
	}
	factIDs := structFieldSlice(t, sf, "fact_ids")
	if len(factIDs) != 2 || factIDs[0] == "" || factIDs[1] != "" {
		t.Fatalf("expected first fact ok, second empty; got %v", factIDs)
	}

	// save_analysis
	callTool(t, cs, ctx, "save_analysis", map[string]any{"company_id": companyID, "summary": "概要", "tech_maturity": "low"})

	// save_workflow_opportunities
	wo := callTool(t, cs, ctx, "save_workflow_opportunities", map[string]any{
		"company_id": companyID,
		"workflows": []map[string]any{{
			"name": "現場日報整理", "workflow_type": "field_service_dispatch", "description": "手作業整理",
			"opportunities": []map[string]any{{
				"title": "日報自動整理", "rationale": "時間短縮", "impact": 5, "confidence": 4, "feasibility": 4,
				"evidence_fact_ids": []string{factIDs[0]},
				"solution":          map[string]any{"headline": "自動整理", "detail": "写真分類"},
			}},
		}},
	})
	if wo.IsError {
		t.Fatalf("save_workflow_opportunities errored: %v", wo.Content)
	}
	oppMap := structFieldMapSlice(t, wo, "opportunity_ids_by_workflow")
	oppID := oppMap["現場日報整理"][0]

	// save_outreach_email — valid template.
	body := "{{recipient_name|ご担当者様}} {{sender_org}}{{sender_name}} 日報自動整理のご提案"
	se := callTool(t, cs, ctx, "save_outreach_email", map[string]any{
		"company_id": companyID, "subject": "件名", "body": body,
		"placeholders":   []string{"sender_org", "sender_name", "recipient_name"},
		"cited_fact_ids": []string{factIDs[0]},
		"grounding":      []map[string]any{{"opportunity_id": oppID, "rank": 1, "body_anchor": "日報自動整理"}},
	})
	if se.IsError {
		t.Fatalf("save_outreach_email errored: %v", se.Content)
	}

	// Negative cases surface as IsError (model can self-correct), NOT transport errors.
	neg := []struct {
		name string
		args map[string]any
	}{
		{"empty grounding", map[string]any{"company_id": companyID, "subject": "s", "body": body,
			"placeholders": []string{"sender_org", "sender_name", "recipient_name"}, "cited_fact_ids": []string{factIDs[0]}, "grounding": []map[string]any{}}},
		{"hardcoded sender (no tokens)", map[string]any{"company_id": companyID, "subject": "s",
			"body": "ご担当者様 日報自動整理のご提案です", "placeholders": []string{},
			"cited_fact_ids": []string{factIDs[0]}, "grounding": []map[string]any{{"opportunity_id": oppID, "rank": 1}}}},
	}
	for _, n := range neg {
		t.Run(n.name, func(t *testing.T) {
			res := callTool(t, cs, ctx, "save_outreach_email", n.args)
			if !res.IsError {
				t.Errorf("%s should be an IsError result", n.name)
			}
		})
	}
}
