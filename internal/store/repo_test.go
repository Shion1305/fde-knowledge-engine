package store

import (
	"context"
	"errors"
	"testing"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
	"github.com/shion1305/fde-knowledge-engine/internal/testsupport"
)

// newTestRepo opens a fresh migrated DB (its own Postgres schema) and returns a
// Repo. Skips when FIRM_TEST_DATABASE_URL is unset.
func newTestRepo(t *testing.T) (*Repo, context.Context) {
	t.Helper()
	ctx := context.Background()
	dsn := testsupport.SchemaDSN(t)
	db, err := Open(ctx, dsn, Options{AutoMigrate: true})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return NewRepo(db), ctx
}

// seedCompany creates a high-confidence company and returns its id.
func seedCompany(t *testing.T, r *Repo, ctx context.Context, name, corp, domainName, pref string) string {
	t.Helper()
	res, err := r.UpsertCompany(ctx, domain.UpsertCompany{
		Name:               name,
		CorporateNumber:    corp,
		Domain:             domainName,
		Prefecture:         pref,
		Industry:           "造園",
		IndustryNorm:       "造園・緑化工事",
		IndustryGroup:      "construction_setsubi",
		IdentityConfidence: 0.95,
	})
	if err != nil {
		t.Fatalf("upsert company: %v", err)
	}
	return res.CompanyID
}

