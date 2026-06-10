package mcpserver

// MCP tool In/Out structs. NOTE on schema derivation (jsonschema-go v0.4.x):
// the `jsonschema` tag is used ONLY as the property DESCRIPTION (it is not a
// constraint DSL), and a field is REQUIRED iff its `json` tag lacks
// omitempty/omitzero. So: required inputs omit `,omitempty`; optional inputs
// include it. Value constraints (minItems, enum, 1..5 ranges, cross-company
// guards) are enforced in the handlers/repository, per DESIGN.md §3/§5.

// ---- orient (read) ----

type FindCompanyIn struct {
	Name            string `json:"name" jsonschema:"the company name to probe for existing records"`
	CorporateNumber string `json:"corporate_number,omitempty" jsonschema:"13-digit NTA corporate number if known"`
	Domain          string `json:"domain,omitempty" jsonschema:"company website or domain if known"`
	Prefecture      string `json:"prefecture,omitempty" jsonschema:"prefecture to disambiguate homonyms"`
}

type CompanyMatchOut struct {
	CompanyID string  `json:"company_id"`
	Name      string  `json:"name"`
	Score     float64 `json:"score"`
}

type FindCompanyOut struct {
	Matches []CompanyMatchOut `json:"matches"`
}

type GetResearchBriefIn struct {
	CompanyID string `json:"company_id,omitempty" jsonschema:"an existing company id (from find_company/upsert_company)"`
}

type GetResearchBriefOut struct {
	IsNew              bool             `json:"is_new"`
	Company            *CompanyOut      `json:"company,omitempty"`
	CurrentAnalysis    *AnalysisOut     `json:"current_analysis,omitempty"`
	Workflows          []WorkflowOut    `json:"workflows,omitempty"`
	Opportunities      []OpportunityOut `json:"opportunities,omitempty"`
	CurrentEmail       *EmailOut        `json:"current_email,omitempty"`
	RecentInteractions []InteractionOut `json:"recent_interactions,omitempty"`
	RelevantLessons    []LessonOut      `json:"relevant_lessons,omitempty"`
}

