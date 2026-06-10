import Database from "better-sqlite3";
import type { DataSource } from "./datasource";
import type {
  Company,
  CompanyDetail,
  CompanyFilter,
  Fact,
  Analysis,
  Opportunity,
  Solution,
  OutreachEmail,
  EmailDetail,
  Grounding,
  FactCitation,
  SenderProfile,
  Lesson,
  LessonRollup,
} from "./types";

// SqliteDataSource reads the Go-managed SQLite DB read-only via better-sqlite3.
// Booleans are stored as INTEGER 0/1; JSON columns (placeholders/components/
// tech_stack) are TEXT holding JSON arrays.
export class SqliteDataSource implements DataSource {
  readonly driver = "sqlite" as const;
  private db: Database.Database;

  constructor(path: string) {
    // readonly: the viz layer must never write. fileMustExist surfaces a clear
    // error instead of silently creating an empty DB.
    this.db = new Database(path, { readonly: true, fileMustExist: true });
    this.db.pragma("foreign_keys = ON");
  }

  async listCompanies(filter: CompanyFilter): Promise<Company[]> {
    const where: string[] = [];
    const args: unknown[] = [];
    if (filter.industryGroup) {
      where.push("industry_group = ?");
      args.push(filter.industryGroup);
    }
    if (filter.prefecture) {
      where.push("prefecture = ?");
      args.push(filter.prefecture);
    }
    if (filter.status) {
      where.push("status = ?");
      args.push(filter.status);
    }
    if (filter.q) {
      where.push("(canonical_name LIKE ? OR query_name LIKE ?)");
      args.push(`%${filter.q}%`, `%${filter.q}%`);
    }
    const sql = `
      SELECT id, canonical_name, corporate_number, website, prefecture, industry,
             industry_norm, industry_group, employee_count, representative,
             identity_confidence, status, founded_year, created_at, updated_at
      FROM company
      ${where.length ? "WHERE " + where.join(" AND ") : ""}
      ORDER BY updated_at DESC`;
    return this.db.prepare(sql).all(...args).map(mapCompany);
  }

  async getCompanyDetail(id: string): Promise<CompanyDetail | null> {
    const companyRow = this.db
      .prepare(
        `SELECT id, canonical_name, corporate_number, website, prefecture, industry,
                industry_norm, industry_group, employee_count, representative,
                identity_confidence, status, founded_year, created_at, updated_at
         FROM company WHERE id = ?`,
      )
      .get(id);
    if (!companyRow) return null;

    const facts = this.db
      .prepare(
        `SELECT id, company_id, category, claim, value, source_url, source_kind,
                confidence, observed_at, is_current
         FROM fact WHERE company_id = ? AND is_current = 1
         ORDER BY category`,
      )
      .all(id)
      .map(mapFact);

    const analysisRow = this.db
      .prepare(
        `SELECT id, company_id, version, is_current, summary, business_model,
                tech_maturity, created_at
         FROM analysis WHERE company_id = ? AND is_current = 1`,
      )
      .get(id);

    const opportunities = this.opportunitiesForCompany(id);
    const email = await this.getEmailDetail(id);

    return {
      company: mapCompany(companyRow),
      facts,
      analysis: analysisRow ? mapAnalysis(analysisRow) : null,
      opportunities,
      email,
    };
  }

  private opportunitiesForCompany(companyId: string): Opportunity[] {
    const rows = this.db
      .prepare(
        `SELECT o.id, o.workflow_id, o.company_id, o.title, o.rationale,
                o.impact, o.confidence, o.feasibility, o.priority, o.status,
                w.name AS workflow_name, w.workflow_type, w.scope
         FROM improvement_opportunity o
         JOIN workflow w ON w.id = o.workflow_id
         WHERE o.company_id = ?
         ORDER BY o.priority DESC, o.created_at`,
      )
      .all(companyId);
    return rows.map((r) => this.attachSolution(mapOpportunity(r)));
  }

  private attachSolution(o: Opportunity): Opportunity {
    const s = this.db
      .prepare(
        `SELECT opportunity_id, headline, detail, components, tech_stack, est_effort
         FROM proposed_solution WHERE opportunity_id = ?`,
      )
      .get(o.id);
    o.solution = s ? mapSolution(s) : null;
    return o;
  }