// TestHappyPath walks the full D1->D2->D3 chain end to end.
func TestHappyPath(t *testing.T) {
	r, ctx := newTestRepo(t)
	companyID := seedCompany(t, r, ctx, "株式会社サンプル造園", "1234567890123", "https://example.test", "神奈川県")

	// D1 facts (sourced).
	fres, err := r.SaveFacts(ctx, companyID, []domain.FactInput{
		{Category: "employee_count", Claim: "従業員 30名", Value: "30", SourceURL: "https://example.test/about"},
		{Category: "representative", Claim: "代表取締役 サンプル太郎", SourceURL: "https://example.test/company"},
		{Category: "cert", Claim: "横浜型地域貢献企業 認定", SourceURL: "https://example.test/cert"},
	})
	if err != nil {
		t.Fatalf("save facts: %v", err)
	}
	for i, id := range fres.FactIDs {
		if id == "" {
			t.Fatalf("fact %d failed: %s", i, fres.ItemErrors[i])
		}
	}

	// representative mirror should have synced.
	c, err := getCompany(ctx, r.db, companyID)
	if err != nil {
		t.Fatal(err)
	}
	if c.EmployeeCount != 30 {
		t.Errorf("employee_count mirror = %d, want 30", c.EmployeeCount)
	}
	if c.Representative != "代表取締役 サンプル太郎" {
		t.Errorf("representative mirror = %q", c.Representative)
	}

	// D1 analysis (two versions, 1-current).
	aID1, v1, err := r.SaveAnalysis(ctx, domain.AnalysisInput{CompanyID: companyID, Summary: "初版", TechMaturity: "low"})
	if err != nil {
		t.Fatalf("save analysis v1: %v", err)
	}
	if v1 != 1 {
		t.Errorf("first version = %d, want 1", v1)
	}
	_, v2, err := r.SaveAnalysis(ctx, domain.AnalysisInput{CompanyID: companyID, Summary: "改訂", TechMaturity: "medium"})
	if err != nil {
		t.Fatalf("save analysis v2: %v", err)
	}
	if v2 != 2 {
		t.Errorf("second version = %d, want 2", v2)
	}
	cur, err := getCurrentAnalysis(ctx, r.db, companyID)
	if err != nil || cur == nil {
		t.Fatalf("get current analysis: %v", err)
	}
	if cur.Version != 2 {
		t.Errorf("current analysis version = %d, want 2", cur.Version)
	}
	_ = aID1

	// D2 workflow + opportunity + solution + evidence.
	wres, err := r.SaveWorkflowOpportunities(ctx, domain.SaveWorkflowOpps{
		CompanyID: companyID,
		Workflows: []domain.WorkflowInput{{
			Name:         "現場日報・写真台帳整理",
			WorkflowType: "field_service_dispatch",
			Scope:        "internal_ops",
			Description:  "現場ごとの日報と写真を手作業で整理している",
			Opportunities: []domain.OpportunityInput{{
				Title:           "日報・写真台帳の自動整理",
				Rationale:       "手作業の整理に時間がかかっている",
				Impact:          5,
				Confidence:      4,
				Feasibility:     4,
				EvidenceFactIDs: []string{fres.FactIDs[2]},
				Solution: domain.SolutionInput{
					Headline:   "写真台帳の自動分類",
					Detail:     "撮影写真を現場・工程ごとに自動分類",
					Components: []string{"画像分類", "台帳生成"},
					EstEffort:  "M",
				},
			}},
		}},
	})
	if err != nil {
		t.Fatalf("save workflow opps: %v", err)
	}
	oppIDs := wres.OpportunityIDsByWorkflow["現場日報・写真台帳整理"]
	if len(oppIDs) != 1 {
		t.Fatalf("expected 1 opportunity, got %d", len(oppIDs))
	}
	oppID := oppIDs[0]
	// priority for (5,4,4) = ((10+4+4)*5)/4 = (18*5)/4 = 90/4 = 22
	if got := wres.Priorities[oppID]; got != 22 {
		t.Errorf("priority = %d, want 22", got)
	}

	// D3 outreach email (template + placeholders + cited facts + grounding).
	body := "{{recipient_name|ご担当者様}}\n突然のご連絡失礼いたします。{{sender_org}}{{sender_title}}の{{sender_name}}と申します。\n" +
		"貴社の「横浜型地域貢献企業」認定を拝見しました。特に日報・写真台帳の自動整理の領域でAIを小さく活用できる余地が大きいと感じています。\n" +
		"{{sender_org}} {{sender_title}} {{sender_name}}"
	emailID, ev, err := r.SaveOutreachEmail(ctx, domain.OutreachEmailInput{
		CompanyID:     companyID,
		Subject:       "AI活用のご提案",
		Body:          body,
		Placeholders:  []string{"sender_org", "sender_name", "sender_title", "recipient_name"},
		CitedFactIDs:  []string{fres.FactIDs[2]},
		CTAType:       "intro_call",
		CTAMeetingMin: 15,
		Grounding: []domain.GroundingInput{
			{OpportunityID: oppID, Rank: 1, PitchAngle: "現場効率化", BodyAnchor: "日報・写真台帳の自動整理"},
		},
	})
	if err != nil {
		t.Fatalf("save email: %v", err)
	}
	if ev != 1 {
		t.Errorf("email version = %d, want 1", ev)
	}

	// Read it back.
	got, err := r.GetOutreachEmail(ctx, companyID, 0)
	if err != nil {
		t.Fatalf("get email: %v", err)
	}
	if got.ID != emailID || !got.IsTemplate || got.Status != "draft" {
		t.Errorf("email roundtrip mismatch: %+v", got)
	}

	// Brief should assemble.
	brief, err := r.GetResearchBrief(ctx, companyID)
	if err != nil {
		t.Fatalf("brief: %v", err)
	}
	if brief.Company == nil || brief.CurrentAnalysis == nil || len(brief.Workflows) != 1 ||
		len(brief.Opportunities) != 1 || brief.CurrentEmail == nil {
		t.Errorf("brief incomplete: %+v", brief)
	}
}

// TestSourcelessFactRejected ensures a fact with empty source_url fails per-item.
func TestSourcelessFactRejected(t *testing.T) {
	r, ctx := newTestRepo(t)
	companyID := seedCompany(t, r, ctx, "テスト社", "", "https://t.test", "東京都")
	res, err := r.SaveFacts(ctx, companyID, []domain.FactInput{
		{Category: "employee_count", Claim: "10名", SourceURL: ""},             // invalid
		{Category: "founding", Claim: "1990年創業", SourceURL: "https://t.test"}, // valid
	})
	if err != nil {
		t.Fatalf("save facts: %v", err)
	}
	if res.FactIDs[0] != "" {
		t.Error("sourceless fact should have failed")
	}
	if res.ItemErrors[0] == "" {
		t.Error("expected per-item error for sourceless fact")
	}
	if res.FactIDs[1] == "" {
		t.Error("valid fact should have committed (partial success)")
	}
}

