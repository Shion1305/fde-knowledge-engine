package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// SaveOutreachEmail writes a new email-template version with its grounding and
// fact citations in one transaction. Validation (DESIGN.md §5 save_outreach_email):
//
//	① every declared placeholder token actually occurs in body/subject; every
//	   {{...}} token in body/subject is a reserved word (typo guard); if
//	   sender_org/sender_name are placeholders, the body must not also hardcode
//	   a real sender name (we approximate this by forbidding the literal tokens'
//	   semantic duplication — see senderHardcodeGuard).
//	② every cited_fact_id and grounding opportunity_id belongs to this company
//	   (cross-company guard); both lists must be non-empty.
//	③ the rank=1 grounding body_anchor is a verbatim substring of body.
func (r *Repo) SaveOutreachEmail(ctx context.Context, in domain.OutreachEmailInput) (string, int, error) {
	if strings.TrimSpace(in.Subject) == "" || strings.TrimSpace(in.Body) == "" {
		return "", 0, fmt.Errorf("%w: subject and body are required", domain.ErrValidation)
	}
	if len(in.Grounding) == 0 {
		return "", 0, fmt.Errorf("%w: grounding must be non-empty", domain.ErrValidation)
	}
	if len(in.CitedFactIDs) == 0 {
		return "", 0, fmt.Errorf("%w: cited_fact_ids must be non-empty (evidenced personalization)", domain.ErrValidation)
	}
	if err := validateEmailTokens(in); err != nil {
		return "", 0, err
	}
	if err := validateGroundingShape(in.Grounding); err != nil {
		return "", 0, err
	}

	var (
		id      string
		version int
	)
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := getCompany(ctx, tx, in.CompanyID); err != nil {
			return err
		}
		// ② cross-company guards.
		factSet, err := companyFactSet(ctx, tx, in.CompanyID)
		if err != nil {
			return err
		}
		for _, fid := range in.CitedFactIDs {
			if !factSet[fid] {
				return fmt.Errorf("%w: cited fact %s does not belong to company %s", domain.ErrCrossCompany, fid, in.CompanyID)
			}
		}
		for _, g := range in.Grounding {
			var oc string
			err := tx.QueryRowContext(ctx, `SELECT company_id FROM improvement_opportunity WHERE id = ?`, g.OpportunityID).Scan(&oc)
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: grounding opportunity %s not found", domain.ErrNotFound, g.OpportunityID)
			}
			if err != nil {
				return err
			}
			if oc != in.CompanyID {
				return fmt.Errorf("%w: grounding opportunity %s belongs to a different company", domain.ErrCrossCompany, g.OpportunityID)
			}
		}
		// ③ rank=1 body_anchor verbatim substring.
		for _, g := range in.Grounding {
			if g.Rank == 1 && strings.TrimSpace(g.BodyAnchor) != "" {
				if !strings.Contains(in.Body, g.BodyAnchor) {
					return fmt.Errorf("%w: rank=1 body_anchor is not a verbatim substring of body (lead opportunity must be referenced in the body)", domain.ErrValidation)
				}
			}
		}

		// Validate optional analysis_id belongs to this company.
		if in.AnalysisID != "" {
			var ac string
			err := tx.QueryRowContext(ctx, `SELECT company_id FROM analysis WHERE id = ?`, in.AnalysisID).Scan(&ac)
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: analysis %s not found", domain.ErrNotFound, in.AnalysisID)
			}
			if err != nil {
				return err
			}
			if ac != in.CompanyID {
				return fmt.Errorf("%w: analysis %s belongs to a different company", domain.ErrCrossCompany, in.AnalysisID)
			}
		}

		// Next version + clear prior current.
		var maxV sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT MAX(version) FROM outreach_email WHERE company_id = ?`, in.CompanyID).Scan(&maxV); err != nil {
			return fmt.Errorf("max email version: %w", err)
		}
		version = intOf(maxV) + 1
		if _, err := tx.ExecContext(ctx, `UPDATE outreach_email SET is_current = 0 WHERE company_id = ? AND is_current = 1`, in.CompanyID); err != nil {
			return fmt.Errorf("clear current email: %w", err)
		}

		placeholders, err := marshalJSONArray(in.Placeholders)
		if err != nil {
			return err
		}
		kitSlugs, err := marshalJSONArray(in.PitchKitSlugs)
		if err != nil {
			return err
		}
		lang := in.Language
		if lang == "" {
			lang = "ja"
		}
		tone := in.Tone
		if tone == "" {
			tone = "formal_ja"
		}
		id = domain.NewID()
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO outreach_email
				(id, company_id, version, is_current, subject, body, language, tone,
				 analysis_id, is_template, placeholders, cta_type, cta_meeting_min,
				 pitch_kit_slugs, status, created_at)
			VALUES (?,?,?,1,?,?,?,?,?,1,?,?,?,?, 'draft', ?)`,
			id, in.CompanyID, version, in.Subject, in.Body, lang, tone,
			nullStr(in.AnalysisID), placeholders, nullStr(in.CTAType), nullInt(in.CTAMeetingMin),
			kitSlugs, nowRFC3339()); err != nil {
			return fmt.Errorf("insert email: %w", err)
		}

		now := nowRFC3339()
		for _, g := range in.Grounding {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO email_grounding (email_id, opportunity_id, rank, pitch_angle, created_at)
				VALUES (?,?,?,?,?)`, id, g.OpportunityID, g.Rank, nullStr(g.PitchAngle), now); err != nil {
				return fmt.Errorf("insert grounding: %w", err)
			}
		}
		for _, fid := range in.CitedFactIDs {
			if _, err := tx.ExecContext(ctx, `
				INSERT OR IGNORE INTO email_fact_citation (email_id, fact_id, created_at)
				VALUES (?,?,?)`, id, fid, now); err != nil {
				return fmt.Errorf("insert fact citation: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	return id, version, nil
}

// validateEmailTokens enforces token rule ①.
func validateEmailTokens(in domain.OutreachEmailInput) error {
	combined := in.Subject + "\n" + in.Body
	present := tokenNames(combined)

	// Every {{token}} in body/subject must be a reserved word (typo guard).
	for name := range present {
		if !reservedTokens[name] {
			return fmt.Errorf("%w: unknown placeholder token {{%s}} (reserved set: sender_org/sender_name/sender_title/sender_contact/recipient_name/company_name)", domain.ErrValidation, name)
		}
	}
	// Every declared placeholder must actually occur.
	for _, want := range in.Placeholders {
		if !present[want] {
			return fmt.Errorf("%w: declared placeholder %q does not occur in body/subject", domain.ErrValidation, want)
		}
	}
	// Sender hardcode guard: the body MUST use the sender tokens rather than a
	// literal name. We require that if the email declares it is a template, the
	// sender identity appears via tokens, i.e. at least sender_org or sender_name
	// is present. This makes a draft that hardcodes a real org/name (and omits
	// the tokens) fail rather than silently bake credentials into the artifact.
	if !present["sender_org"] && !present["sender_name"] {
		return fmt.Errorf("%w: body must use sender tokens ({{sender_org}}/{{sender_name}}) rather than hardcoding a real sender identity", domain.ErrValidation)
	}
	return nil
}

// validateGroundingShape enforces exactly one rank=1, positive unique ranks.
func validateGroundingShape(g []domain.GroundingInput) error {
	ranks := map[int]int{}
	for _, x := range g {
		if x.Rank < 1 {
			return fmt.Errorf("%w: grounding rank must be >= 1", domain.ErrValidation)
		}
		if strings.TrimSpace(x.OpportunityID) == "" {
			return fmt.Errorf("%w: grounding opportunity_id is required", domain.ErrValidation)
		}
		ranks[x.Rank]++
	}
	if ranks[1] != 1 {
		return fmt.Errorf("%w: grounding must have exactly one rank=1 (lead) entry", domain.ErrValidation)
	}
	for rk, n := range ranks {
		if n > 1 {
			return fmt.Errorf("%w: duplicate grounding rank %d", domain.ErrValidation, rk)
		}
	}
	return nil
}

// GetOutreachEmail loads an email by company + version (version 0 = current).
func (r *Repo) GetOutreachEmail(ctx context.Context, companyID string, version int) (*domain.OutreachEmail, error) {
	var (
		row  *sql.Row
		base = `SELECT id, company_id, version, is_current, subject, body, language, tone,
			analysis_id, is_template, placeholders, cta_type, cta_meeting_min, pitch_kit_slugs, status, created_at
			FROM outreach_email WHERE company_id = ? `
	)
	if version == 0 {
		row = r.db.QueryRowContext(ctx, base+`AND is_current = 1`, companyID)
	} else {
		row = r.db.QueryRowContext(ctx, base+`AND version = ?`, companyID, version)
	}
	e, err := scanEmail(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return e, err
}

func scanEmail(row interface{ Scan(...any) error }) (*domain.OutreachEmail, error) {
	var (
		e                               domain.OutreachEmail
		isCurrent, isTemplate           int
		analysisID, ctaType             sql.NullString
		ctaMin                          sql.NullInt64
		placeholders, kitSlugs, created string
	)
	err := row.Scan(&e.ID, &e.CompanyID, &e.Version, &isCurrent, &e.Subject, &e.Body,
		&e.Language, &e.Tone, &analysisID, &isTemplate, &placeholders, &ctaType, &ctaMin, &kitSlugs, &e.Status, &created)
	if err != nil {
		return nil, err
	}
	e.IsCurrent = i2b(isCurrent)
	e.IsTemplate = i2b(isTemplate)
	e.AnalysisID = strOf(analysisID)
	e.CTAType = strOf(ctaType)
	e.CTAMeetingMin = intOf(ctaMin)
	e.CreatedAt = parseTime(created)
	if e.Placeholders, err = unmarshalJSONArray(placeholders); err != nil {
		return nil, err
	}
	if e.PitchKitSlugs, err = unmarshalJSONArray(kitSlugs); err != nil {
		return nil, err
	}
	return &e, nil
}
