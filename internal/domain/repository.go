package domain

import "context"

// Repository is the persistence seam. The store package implements it over
// SQLite; a future Postgres implementation is the only thing that changes.
// All methods take a context for cancellation/timeout.
//
// Logical-vs-system error contract: methods return ErrValidation/ErrNotFound/
// ErrCrossCompany/ErrImmutable (wrapped) for caller-correctable problems, and
// other errors for system failures. The MCP layer maps the former to SetError.
type Repository interface {
	// ---- orient (read) ----
	FindCompany(ctx context.Context, q CompanyProbe) ([]CompanyMatch, error)
	GetResearchBrief(ctx context.Context, companyID string) (*ResearchBrief, error)
	FindSimilarCompanies(ctx context.Context, q SimilarQuery) ([]SimilarCompany, error)
	SearchLessons(ctx context.Context, q LessonQuery) ([]Lesson, error)
	WhatLanded(ctx context.Context, q LandedQuery) ([]LandedAngle, error)

	// ---- D1 ----
	UpsertCompany(ctx context.Context, in UpsertCompany) (UpsertCompanyResult, error)
	SaveFacts(ctx context.Context, companyID string, facts []FactInput) (SaveFactsResult, error)
	SupersedeFact(ctx context.Context, oldFactID string, newFact FactInput) (string, error)
	SaveAnalysis(ctx context.Context, in AnalysisInput) (analysisID string, version int, err error)

	// ---- D2 ----
	// SaveWorkflowOpportunities persists the whole D2 tree in one transaction
	// and returns the server-minted opportunity ids grouped by workflow name.
	SaveWorkflowOpportunities(ctx context.Context, in SaveWorkflowOpps) (SaveWorkflowOppsResult, error)
	ActiveWorkflowTypes(ctx context.Context) ([]WorkflowType, error)

	// ---- D3 ----
	SaveOutreachEmail(ctx context.Context, in OutreachEmailInput) (emailID string, version int, err error)
	GetOutreachEmail(ctx context.Context, companyID string, version int) (*OutreachEmail, error)

	// ---- learning (CLI/human only) ----
	LogInteraction(ctx context.Context, in InteractionInput) (string, error)
	RollUpLessons(ctx context.Context, minSupport int) (int, error)

	// ---- send-time identity (CLI/human only) ----
	SetSenderProfile(ctx context.Context, in SenderProfile) error
	ListSenderProfiles(ctx context.Context) ([]SenderProfile, error)
	GetSenderProfile(ctx context.Context, slug string) (*SenderProfile, error)
	SetPitchKit(ctx context.Context, in PitchKit) error
	ListPitchKits(ctx context.Context) ([]PitchKit, error)
}

// ---- orient request/result types ----

// CompanyProbe is a dedup lookup before creating a company.
type CompanyProbe struct {
	Name            string
	CorporateNumber string
	Domain          string
	Prefecture      string
}

// CompanyMatch is a candidate dedup hit with a heuristic score.
type CompanyMatch struct {
	CompanyID string
	Name      string
	Score     float64
}

// ResearchBrief is the "where am I" one-shot read for a company.
type ResearchBrief struct {
	IsNew              bool
	Company            *Company
	CurrentAnalysis    *Analysis
	Workflows          []Workflow
	Opportunities      []Opportunity
	Solutions          []Solution
	CurrentEmail       *OutreachEmail
	RecentInteractions []Interaction
	RelevantLessons    []Lesson
}

// SimilarQuery filters cross-company orientation.
type SimilarQuery struct {
	Industry     string
	Prefecture   string
	WorkflowType string
	Tags         []string
	Limit        int
}

// SimilarCompany is a past company surfaced for orientation.
type SimilarCompany struct {
	CompanyID       string
	Name            string
	IndustryGroup   string
	TopWorkflowType string
}

