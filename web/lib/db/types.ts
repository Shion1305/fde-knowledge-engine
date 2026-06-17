// Row shapes returned by the DataSource. These mirror the Go domain models
// (DESIGN.md §3) but are shaped for the UI: only the fields the views render.

export interface Company {
  id: string;
  canonical_name: string;
  corporate_number: string | null;
  website: string | null;
  prefecture: string | null;
  industry: string | null;
  industry_norm: string | null;
  industry_group: string | null;
  employee_count: number | null;
  representative: string | null;
  identity_confidence: number;
  status: string;
  founded_year: number | null;
  created_at: string;
  updated_at: string;
}

export interface Fact {
  id: string;
  company_id: string;
  category: string;
  claim: string;
  value: string | null;
  source_url: string;
  source_kind: string;
  confidence: number;
  observed_at: string | null;
  is_current: boolean;
}

export interface Analysis {
  id: string;
  company_id: string;
  version: number;
  is_current: boolean;
  summary: string;
  business_model: string | null;
  tech_maturity: string | null;
  structured: Record<string, unknown>;
  created_at: string;
}

export interface Workflow {
  id: string;
  company_id: string;
  name: string;
  workflow_type: string;
  scope: string;
  description: string;
  current_state: string | null;
}

export interface Solution {
  opportunity_id: string;
  headline: string;
  detail: string;
  components: string[];
  tech_stack: string[];
  est_effort: string | null;
}

export interface Opportunity {
  id: string;
  workflow_id: string;
  company_id: string;
  title: string;
  rationale: string;
  impact: number;
  confidence: number;
  feasibility: number;
  priority: number;
  status: string;
  // joined for convenience
  workflow_name?: string;
  workflow_type?: string;
  scope?: string;
  company_name?: string;
  solution?: Solution | null;
}

export interface OutreachEmail {
  id: string;
  company_id: string;
  version: number;
  is_current: boolean;
  subject: string;
  body: string;
  language: string;
  tone: string;
  is_template: boolean;
  placeholders: string[];
  cta_type: string | null;
  cta_meeting_min: number | null;
  status: string;
  created_at: string;
}

export interface Grounding {
  rank: number;
  pitch_angle: string | null;
  opportunity_id: string;
  opportunity_title: string;
  workflow_type: string;
}

export interface FactCitation {
  fact_id: string;
  claim: string;
  source_url: string;
  note: string | null;
}

export interface SenderProfile {
  slug: string;
  sender_org: string;
  sender_name: string;
  sender_title: string;
  sender_contact: string | null;
  is_default: boolean;
}

export interface Lesson {
  scope_industry: string | null;
  scope_region: string | null;
  scope_workflow_type: string | null;
  lesson: string;
  polarity: string;
  support_count: number;
}

export interface LessonRollup {
  industry: string | null;
  region: string | null;
  workflow_type: string | null;
  landed: number;
  failed: number;
  n: number;
}

export interface CompanyDetail {
  company: Company;
  facts: Fact[];
  analysis: Analysis | null;
  opportunities: Opportunity[];
  email: EmailDetail | null;
}

export interface EmailDetail {
  email: OutreachEmail;
  grounding: Grounding[];
  citations: FactCitation[];
}

export interface CompanyFilter {
  industryGroup?: string;
  prefecture?: string;
  status?: string;
  q?: string;
}

// ---- research queue (research_jobs) ----

// ResearchJobStatus mirrors internal/domain ResearchJobStatus (Go). Execution is
// serialized (the codex runner mounts a ReadWriteOnce PVC), so requests are
// enqueued and the head of the queue is dispatched as a K8s Job when idle.
//   queued     -> waiting; no K8s Job yet
//   dispatched -> a K8s Job is running (k8s_job_name set)
//   succeeded  -> the K8s Job completed successfully
//   failed     -> the K8s Job failed (or could not be dispatched); error set
//   canceled   -> canceled by a user while still queued
export type ResearchJobStatus =
  | "queued"
  | "dispatched"
  | "succeeded"
  | "failed"
  | "canceled";

export interface ResearchJob {
  id: string;
  status: ResearchJobStatus;
  free_text: string;
  k8s_job_name: string | null; // set when dispatched
  error: string | null; // set when failed
  created_at: string; // enqueue time (FIFO key)
  dispatched_at: string | null;
  finished_at: string | null;
  updated_at: string;
}
