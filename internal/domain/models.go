// Package domain holds pure types and repository interfaces. It imports neither
// SQL nor the MCP SDK, so the persistence backend (SQLite today, Postgres
// later) and the transport (MCP tools, CLI) are both seams above it.
package domain

import "time"

// ---- core: company ----

// Company is a prospect SMB and the dedup anchor. The dedup order is
// corporate_number → website_host → (name_norm, prefecture) (DESIGN.md §2).
type Company struct {
	ID                 string
	QueryName          string // raw free-text query string
	CanonicalName      string // resolved official name
	NameNorm           string // 株式会社 etc. stripped + normalized (fallback dedup)
	CorporateNumber    string // 13-digit NTA number; UNIQUE but nullable
	Website            string
	WebsiteHost        string // registrable-domain normalized; intermediate dedup key
	Prefecture         string
	AddressHQ          string
	Industry           string // raw industry text
	IndustryNorm       string // free-text fine-grained industry (NOT an enum)
	IndustryGroup      string // coarse closed enum; stable JOIN key for rollup/lessons
	FoundedYear        int    // 0 = unknown
	ParentCompanyID    string
	EntityRole         string // operating|holding|subsidiary|branch|unknown
	ListingStatus      string // private|listed|third_sector|subsidiary_of_listed|unknown
	Ticker             string
	EmployeeCount      int    // representative mirror; 0 = unknown
	Representative     string // representative mirror; "" = undisclosed
	Identified         bool
	IdentityConfidence float64 // <0.70 gates email generation
	Status             string  // researched|email_gated|ready|contacted|archived
	Aliases            []string
	Raw                map[string]any // sub_industry/desc/products/phone/email/...
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// Gated reports whether the company's identity confidence is below the email
// generation threshold (DESIGN.md §1, §2: <0.70 → email_gated).
func (c Company) Gated() bool { return c.IdentityConfidence < EmailGateThreshold }

// EmailGateThreshold is the identity_confidence below which outreach email
// generation is gated pending human identification.
const EmailGateThreshold = 0.70

// CompanyLocation is a non-HQ site (branch/plant/service area/overseas).
type CompanyLocation struct {
	ID         string
	CompanyID  string
	Kind       string // hq|branch|plant|service_area|overseas
	Prefecture string
	Address    string
	Note       string
	CreatedAt  time.Time
}

// CompanyTag links a company to a controlled-vocabulary tag.
type Tag struct {
	ID    string
	Kind  string // industry|region|signal|tech|size|theme
	Value string
}

// ---- D1: fact / analysis ----

// Fact is an immutable, append-only, sourced atomic claim. A fact with no
// source_url cannot be inserted (schema CHECK). Corrections append a new fact
// and set SupersededBy on the old one.
type Fact struct {
	ID           string
	CompanyID    string
	Category     string // employee_count|capital|revenue|cert|license|qualification|equipment|customer|representative|recruiting|founding|gov_program|other
	Claim        string
	Value        string // optional normalized value (may be JSON)
	SourceURL    string // NOT NULL, non-empty (schema-enforced)
	SourceKind   string // web|doc|registry|filing|social|interview|observation|manual
	Confidence   float64
	ObservedAt   string // as-of timestamp string (free-form; nullable)
	SupersededBy string
	IsCurrent    bool
	CreatedAt    time.Time
}

// Analysis is a versioned, AI-authored interpretation built atop facts. Exactly
// one row per company is is_current (partial unique index).
type Analysis struct {
	ID            string
	CompanyID     string
	Version       int
	IsCurrent     bool
	Summary       string
	BusinessModel string
	TechMaturity  string // low|medium|high|unknown (it_digital_signals lives here, not in facts)
	Structured    map[string]any
	CreatedAt     time.Time
}

// ---- D2: workflow / opportunity / solution / evidence ----

// WorkflowType is a reference-table row (open vocabulary; added by seed-insert).
type WorkflowType struct {
	Code     string
	Label    string
	WFGroup  string // ops|sales|production|service|compliance|media|other
	IsActive bool
}

// Workflow is an independent business process. workflow_type is the
// cross-company JOIN key; scope distinguishes internal vs client-delivered vs
// product-embedded (DESIGN.md §2.5 Cluster A).
type Workflow struct {
	ID           string
	CompanyID    string
	Name         string
	NameNorm     string
	WorkflowType string // FK to workflow_type.code (handler validates is_active)
	Scope        string // internal_ops|client_delivered|product_embedded
	Description  string
	CurrentState string
	IsActive     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Opportunity is an AI-improvement hypothesis for one workflow, scored on three
// axes (1..5). Priority is a STORED generated column derived from the axes.
type Opportunity struct {
	ID          string
	WorkflowID  string
	CompanyID   string // denormalized for cross-company ranking
	Title       string
	Rationale   string
	Impact      int    // 1..5: work-reduction effect
	Confidence  int    // 1..5: confidence the gap is real (evidence strength)
	Feasibility int    // 1..5: FDE implementation realism for an SMB
	Priority    int    // generated: ((impact*2 + confidence + feasibility) * 5) / 4
	Status      string // proposed|pitched|validated|won|rejected
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Solution is the deliverable for an opportunity (1:1, own table).
type Solution struct {
	ID            string
	OpportunityID string
	Headline      string
	Detail        string
	Components    []string
	TechStack     []string
	EstEffort     string // S|M|L|XL (optional)
	CreatedAt     time.Time
}

// Evidence links an opportunity to a sourced fact (M:N).
type Evidence struct {
	OpportunityID string
	FactID        string
	Note          string
	CreatedAt     time.Time
}

// ---- D3: outreach_email / grounding / citation ----

// OutreachEmail is the first-class email DRAFT artifact. The body is a reusable
// TEMPLATE: sender/recipient stay as {{tokens}}; render substitutes at send
// time. Versioned, exactly one is_current per company.
type OutreachEmail struct {
	ID            string
	CompanyID     string
	Version       int
	IsCurrent     bool
	Subject       string
	Body          string // contains placeholder tokens, never real sender names
	Language      string // ja|en
	Tone          string // formal_ja|casual_ja|formal_en|casual_en
	AnalysisID    string
	IsTemplate    bool
	Placeholders  []string // required token names present in body/subject
	CTAType       string   // intro_call|meeting|demo|reply|info_packet (optional)
	CTAMeetingMin int      // optional; 0 = unset
	PitchKitSlugs []string
	Status        string // draft|approved|archived
	CreatedAt     time.Time
}

// Grounding links an email to an opportunity it pitches, in rank order.
type Grounding struct {
	EmailID       string
	OpportunityID string
	Rank          int    // 1 = lead pitch
	PitchAngle    string // learnable framing
	CreatedAt     time.Time
}

// EmailFactCitation links an email body to a sourced fact it cites (D-E4),
// enforcing evidenced personalization.
type EmailFactCitation struct {
	EmailID   string
	FactID    string
	Note      string
	CreatedAt time.Time
}

// ---- learning loop ----

// Interaction is a real-world outreach outcome (human-recorded; agents cannot
// create these).
type Interaction struct {
	ID         string
	CompanyID  string
	EmailID    string
	Kind       string // sent|opened|replied|meeting|call|won|lost|no_response
	Outcome    string // pending|positive|neutral|negative
	OccurredAt time.Time
	Notes      string
	Raw        map[string]any
	CreatedAt  time.Time
}

// Lesson is a generalized cross-company learning keyed by nullable scope.
type Lesson struct {
	ID                  string
	ScopeIndustry       string // "" = wildcard
	ScopeRegion         string
	ScopeWorkflowType   string
	Lesson              string
	Polarity            string // what_landed|what_failed|neutral
	SupportCount        int
	SourceInteractionID string
	LastSeenAt          time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// ---- send-time identity (human-set; agent-invisible) ----

// SenderProfile holds the real sender identity substituted at render time.
// Set by the human via CLI; constant across companies; never researched.
type SenderProfile struct {
	ID            string
	Slug          string
	SenderOrg     string
	SenderName    string
	SenderTitle   string
	SenderContact string
	IsDefault     bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// PitchKit is an optional reference snippet (methodology/cta/signoff/opening/
// avoid) the prompt may pass as a hint. Seed is empty.
type PitchKit struct {
	ID        string
	Slug      string
	Kind      string // methodology|cta|signoff|opening|avoid
	Language  string // ja|en
	Body      string
	IsDefault bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ResearchJobStatus enumerates the queue lifecycle of a research request.
type ResearchJobStatus string

const (
	ResearchQueued     ResearchJobStatus = "queued"     // waiting; no K8s Job yet
	ResearchDispatched ResearchJobStatus = "dispatched" // a K8s Job is running
	ResearchSucceeded  ResearchJobStatus = "succeeded"
	ResearchFailed     ResearchJobStatus = "failed"
	ResearchCanceled   ResearchJobStatus = "canceled" // canceled while queued
)

// ResearchJob is one queued/running research request. Execution is serialized
// (the codex runner mounts a ReadWriteOnce PVC), so the web app enqueues here
// and dispatches the head of the queue when nothing is running.
type ResearchJob struct {
	ID           string
	Status       ResearchJobStatus
	FreeText     string
	K8sJobName   string     // set when dispatched
	Error        string     // set when failed
	CreatedAt    time.Time  // enqueue time (FIFO key)
	DispatchedAt *time.Time // nil until dispatched
	FinishedAt   *time.Time // nil until terminal
	UpdatedAt    time.Time
}