// TestFactImmutable ensures a content change to a fact is blocked by the trigger.
func TestFactImmutable(t *testing.T) {
	r, ctx := newTestRepo(t)
	companyID := seedCompany(t, r, ctx, "不変社", "", "https://imm.test", "大阪府")
	res, _ := r.SaveFacts(ctx, companyID, []domain.FactInput{
		{Category: "capital", Claim: "資本金1000万円", SourceURL: "https://imm.test"},
	})
	factID := res.FactIDs[0]
	// Direct content UPDATE must be rejected by trg_fact_immutable.
	_, err := r.db.ExecContext(ctx, `UPDATE fact SET claim = '資本金2000万円' WHERE id = $1`, factID)
	if err == nil {
		t.Fatal("expected fact mutation to be rejected by trigger")
	}

	// Supersede is the only allowed path.
	newID, err := r.SupersedeFact(ctx, factID, domain.FactInput{
		Category: "capital", Claim: "資本金2000万円(増資)", SourceURL: "https://imm.test/ir",
	})
	if err != nil {
		t.Fatalf("supersede: %v", err)
	}
	var supBy string
	var oldCurrent bool
	if err := r.db.QueryRowContext(ctx, `SELECT COALESCE(superseded_by,''), is_current FROM fact WHERE id = $1`, factID).
		Scan(&supBy, &oldCurrent); err != nil {
		t.Fatal(err)
	}
	if supBy != newID || oldCurrent {
		t.Errorf("supersede chain wrong: superseded_by=%q is_current=%v", supBy, oldCurrent)
	}
}

