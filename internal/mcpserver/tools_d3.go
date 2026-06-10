package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

func (s *Server) saveOutreachEmail(ctx context.Context, _ *mcp.CallToolRequest, in SaveOutreachEmailIn) (*mcp.CallToolResult, SaveOutreachEmailOut, error) {
	grounding := make([]domain.GroundingInput, 0, len(in.Grounding))
	for _, g := range in.Grounding {
		grounding = append(grounding, domain.GroundingInput{
			OpportunityID: g.OpportunityID,
			Rank:          g.Rank,
			PitchAngle:    g.PitchAngle,
			BodyAnchor:    g.BodyAnchor,
		})
	}
	id, version, err := s.repo.SaveOutreachEmail(ctx, domain.OutreachEmailInput{
		CompanyID:     in.CompanyID,
		Subject:       in.Subject,
		Body:          in.Body,
		Placeholders:  in.Placeholders,
		CitedFactIDs:  in.CitedFactIDs,
		Language:      in.Language,
		Tone:          in.Tone,
		AnalysisID:    in.AnalysisID,
		CTAType:       in.CTAType,
		CTAMeetingMin: in.CTAMeetingMin,
		PitchKitSlugs: in.PitchKitSlugs,
		Grounding:     grounding,
	})
	if err != nil {
		return fail[SaveOutreachEmailOut](err)
	}
	return ok(SaveOutreachEmailOut{EmailID: id, Version: version})
}

// getRenderedEmail renders the stored template read-only: it loads the email +
// sender_profile, substitutes tokens, and returns the result. It performs NO
// writes and does NOT create a new version (DESIGN.md §6.5, D-E7).
func (s *Server) getRenderedEmail(ctx context.Context, _ *mcp.CallToolRequest, in GetRenderedEmailIn) (*mcp.CallToolResult, GetRenderedEmailOut, error) {
	email, err := s.repo.GetOutreachEmail(ctx, in.CompanyID, in.EmailVersion)
	if err != nil {
		return fail[GetRenderedEmailOut](err)
	}
	sender, err := s.repo.GetSenderProfile(ctx, in.SenderSlug)
	if err != nil {
		if err == domain.ErrNotFound {
			where := "default"
			if in.SenderSlug != "" {
				where = fmt.Sprintf("slug %q", in.SenderSlug)
			}
			return fail[GetRenderedEmailOut](fmt.Errorf("%w: no sender_profile (%s); set one with `sender-profile set`", domain.ErrNotFound, where))
		}
		return fail[GetRenderedEmailOut](err)
	}
	// company_name resolves from the company record.
	brief, err := s.repo.GetResearchBrief(ctx, in.CompanyID)
	companyName := ""
	if err == nil && brief.Company != nil {
		companyName = brief.Company.CanonicalName
	}

	vals := RenderValues{
		SenderOrg:     sender.SenderOrg,
		SenderName:    sender.SenderName,
		SenderTitle:   sender.SenderTitle,
		SenderContact: sender.SenderContact,
		RecipientName: in.Recipient, // empty -> |fallback fires
		CompanyName:   companyName,
	}
	subj, u1 := Render(email.Subject, vals)
	body, u2 := Render(email.Body, vals)
	return ok(GetRenderedEmailOut{Subject: subj, Body: body, Unsubstituted: mergeUnsubstituted(u1, u2)})
}

func mergeUnsubstituted(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range append(a, b...) {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}
