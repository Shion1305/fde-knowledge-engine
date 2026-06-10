import type {
  Company,
  CompanyDetail,
  CompanyFilter,
  Opportunity,
  EmailDetail,
  SenderProfile,
  Lesson,
  LessonRollup,
} from "./types";

// DataSource is the persistence seam for the web app. The SQLite implementation
// reads the Go-managed DB today; a Postgres implementation (with direct TLS for
// sslnegotiate=direct) is selected by DB_DRIVER. All methods are read-only — the
// viz layer never mutates the knowledge base.
export interface DataSource {
  readonly driver: "sqlite" | "postgres";

  listCompanies(filter: CompanyFilter): Promise<Company[]>;
  getCompanyDetail(id: string): Promise<CompanyDetail | null>;

  // Cross-company opportunity board (priority-ranked).
  listOpportunities(filter: {
    industryGroup?: string;
    workflowType?: string;
    scope?: string;
  }): Promise<Opportunity[]>;

  // Email + grounding + citations for a company (current version unless given).
  getEmailDetail(companyId: string, version?: number): Promise<EmailDetail | null>;

  getSenderProfile(slug?: string): Promise<SenderProfile | null>;
  listSenderProfiles(): Promise<SenderProfile[]>;

  // Learning views.
  listLessons(): Promise<Lesson[]>;
  lessonRollup(): Promise<LessonRollup[]>;

  // Distinct filter facets for the UI dropdowns.
  facets(): Promise<{
    industryGroups: string[];
    prefectures: string[];
    statuses: string[];
    workflowTypes: string[];
  }>;

  close(): Promise<void>;
}