// LessonQuery filters lessons_learned recall.
type LessonQuery struct {
	ScopeIndustry     string
	ScopeRegion       string
	ScopeWorkflowType string
	Polarity          string
	Limit             int
}

// LandedQuery filters what-landed aggregation.
type LandedQuery struct {
	Industry     string
	Region       string
	WorkflowType string
}

// LandedAngle is a pitch angle that landed, with support count.
type LandedAngle struct {
	PitchAngle string
	Components []string
	Landed     int
	N          int
}

// ---- D1 request/result types ----

// UpsertCompany is the input to UpsertCompany.
type UpsertCompany struct {
	Name               string
	CorporateNumber    string
	Domain             string
	Prefecture         string
	Industry           string
	IndustryNorm       string
	IndustryGroup      string
	IdentityConfidence float64
	Aliases            []string
	Tags               []TagInput
	Raw                map[string]any
}

// TagInput is a (kind,value) tag to attach to a company.
type TagInput struct {
	Kind  string
	Value string
}

// UpsertCompanyResult reports the resolved company and whether it was gated.
type UpsertCompanyResult struct {
	CompanyID string
	Created   bool
	Gated     bool
}

// FactInput is one sourced fact to persist.
type FactInput struct {
	Category   string
	Claim      string
	Value      string
	SourceURL  string
	SourceKind string
	Confidence float64
	ObservedAt string
}

// SaveFactsResult returns the inserted fact ids in input order, plus per-item
// errors for items that failed validation (partial success).
type SaveFactsResult struct {
	FactIDs    []string // aligned to input; "" for a failed item
	ItemErrors []string // aligned to input; "" for a succeeded item
}

// AnalysisInput is a new analysis version.
type AnalysisInput struct {
	CompanyID     string
	Summary       string
	BusinessModel string
	TechMaturity  string
	Structured    map[string]any
}

// ---- D2 request/result types ----

// SaveWorkflowOpps is the whole D2 tree in one call.
type SaveWorkflowOpps struct {
	CompanyID string
	Workflows []WorkflowInput
}

// WorkflowInput is one workflow with its opportunities.
type WorkflowInput struct {
	Name          string
	WorkflowType  string
	Scope         string
	Description   string
	CurrentState  string
	Opportunities []OpportunityInput
}

// OpportunityInput is one opportunity with its 1:1 solution and evidence.
type OpportunityInput struct {
	Title           string
	Rationale       string
	Impact          int
	Confidence      int
	Feasibility     int
	EvidenceFactIDs []string
	Solution        SolutionInput
}

// SolutionInput is the deliverable for an opportunity.
type SolutionInput struct {
	Headline   string
	Detail     string
	Components []string
	TechStack  []string
	EstEffort  string
}

// SaveWorkflowOppsResult returns server-minted opportunity ids by workflow name
// plus per-workflow item errors (for partial-success reporting).
type SaveWorkflowOppsResult struct {
	OpportunityIDsByWorkflow map[string][]string
	Priorities               map[string]int // opportunity_id -> computed priority
}

// ---- D3 request/result types ----

// OutreachEmailInput is a new email-template version with its grounding.
type OutreachEmailInput struct {
	CompanyID     string
	Subject       string
	Body          string
	Placeholders  []string
	CitedFactIDs  []string
	Language      string
	Tone          string
	AnalysisID    string
	CTAType       string
	CTAMeetingMin int
	PitchKitSlugs []string
	Grounding     []GroundingInput
}

// GroundingInput is one ranked opportunity grounding for an email.
type GroundingInput struct {
	OpportunityID string
	Rank          int
	PitchAngle    string
	BodyAnchor    string // rank=1 must be a verbatim substring of body
}

// ---- learning request types ----

// InteractionInput records a real-world outcome.
type InteractionInput struct {
	CompanyID      string
	EmailID        string
	Kind           string
	Outcome        string
	OccurredAt     string
	Notes          string
	OpportunityIDs []string
	Raw            map[string]any
}