// TestCrossCompanyGroundingRejected ensures an email cannot ground on another
// company's opportunity or cite another company's fact.
func TestCrossCompanyGroundingRejected(t *testing.T) {
	r, ctx := newTestRepo(t)
	coA := seedCompany(t, r, ctx, "A社", "1111111111111", "https://a.test", "神奈川県")
	coB := seedCompany(t, r, ctx, "B社", "2222222222222", "https://b.test", "神奈川県")

	// Facts + opportunity belong to A.
	fa, _ := r.SaveFacts(ctx, coA, []domain.FactInput{{Category: "cert", Claim: "ISO", SourceURL: "https://a.test/iso"}})
	wa, err := r.SaveWorkflowOpportunities(ctx, domain.SaveWorkflowOpps{
		CompanyID: coA,
		Workflows: []domain.WorkflowInput{{
			Name: "見積", WorkflowType: "estimating_quoting", Description: "手作業見積",
			Opportunities: []domain.OpportunityInput{{
				Title: "見積自動化", Rationale: "時間短縮", Impact: 4, Confidence: 4, Feasibility: 3,
				EvidenceFactIDs: []string{fa.FactIDs[0]},
				Solution:        domain.SolutionInput{Headline: "見積AI", Detail: "自動見積"},
			}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	aOppID := wa.OpportunityIDsByWorkflow["見積"][0]

	// B's facts.
	fb, _ := r.SaveFacts(ctx, coB, []domain.FactInput{{Category: "cert", Claim: "Pマーク", SourceURL: "https://b.test/p"}})

	body := "{{recipient_name|ご担当者様}} {{sender_org}}{{sender_name}}見積自動化のご提案"

	// B email grounding on A's opportunity -> cross-company rejection.
	_, _, err = r.SaveOutreachEmail(ctx, domain.OutreachEmailInput{
		CompanyID: coB, Subject: "x", Body: body,
		Placeholders: []string{"sender_org", "sender_name", "recipient_name"},
		CitedFactIDs: []string{fb.FactIDs[0]},
		Grounding:    []domain.GroundingInput{{OpportunityID: aOppID, Rank: 1}},
	})
	if !errors.Is(err, domain.ErrCrossCompany) {
		t.Errorf("expected ErrCrossCompany for foreign opportunity, got %v", err)
	}

	// B email citing A's fact -> cross-company rejection (need a B opportunity first).
	wb, _ := r.SaveWorkflowOpportunities(ctx, domain.SaveWorkflowOpps{
		CompanyID: coB,
		Workflows: []domain.WorkflowInput{{
			Name: "請求", WorkflowType: "invoicing_billing", Description: "手作業請求",
			Opportunities: []domain.OpportunityInput{{
				Title: "請求自動化", Rationale: "短縮", Impact: 3, Confidence: 3, Feasibility: 3,
				EvidenceFactIDs: []string{fb.FactIDs[0]},
				Solution:        domain.SolutionInput{Headline: "請求AI", Detail: "自動請求"},
			}},
		}},
	})
	bOppID := wb.OpportunityIDsByWorkflow["請求"][0]
	_, _, err = r.SaveOutreachEmail(ctx, domain.OutreachEmailInput{
		CompanyID: coB, Subject: "x", Body: body,
		Placeholders: []string{"sender_org", "sender_name", "recipient_name"},
		CitedFactIDs: []string{fa.FactIDs[0]}, // A's fact!
		Grounding:    []domain.GroundingInput{{OpportunityID: bOppID, Rank: 1}},
	})
	if !errors.Is(err, domain.ErrCrossCompany) {
		t.Errorf("expected ErrCrossCompany for foreign cited fact, got %v", err)
	}
}

// TestEmailValidation covers token + grounding + anchor validation.
func TestEmailValidation(t *testing.T) {
	r, ctx := newTestRepo(t)
	companyID := seedCompany(t, r, ctx, "検証社", "3333333333333", "https://v.test", "千葉県")
	fa, _ := r.SaveFacts(ctx, companyID, []domain.FactInput{{Category: "cert", Claim: "認定", SourceURL: "https://v.test/c"}})
	wa, _ := r.SaveWorkflowOpportunities(ctx, domain.SaveWorkflowOpps{
		CompanyID: companyID,
		Workflows: []domain.WorkflowInput{{
			Name: "対応", WorkflowType: "inquiry_handling", Description: "問い合わせ対応",
			Opportunities: []domain.OpportunityInput{{
				Title: "一次対応自動化", Rationale: "短縮", Impact: 4, Confidence: 4, Feasibility: 4,
				EvidenceFactIDs: []string{fa.FactIDs[0]},
				Solution:        domain.SolutionInput{Headline: "対応AI", Detail: "自動一次対応"},
			}},
		}},
	})
	oppID := wa.OpportunityIDsByWorkflow["対応"][0]
	goodBody := "{{recipient_name|ご担当者様}} {{sender_org}}{{sender_name}} 一次対応自動化のご提案"

	cases := []struct {
		name string
		in   domain.OutreachEmailInput
		want error
	}{
		{
			name: "empty grounding",
			in: domain.OutreachEmailInput{CompanyID: companyID, Subject: "s", Body: goodBody,
				Placeholders: []string{"sender_org", "sender_name", "recipient_name"},
				CitedFactIDs: []string{fa.FactIDs[0]}, Grounding: nil},
			want: domain.ErrValidation,
		},
		{
			name: "empty cited facts",
			in: domain.OutreachEmailInput{CompanyID: companyID, Subject: "s", Body: goodBody,
				Placeholders: []string{"sender_org", "sender_name", "recipient_name"},
				CitedFactIDs: nil, Grounding: []domain.GroundingInput{{OpportunityID: oppID, Rank: 1}}},
			want: domain.ErrValidation,
		},
		{
			name: "unknown token",
			in: domain.OutreachEmailInput{CompanyID: companyID, Subject: "s",
				Body:         "{{recipient_name}} {{sender_org}}{{sender_name}} {{bogus_token}}",
				Placeholders: []string{"sender_org", "sender_name", "recipient_name"},
				CitedFactIDs: []string{fa.FactIDs[0]}, Grounding: []domain.GroundingInput{{OpportunityID: oppID, Rank: 1}}},
			want: domain.ErrValidation,
		},
		{
			name: "no sender tokens (hardcode guard)",
			in: domain.OutreachEmailInput{CompanyID: companyID, Subject: "s",
				Body:         "ご担当者様 一次対応自動化のご提案です。よろしくお願いします。",
				Placeholders: nil,
				CitedFactIDs: []string{fa.FactIDs[0]}, Grounding: []domain.GroundingInput{{OpportunityID: oppID, Rank: 1}}},
			want: domain.ErrValidation,
		},
		{
			name: "rank=1 anchor not in body",
			in: domain.OutreachEmailInput{CompanyID: companyID, Subject: "s", Body: goodBody,
				Placeholders: []string{"sender_org", "sender_name", "recipient_name"},
				CitedFactIDs: []string{fa.FactIDs[0]},
				Grounding:    []domain.GroundingInput{{OpportunityID: oppID, Rank: 1, BodyAnchor: "本文に存在しない語句"}}},
			want: domain.ErrValidation,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := r.SaveOutreachEmail(ctx, tc.in)
			if !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
		})
	}
}

// TestDedup covers the two-tier dedup order.
func TestDedup(t *testing.T) {
	r, ctx := newTestRepo(t)

	// 1. corporate_number wins: same number, different name -> same company.
	a, _ := r.UpsertCompany(ctx, domain.UpsertCompany{Name: "オリジナル社", CorporateNumber: "9999999999999", Domain: "https://orig.test", Prefecture: "神奈川県", IdentityConfidence: 0.95})
	b, _ := r.UpsertCompany(ctx, domain.UpsertCompany{Name: "改名後の社", CorporateNumber: "9999999999999", Domain: "https://orig.test", Prefecture: "神奈川県", IdentityConfidence: 0.95})
	if a.CompanyID != b.CompanyID {
		t.Error("corporate_number dedup failed")
	}
	if a.Created != true || b.Created != false {
		t.Errorf("created flags: a=%v b=%v", a.Created, b.Created)
	}

	// 2. website_host fallback when no corp number.
	c, _ := r.UpsertCompany(ctx, domain.UpsertCompany{Name: "ホスト社", Domain: "https://host.test/ja", Prefecture: "東京都", IdentityConfidence: 0.9})
	d, _ := r.UpsertCompany(ctx, domain.UpsertCompany{Name: "ホスト社別名", Domain: "http://www.host.test/en", Prefecture: "東京都", IdentityConfidence: 0.9})
	if c.CompanyID != d.CompanyID {
		t.Error("website_host dedup failed")
	}

	// 3. name+prefecture fallback when neither corp nor host.
	e, _ := r.UpsertCompany(ctx, domain.UpsertCompany{Name: "株式会社ローカル", Prefecture: "京都府", IdentityConfidence: 0.9})
	f, _ := r.UpsertCompany(ctx, domain.UpsertCompany{Name: "ローカル", Prefecture: "京都府", IdentityConfidence: 0.9})
	if e.CompanyID != f.CompanyID {
		t.Error("name+prefecture dedup failed (suffix normalization)")
	}
	// Different prefecture -> different company (homonym guard).
	g, _ := r.UpsertCompany(ctx, domain.UpsertCompany{Name: "ローカル", Prefecture: "沖縄県", IdentityConfidence: 0.9})
	if g.CompanyID == e.CompanyID {
		t.Error("homonym in different prefecture should be a distinct company")
	}
}

// TestEmailGate ensures low confidence sets email_gated status.
func TestEmailGate(t *testing.T) {
	r, ctx := newTestRepo(t)
	res, err := r.UpsertCompany(ctx, domain.UpsertCompany{Name: "曖昧社", Prefecture: "北海道", IdentityConfidence: 0.55})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Gated {
		t.Error("expected gated=true for confidence 0.55")
	}
	c, _ := getCompany(ctx, r.db, res.CompanyID)
	if c.Status != "email_gated" {
		t.Errorf("status = %q, want email_gated", c.Status)
	}
}