type FindSimilarIn struct {
	Industry     string   `json:"industry,omitempty" jsonschema:"industry_group enum value"`
	Prefecture   string   `json:"prefecture,omitempty"`
	WorkflowType string   `json:"workflow_type,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Limit        int      `json:"limit,omitempty"`
}

type SimilarCompanyOut struct {
	CompanyID       string `json:"company_id"`
	Name            string `json:"name"`
	IndustryGroup   string `json:"industry_group"`
	TopWorkflowType string `json:"top_workflow_type"`
}

type FindSimilarOut struct {
	Companies []SimilarCompanyOut `json:"companies"`
}

type SearchLessonsIn struct {
	ScopeIndustry     string `json:"scope_industry,omitempty"`
	ScopeRegion       string `json:"scope_region,omitempty"`
	ScopeWorkflowType string `json:"scope_workflow_type,omitempty"`
	Polarity          string `json:"polarity,omitempty" jsonschema:"what_landed|what_failed|neutral"`
	Limit             int    `json:"limit,omitempty"`
}

type LessonOut struct {
	ScopeIndustry     string `json:"scope_industry,omitempty"`
	ScopeRegion       string `json:"scope_region,omitempty"`
	ScopeWorkflowType string `json:"scope_workflow_type,omitempty"`
	Lesson            string `json:"lesson"`
	Polarity          string `json:"polarity"`
	SupportCount      int    `json:"support_count"`
}

type SearchLessonsOut struct {
	Lessons []LessonOut `json:"lessons"`
}

type WhatLandedIn struct {
	Industry     string `json:"industry,omitempty"`
	Region       string `json:"region,omitempty"`
	WorkflowType string `json:"workflow_type,omitempty"`
}

type LandedAngleOut struct {
	PitchAngle string   `json:"pitch_angle"`
	Components []string `json:"components,omitempty"`
	Landed     int      `json:"landed"`
	N          int      `json:"n"`
}

type WhatLandedOut struct {
	Angles []LandedAngleOut `json:"angles"`
}

// ---- shared read DTOs ----

type CompanyOut struct {
	CompanyID          string  `json:"company_id"`
	CanonicalName      string  `json:"canonical_name"`
	CorporateNumber    string  `json:"corporate_number,omitempty"`
	Website            string  `json:"website,omitempty"`
	Prefecture         string  `json:"prefecture,omitempty"`
	Industry           string  `json:"industry,omitempty"`
	IndustryNorm       string  `json:"industry_norm,omitempty"`
	IndustryGroup      string  `json:"industry_group,omitempty"`
	EmployeeCount      int     `json:"employee_count,omitempty"`
	Representative     string  `json:"representative,omitempty"`
	IdentityConfidence float64 `json:"identity_confidence"`
	Status             string  `json:"status"`
	Gated              bool    `json:"gated"`
}

type AnalysisOut struct {
	AnalysisID    string `json:"analysis_id"`
	Version       int    `json:"version"`
	Summary       string `json:"summary"`
	BusinessModel string `json:"business_model,omitempty"`
	TechMaturity  string `json:"tech_maturity,omitempty"`
}

type WorkflowOut struct {
	WorkflowID   string `json:"workflow_id"`
	Name         string `json:"name"`
	WorkflowType string `json:"workflow_type"`
	Scope        string `json:"scope"`
	Description  string `json:"description"`
}

type OpportunityOut struct {
	OpportunityID string `json:"opportunity_id"`
	WorkflowID    string `json:"workflow_id"`
	Title         string `json:"title"`
	Impact        int    `json:"impact"`
	Confidence    int    `json:"confidence"`
	Feasibility   int    `json:"feasibility"`
	Priority      int    `json:"priority"`
}

type EmailOut struct {
	EmailID    string `json:"email_id"`
	Version    int    `json:"version"`
	Subject    string `json:"subject"`
	Body       string `json:"body"`
	IsTemplate bool   `json:"is_template"`
	Status     string `json:"status"`
}

type InteractionOut struct {
	InteractionID string `json:"interaction_id"`
	Kind          string `json:"kind"`
	Outcome       string `json:"outcome"`
	OccurredAt    string `json:"occurred_at"`
}

// ---- D1 ----

type UpsertCompanyIn struct {
	Name               string         `json:"name" jsonschema:"the company's name (required)"`
	CorporateNumber    string         `json:"corporate_number,omitempty" jsonschema:"13-digit NTA number if found"`
	Domain             string         `json:"domain,omitempty" jsonschema:"official website URL if found"`
	Prefecture         string         `json:"prefecture,omitempty"`
	Industry           string         `json:"industry,omitempty"`
	IndustryNorm       string         `json:"industry_norm,omitempty" jsonschema:"free-text fine-grained industry"`
	IndustryGroup      string         `json:"industry_group,omitempty" jsonschema:"coarse industry_group enum for aggregation"`
	IdentityConfidence float64        `json:"identity_confidence" jsonschema:"0..1; be honest; below 0.70 gates email generation (required)"`
	Aliases            []string       `json:"aliases,omitempty"`
	Tags               []TagInputDTO  `json:"tags,omitempty"`
	Raw                map[string]any `json:"raw,omitempty" jsonschema:"sub_industry/description/products/phone/email/social_media/it_digital_signals/identity_notes etc."`
}

type TagInputDTO struct {
	Kind  string `json:"kind" jsonschema:"industry|region|signal|tech|size|theme"`
	Value string `json:"value"`
}

type UpsertCompanyOut struct {
	CompanyID string `json:"company_id"`
	Created   bool   `json:"created"`
	Gated     bool   `json:"gated"`
}

type FactInputDTO struct {
	Category   string  `json:"category" jsonschema:"employee_count|capital|revenue|cert|license|qualification|equipment|customer|representative|recruiting|founding|gov_program|other (required)"`
	Claim      string  `json:"claim" jsonschema:"the objective claim (required)"`
	Value      string  `json:"value,omitempty" jsonschema:"optional normalized value; may be JSON for license/gov_program"`
	SourceURL  string  `json:"source_url" jsonschema:"the real URL where this was observed; NEVER fabricate (required)"`
	SourceKind string  `json:"source_kind,omitempty" jsonschema:"web|doc|registry|filing|social|interview|observation|manual"`
	Confidence float64 `json:"confidence,omitempty" jsonschema:"0..1"`
	ObservedAt string  `json:"observed_at,omitempty" jsonschema:"as-of date for volatile attributes"`
}

type SaveFactsIn struct {
	CompanyID string         `json:"company_id" jsonschema:"the company id (required)"`
	Facts     []FactInputDTO `json:"facts" jsonschema:"at least one sourced fact (required)"`
}

type SaveFactsOut struct {
	FactIDs    []string `json:"fact_ids"`
	ItemErrors []string `json:"item_errors,omitempty"`
}

type SaveAnalysisIn struct {
	CompanyID     string         `json:"company_id" jsonschema:"the company id (required)"`
	Summary       string         `json:"summary" jsonschema:"objective synthesis summary (required)"`
	BusinessModel string         `json:"business_model,omitempty"`
	TechMaturity  string         `json:"tech_maturity,omitempty" jsonschema:"low|medium|high|unknown (it_digital_signals lives here)"`
	Structured    map[string]any `json:"structured,omitempty"`
}

type SaveAnalysisOut struct {
	AnalysisID string `json:"analysis_id"`
	Version    int    `json:"version"`
}

// ---- D2 ----

type SolutionInputDTO struct {
	Headline   string   `json:"headline" jsonschema:"what we build/provide (required)"`
	Detail     string   `json:"detail" jsonschema:"solution detail (required)"`
	Components []string `json:"components,omitempty"`
	TechStack  []string `json:"tech_stack,omitempty"`
	EstEffort  string   `json:"est_effort,omitempty" jsonschema:"S|M|L|XL"`
}

type OpportunityInputDTO struct {
	Title           string           `json:"title" jsonschema:"opportunity title (required)"`
	Rationale       string           `json:"rationale" jsonschema:"why this is an opportunity (required)"`
	Impact          int              `json:"impact" jsonschema:"1..5 work-reduction effect (required)"`
	Confidence      int              `json:"confidence" jsonschema:"1..5 confidence the gap is real (required)"`
	Feasibility     int              `json:"feasibility" jsonschema:"1..5 FDE implementation realism (required)"`
	EvidenceFactIDs []string         `json:"evidence_fact_ids" jsonschema:"fact ids returned by save_facts; at least one (required)"`
	Solution        SolutionInputDTO `json:"solution" jsonschema:"the 1:1 proposed solution (required)"`
}

type WorkflowInputDTO struct {
	Name          string                `json:"name" jsonschema:"free-text workflow name e.g. 見積もり作成 (required)"`
	WorkflowType  string                `json:"workflow_type" jsonschema:"a workflow_type code (see tool description for the current vocabulary) (required)"`
	Scope         string                `json:"scope,omitempty" jsonschema:"internal_ops|client_delivered|product_embedded"`
	Description   string                `json:"description" jsonschema:"the workflow as-is (required)"`
	CurrentState  string                `json:"current_state,omitempty"`
	Opportunities []OpportunityInputDTO `json:"opportunities" jsonschema:"1-3 AI-improvement opportunities (required)"`
}

type SaveWorkflowOppsIn struct {
	CompanyID string             `json:"company_id" jsonschema:"the company id (required)"`
	Workflows []WorkflowInputDTO `json:"workflows" jsonschema:"the whole D2 tree; at least one workflow (required)"`
}

type SaveWorkflowOppsOut struct {
	OpportunityIDsByWorkflow map[string][]string `json:"opportunity_ids_by_workflow"`
	Priorities               map[string]int      `json:"priorities"`
}

// ---- D3 ----

type GroundingInputDTO struct {
	OpportunityID string `json:"opportunity_id" jsonschema:"an opportunity id returned by save_workflow_opportunities (required)"`
	Rank          int    `json:"rank" jsonschema:"rank 1 is the lead pitch; exactly one entry must have rank 1 (required)"`
	PitchAngle    string `json:"pitch_angle,omitempty"`
	BodyAnchor    string `json:"body_anchor,omitempty" jsonschema:"for rank=1: a verbatim substring of body referencing this opportunity"`
}

type SaveOutreachEmailIn struct {
	CompanyID     string              `json:"company_id" jsonschema:"the company id (required)"`
	Subject       string              `json:"subject" jsonschema:"email subject (required)"`
	Body          string              `json:"body" jsonschema:"body with placeholder tokens; NEVER hardcode real sender/recipient names (required)"`
	Placeholders  []string            `json:"placeholders" jsonschema:"token names present in body e.g. [sender_org,sender_name,sender_title,recipient_name] (required)"`
	CitedFactIDs  []string            `json:"cited_fact_ids" jsonschema:"fact ids the body's company descriptor cites; at least one (required)"`
	Language      string              `json:"language,omitempty" jsonschema:"ja|en"`
	Tone          string              `json:"tone,omitempty" jsonschema:"formal_ja|casual_ja|formal_en|casual_en"`
	AnalysisID    string              `json:"analysis_id,omitempty"`
	CTAType       string              `json:"cta_type,omitempty" jsonschema:"intro_call|meeting|demo|reply|info_packet"`
	CTAMeetingMin int                 `json:"cta_meeting_min,omitempty" jsonschema:"5..120"`
	PitchKitSlugs []string            `json:"pitch_kit_slugs,omitempty"`
	Grounding     []GroundingInputDTO `json:"grounding" jsonschema:"ranked opportunity grounding; at least one with exactly one rank=1 (required)"`
}

type SaveOutreachEmailOut struct {
	EmailID string `json:"email_id"`
	Version int    `json:"version"`
}

// ---- render (CLI/human only) ----

type GetRenderedEmailIn struct {
	CompanyID    string `json:"company_id" jsonschema:"the company id (required)"`
	SenderSlug   string `json:"sender_slug,omitempty" jsonschema:"sender_profile slug; empty=default profile"`
	Recipient    string `json:"recipient,omitempty" jsonschema:"recipient name; empty triggers the |ご担当者様 fallback"`
	EmailVersion int    `json:"email_version,omitempty" jsonschema:"version number; 0 means the current version"`
}

type GetRenderedEmailOut struct {
	Subject       string   `json:"subject"`
	Body          string   `json:"body"`
	Unsubstituted []string `json:"unsubstituted,omitempty"`
}

// ---- learning (CLI/human only) ----

type LogInteractionIn struct {
	CompanyID      string         `json:"company_id" jsonschema:"the company id (required)"`
	EmailID        string         `json:"email_id,omitempty"`
	Kind           string         `json:"kind" jsonschema:"sent|opened|replied|meeting|call|won|lost|no_response (required)"`
	Outcome        string         `json:"outcome" jsonschema:"pending|positive|neutral|negative (required)"`
	OccurredAt     string         `json:"occurred_at,omitempty" jsonschema:"RFC3339; empty=now"`
	Notes          string         `json:"notes,omitempty"`
	OpportunityIDs []string       `json:"opportunity_ids,omitempty"`
	Raw            map[string]any `json:"raw,omitempty"`
}

type LogInteractionOut struct {
	InteractionID string `json:"interaction_id"`
}

type RollUpLessonsIn struct {
	MinSupport int `json:"min_support,omitempty" jsonschema:"minimum support count; default 3"`
}

type RollUpLessonsOut struct {
	LessonsUpserted int `json:"lessons_upserted"`
}