  async listOpportunities(filter: {
    industryGroup?: string;
    workflowType?: string;
    scope?: string;
  }): Promise<Opportunity[]> {
    const where: string[] = [];
    const args: unknown[] = [];
    if (filter.workflowType) {
      where.push("w.workflow_type = ?");
      args.push(filter.workflowType);
    }
    if (filter.scope) {
      where.push("w.scope = ?");
      args.push(filter.scope);
    }
    if (filter.industryGroup) {
      where.push("c.industry_group = ?");
      args.push(filter.industryGroup);
    }
    const rows = this.db
      .prepare(
        `SELECT o.id, o.workflow_id, o.company_id, o.title, o.rationale,
                o.impact, o.confidence, o.feasibility, o.priority, o.status,
                w.name AS workflow_name, w.workflow_type, w.scope,
                c.canonical_name AS company_name
         FROM improvement_opportunity o
         JOIN workflow w ON w.id = o.workflow_id
         JOIN company c ON c.id = o.company_id
         ${where.length ? "WHERE " + where.join(" AND ") : ""}
         ORDER BY o.priority DESC, o.created_at`,
      )
      .all(...args);
    return rows.map((r) => this.attachSolution(mapOpportunity(r)));
  }

  async getEmailDetail(
    companyId: string,
    version?: number,
  ): Promise<EmailDetail | null> {
    const row = version
      ? this.db
          .prepare(
            `SELECT * FROM outreach_email WHERE company_id = ? AND version = ?`,
          )
          .get(companyId, version)
      : this.db
          .prepare(
            `SELECT * FROM outreach_email WHERE company_id = ? AND is_current = 1`,
          )
          .get(companyId);
    if (!row) return null;
    const email = mapEmail(row);

    const grounding = this.db
      .prepare(
        `SELECT g.rank, g.pitch_angle, g.opportunity_id,
                o.title AS opportunity_title, w.workflow_type
         FROM email_grounding g
         JOIN improvement_opportunity o ON o.id = g.opportunity_id
         JOIN workflow w ON w.id = o.workflow_id
         WHERE g.email_id = ? ORDER BY g.rank`,
      )
      .all(email.id)
      .map(mapGrounding);

    const citations = this.db
      .prepare(
        `SELECT efc.fact_id, f.claim, f.source_url, efc.note
         FROM email_fact_citation efc
         JOIN fact f ON f.id = efc.fact_id
         WHERE efc.email_id = ?`,
      )
      .all(email.id)
      .map(mapCitation);

    return { email, grounding, citations };
  }

  async getSenderProfile(slug?: string): Promise<SenderProfile | null> {
    const row = slug
      ? this.db
          .prepare(`SELECT * FROM sender_profile WHERE slug = ?`)
          .get(slug)
      : this.db
          .prepare(`SELECT * FROM sender_profile WHERE is_default = 1`)
          .get();
    return row ? mapSender(row) : null;
  }

  async listSenderProfiles(): Promise<SenderProfile[]> {
    return this.db
      .prepare(`SELECT * FROM sender_profile ORDER BY slug`)
      .all()
      .map(mapSender);
  }

  async listLessons(): Promise<Lesson[]> {
    return this.db
      .prepare(
        `SELECT scope_industry, scope_region, scope_workflow_type, lesson,
                polarity, support_count
         FROM lessons_learned
         ORDER BY support_count DESC, last_seen_at DESC`,
      )
      .all()
      .map(mapLesson);
  }

  async lessonRollup(): Promise<LessonRollup[]> {
    return this.db
      .prepare(
        `SELECT industry, region, workflow_type, landed, failed, n
         FROM v_lesson_rollup ORDER BY n DESC`,
      )
      .all()
      .map(mapRollup);
  }

  async facets() {
    const distinct = (col: string, table = "company"): string[] =>
      this.db
        .prepare(
          `SELECT DISTINCT ${col} AS v FROM ${table} WHERE ${col} IS NOT NULL AND ${col} <> '' ORDER BY v`,
        )
        .all()
        .map((r) => (r as { v: string }).v);
    return {
      industryGroups: distinct("industry_group"),
      prefectures: distinct("prefecture"),
      statuses: distinct("status"),
      workflowTypes: distinct("workflow_type", "workflow"),
    };
  }

  async close(): Promise<void> {
    this.db.close();
  }
}

// ---- row mappers (shared with the JSON/boolean conventions) ----

