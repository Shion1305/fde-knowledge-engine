package cmd

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
	"github.com/shion1305/fde-knowledge-engine/internal/store"
	"github.com/shion1305/fde-knowledge-engine/internal/testsupport"
)

// seedChain builds company → facts → analysis → workflow/opp/solution →
// template email for a uniquely-identified company so the CLI verbs have real
// data. corp/host/name are varied by the caller-supplied seed.
// Returns (companyID, emailID, opportunityID).
func seedChain(t *testing.T, ctx context.Context, repo *store.Repo, corp, host, name string) (string, string, string) {
	t.Helper()
	up, err := repo.UpsertCompany(ctx, domain.UpsertCompany{
		Name: name, CorporateNumber: corp, Domain: host, Prefecture: "神奈川県",
		IndustryGroup: "construction_setsubi", IdentityConfidence: 0.95,
	})
	if err != nil {
		t.Fatal(err)
	}
	fr, err := repo.SaveFacts(ctx, up.CompanyID, []domain.FactInput{
		{Category: "cert", Claim: "横浜型地域貢献企業 認定", SourceURL: host + "/cert"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.SaveAnalysis(ctx, domain.AnalysisInput{CompanyID: up.CompanyID, Summary: "概要"}); err != nil {
		t.Fatal(err)
	}
	wr, err := repo.SaveWorkflowOpportunities(ctx, domain.SaveWorkflowOpps{
		CompanyID: up.CompanyID,
		Workflows: []domain.WorkflowInput{{
			Name: "現場日報整理", WorkflowType: "field_service_dispatch", Description: "手作業整理",
			Opportunities: []domain.OpportunityInput{{
				Title: "日報自動整理", Rationale: "短縮", Impact: 5, Confidence: 4, Feasibility: 4,
				EvidenceFactIDs: []string{fr.FactIDs[0]},
				Solution:        domain.SolutionInput{Headline: "自動整理", Detail: "写真分類"},
			}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	oppID := wr.OpportunityIDsByWorkflow["現場日報整理"][0]
	body := "{{recipient_name|ご担当者様}}\n{{sender_org}}{{sender_title}}の{{sender_name}}と申します。" +
		"貴社の横浜型地域貢献企業の認定を拝見しました。日報自動整理のご提案です。\n{{sender_org}} {{sender_name}}"
	emailID, _, err := repo.SaveOutreachEmail(ctx, domain.OutreachEmailInput{
		CompanyID: up.CompanyID, Subject: "ご提案", Body: body,
		Placeholders: []string{"sender_org", "sender_name", "sender_title", "recipient_name"},
		CitedFactIDs: []string{fr.FactIDs[0]},
		Grounding:    []domain.GroundingInput{{OpportunityID: oppID, Rank: 1, BodyAnchor: "日報自動整理"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return up.CompanyID, emailID, oppID
}

// runCmd executes the root command with args against the given DB, capturing output.
func runCmd(t *testing.T, dsn string, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs(append([]string{"--database-url", dsn}, args...))
	err := root.Execute()
	return buf.String(), err
}

func TestRenderEmailVerb(t *testing.T) {
	ctx := context.Background()
	dbPath := testsupport.SchemaDSN(t)
	db, err := store.Open(ctx, dbPath, store.Options{AutoMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepo(db)
	companyID, _, _ := seedChain(t, ctx, repo, "5555555555555", "https://cli.test", "株式会社CLIテスト造園")
	db.Close() // CLI reopens it

	// Set a sender profile.
	if _, err := runCmd(t, dbPath, "sender-profile", "set", "--slug", "default",
		"--org", "テスト団体", "--name", "山田太郎", "--title", "代表", "--default"); err != nil {
		t.Fatalf("sender-profile set: %v", err)
	}

	// Render with a known recipient.
	out, err := runCmd(t, dbPath, "render-email", "--company", companyID, "--sender", "default", "--recipient", "田中")
	if err != nil {
		t.Fatalf("render-email: %v\n%s", err, out)
	}
	for _, want := range []string{"田中", "テスト団体代表の山田太郎と申します", "日報自動整理"} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "{{") {
		t.Errorf("rendered output still has tokens:\n%s", out)
	}

	// Render WITHOUT recipient -> fallback fires.
	out2, err := runCmd(t, dbPath, "render-email", "--company", companyID, "--sender", "default")
	if err != nil {
		t.Fatalf("render-email (no recipient): %v\n%s", err, out2)
	}
	if !strings.Contains(out2, "ご担当者様") {
		t.Errorf("fallback did not fire:\n%s", out2)
	}

	// Verify render did NOT create a new version or mutate the email.
	db2, _ := store.Open(ctx, dbPath, store.Options{AutoMigrate: false})
	defer db2.Close()
	var version int
	if err := db2.SQL.QueryRowContext(ctx, `SELECT MAX(version) FROM outreach_email WHERE company_id=$1`, companyID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 1 {
		t.Errorf("render must not create a new version; got max version %d", version)
	}
}

func TestRenderEmailMissingSender(t *testing.T) {
	ctx := context.Background()
	dbPath := testsupport.SchemaDSN(t)
	db, _ := store.Open(ctx, dbPath, store.Options{AutoMigrate: true})
	repo := store.NewRepo(db)
	companyID, _, _ := seedChain(t, ctx, repo, "5555555555555", "https://cli.test", "株式会社CLIテスト造園")
	db.Close()

	// No sender profile set -> render-email must fail (non-nil error).
	_, err := runCmd(t, dbPath, "render-email", "--company", companyID)
	if err == nil {
		t.Error("expected render-email to fail with no sender_profile")
	}
}

func TestLearningLoopVerbs(t *testing.T) {
	ctx := context.Background()
	dbPath := testsupport.SchemaDSN(t)
	db, _ := store.Open(ctx, dbPath, store.Options{AutoMigrate: true})
	repo := store.NewRepo(db)

	// Seed 3 DISTINCT companies in the same (industry_group, prefecture) each
	// with a positive interaction on the same lead workflow_type, so roll-up
	// produces a lesson (v_lesson_rollup HAVING n>=3).
	corps := []string{"6000000000001", "6000000000002", "6000000000003"}
	hosts := []string{"https://a.cli.test", "https://b.cli.test", "https://c.cli.test"}
	names := []string{"造園A社", "造園B社", "造園C社"}
	var emails, opps, companies []string
	for i := 0; i < 3; i++ {
		c, e, o := seedChain(t, ctx, repo, corps[i], hosts[i], names[i])
		companies = append(companies, c)
		emails = append(emails, e)
		opps = append(opps, o)
	}
	db.Close()

	// Log a positive interaction for each via the CLI verb.
	for i := range companies {
		out, err := runCmd(t, dbPath, "log-interaction",
			"--company", companies[i], "--email", emails[i],
			"--kind", "won", "--outcome", "positive", "--opportunity", opps[i])
		if err != nil {
			t.Fatalf("log-interaction %d: %v\n%s", i, err, out)
		}
	}

	// Roll up: should upsert at least one lesson.
	out, err := runCmd(t, dbPath, "roll-up-lessons")
	if err != nil {
		t.Fatalf("roll-up-lessons: %v\n%s", err, out)
	}
	if !strings.Contains(out, "lessons upserted:") {
		t.Errorf("unexpected roll-up output: %s", out)
	}

	// Confirm a lesson row exists.
	db2, _ := store.Open(ctx, dbPath, store.Options{AutoMigrate: false})
	defer db2.Close()
	var n int
	db2.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM lessons_learned`).Scan(&n)
	if n < 1 {
		t.Errorf("expected at least one lesson after roll-up, got %d", n)
	}
}