function b(v: unknown): boolean {
  return v === 1 || v === true || v === "1";
}
function jsonArr(v: unknown): string[] {
  if (typeof v !== "string" || v.trim() === "") return [];
  try {
    const parsed = JSON.parse(v);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

/* eslint-disable @typescript-eslint/no-explicit-any */
function mapCompany(r: any): Company {
  return {
    id: r.id,
    canonical_name: r.canonical_name,
    corporate_number: r.corporate_number ?? null,
    website: r.website ?? null,
    prefecture: r.prefecture ?? null,
    industry: r.industry ?? null,
    industry_norm: r.industry_norm ?? null,
    industry_group: r.industry_group ?? null,
    employee_count: r.employee_count ?? null,
    representative: r.representative ?? null,
    identity_confidence: r.identity_confidence,
    status: r.status,
    founded_year: r.founded_year ?? null,
    created_at: r.created_at,
    updated_at: r.updated_at,
  };
}
function mapFact(r: any): Fact {
  return {
    id: r.id,
    company_id: r.company_id,
    category: r.category,
    claim: r.claim,
    value: r.value ?? null,
    source_url: r.source_url,
    source_kind: r.source_kind,
    confidence: r.confidence,
    observed_at: r.observed_at ?? null,
    is_current: b(r.is_current),
  };
}
function mapAnalysis(r: any): Analysis {
  return {
    id: r.id,
    company_id: r.company_id,
    version: r.version,
    is_current: b(r.is_current),
    summary: r.summary,
    business_model: r.business_model ?? null,
    tech_maturity: r.tech_maturity ?? null,
    created_at: r.created_at,
  };
}
function mapOpportunity(r: any): Opportunity {
  return {
    id: r.id,
    workflow_id: r.workflow_id,
    company_id: r.company_id,
    title: r.title,
    rationale: r.rationale,
    impact: r.impact,
    confidence: r.confidence,
    feasibility: r.feasibility,
    priority: r.priority,
    status: r.status,
    workflow_name: r.workflow_name ?? undefined,
    workflow_type: r.workflow_type ?? undefined,
    scope: r.scope ?? undefined,
    company_name: r.company_name ?? undefined,
  };
}
function mapSolution(r: any): Solution {
  return {
    opportunity_id: r.opportunity_id,
    headline: r.headline,
    detail: r.detail,
    components: jsonArr(r.components),
    tech_stack: jsonArr(r.tech_stack),
    est_effort: r.est_effort ?? null,
  };
}
function mapEmail(r: any): OutreachEmail {
  return {
    id: r.id,
    company_id: r.company_id,
    version: r.version,
    is_current: b(r.is_current),
    subject: r.subject,
    body: r.body,
    language: r.language,
    tone: r.tone,
    is_template: b(r.is_template),
    placeholders: jsonArr(r.placeholders),
    cta_type: r.cta_type ?? null,
    cta_meeting_min: r.cta_meeting_min ?? null,
    status: r.status,
    created_at: r.created_at,
  };
}
function mapGrounding(r: any): Grounding {
  return {
    rank: r.rank,
    pitch_angle: r.pitch_angle ?? null,
    opportunity_id: r.opportunity_id,
    opportunity_title: r.opportunity_title,
    workflow_type: r.workflow_type,
  };
}
function mapCitation(r: any): FactCitation {
  return {
    fact_id: r.fact_id,
    claim: r.claim,
    source_url: r.source_url,
    note: r.note ?? null,
  };
}
function mapSender(r: any): SenderProfile {
  return {
    slug: r.slug,
    sender_org: r.sender_org,
    sender_name: r.sender_name,
    sender_title: r.sender_title,
    sender_contact: r.sender_contact ?? null,
    is_default: b(r.is_default),
  };
}
function mapLesson(r: any): Lesson {
  return {
    scope_industry: r.scope_industry ?? null,
    scope_region: r.scope_region ?? null,
    scope_workflow_type: r.scope_workflow_type ?? null,
    lesson: r.lesson,
    polarity: r.polarity,
    support_count: r.support_count,
  };
}
function mapRollup(r: any): LessonRollup {
  return {
    industry: r.industry ?? null,
    region: r.region ?? null,
    workflow_type: r.workflow_type ?? null,
    landed: r.landed,
    failed: r.failed,
    n: r.n,
  };
}
/* eslint-enable @typescript-eslint/no-explicit-any */
