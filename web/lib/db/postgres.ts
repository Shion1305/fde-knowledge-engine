import net from "node:net";
import tls from "node:tls";
import { Pool, type PoolConfig } from "pg";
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

// PostgresDataSource is the sole backend. The schema is dialect-portable, so the
// SQL here is the original SQLite SQL with $N placeholders instead of ?.
//
// sslnegotiation=direct: PostgreSQL 17+ supports DIRECT TLS negotiation — the
// client opens TLS from the first byte instead of the legacy StartTLS round-trip
// (send SSLRequest, wait for 'S', then upgrade). node-postgres (8.13) only
// implements StartTLS via its `ssl` option, and a direct-only server resets the
// StartTLS preamble. So for `direct` we bypass pg's negotiation entirely and
// hand it a socket that is ALREADY a TLS stream, via the `stream` factory. See
// buildConfig / directTlsStream.
export class PostgresDataSource implements DataSource {
  readonly driver = "postgres" as const;
  private pool: Pool;

  constructor(connectionString: string) {
    this.pool = new Pool(buildConfig(connectionString));
  }

  private async q<T>(text: string, args: unknown[] = []): Promise<T[]> {
    const res = await this.pool.query(text, args);
    return res.rows as T[];
  }

  async listCompanies(filter: CompanyFilter): Promise<Company[]> {
    const where: string[] = [];
    const args: unknown[] = [];
    const p = () => `$${args.length + 1}`;
    if (filter.industryGroup) {
      where.push(`industry_group = ${p()}`);
      args.push(filter.industryGroup);
    }
    if (filter.prefecture) {
      where.push(`prefecture = ${p()}`);
      args.push(filter.prefecture);
    }
    if (filter.status) {
      where.push(`status = ${p()}`);
      args.push(filter.status);
    }
    if (filter.q) {
      where.push(`(canonical_name ILIKE ${p()} OR query_name ILIKE $${args.length + 1})`);
      args.push(`%${filter.q}%`);
    }
    const sql = `
      SELECT id, canonical_name, corporate_number, website, prefecture, industry,
             industry_norm, industry_group, employee_count, representative,
             identity_confidence, status, founded_year, created_at, updated_at
      FROM company
      ${where.length ? "WHERE " + where.join(" AND ") : ""}
      ORDER BY updated_at DESC`;
    return (await this.q<Record<string, unknown>>(sql, args)).map(mapCompany);
  }

  async getCompanyDetail(id: string): Promise<CompanyDetail | null> {
    const [companyRow] = await this.q<Record<string, unknown>>(
      `SELECT id, canonical_name, corporate_number, website, prefecture, industry,
              industry_norm, industry_group, employee_count, representative,
              identity_confidence, status, founded_year, created_at, updated_at
       FROM company WHERE id = $1`,
      [id],
    );
    if (!companyRow) return null;

    const facts = (
      await this.q<Record<string, unknown>>(
        `SELECT id, company_id, category, claim, value, source_url, source_kind,
                confidence, observed_at, is_current
         FROM fact WHERE company_id = $1 AND is_current = TRUE ORDER BY category`,
        [id],
      )
    ).map(mapFact);

    const [analysisRow] = await this.q<Record<string, unknown>>(
      `SELECT id, company_id, version, is_current, summary, business_model,
              tech_maturity, structured, created_at
       FROM analysis WHERE company_id = $1 AND is_current = TRUE`,
      [id],
    );

    const opportunities = await this.opportunitiesForCompany(id);
    const email = await this.getEmailDetail(id);

    return {
      company: mapCompany(companyRow),
      facts,
      analysis: analysisRow ? mapAnalysis(analysisRow) : null,
      opportunities,
      email,
    };
  }

  private async opportunitiesForCompany(companyId: string): Promise<Opportunity[]> {
    const rows = await this.q<Record<string, unknown>>(
      `SELECT o.id, o.workflow_id, o.company_id, o.title, o.rationale,
              o.impact, o.confidence, o.feasibility, o.priority, o.status,
              w.name AS workflow_name, w.workflow_type, w.scope
       FROM improvement_opportunity o
       JOIN workflow w ON w.id = o.workflow_id
       WHERE o.company_id = $1 ORDER BY o.priority DESC, o.created_at`,
      [companyId],
    );
    return Promise.all(rows.map((r) => this.attachSolution(mapOpportunity(r))));
  }

  private async attachSolution(o: Opportunity): Promise<Opportunity> {
    const [s] = await this.q<Record<string, unknown>>(
      `SELECT opportunity_id, headline, detail, components, tech_stack, est_effort
       FROM proposed_solution WHERE opportunity_id = $1`,
      [o.id],
    );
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
    const p = () => `$${args.length + 1}`;
    if (filter.workflowType) {
      where.push(`w.workflow_type = ${p()}`);
      args.push(filter.workflowType);
    }
    if (filter.scope) {
      where.push(`w.scope = ${p()}`);
      args.push(filter.scope);
    }
    if (filter.industryGroup) {
      where.push(`c.industry_group = ${p()}`);
      args.push(filter.industryGroup);
    }
    const rows = await this.q<Record<string, unknown>>(
      `SELECT o.id, o.workflow_id, o.company_id, o.title, o.rationale,
              o.impact, o.confidence, o.feasibility, o.priority, o.status,
              w.name AS workflow_name, w.workflow_type, w.scope,
              c.canonical_name AS company_name
       FROM improvement_opportunity o
       JOIN workflow w ON w.id = o.workflow_id
       JOIN company c ON c.id = o.company_id
       ${where.length ? "WHERE " + where.join(" AND ") : ""}
       ORDER BY o.priority DESC, o.created_at`,
      args,
    );
    return Promise.all(rows.map((r) => this.attachSolution(mapOpportunity(r))));
  }

  async getEmailDetail(
    companyId: string,
    version?: number,
  ): Promise<EmailDetail | null> {
    const [row] = version
      ? await this.q<Record<string, unknown>>(
          `SELECT * FROM outreach_email WHERE company_id = $1 AND version = $2`,
          [companyId, version],
        )
      : await this.q<Record<string, unknown>>(
          `SELECT * FROM outreach_email WHERE company_id = $1 AND is_current = TRUE`,
          [companyId],
        );
    if (!row) return null;
    const email = mapEmail(row);

    const grounding = (
      await this.q<Record<string, unknown>>(
        `SELECT g.rank, g.pitch_angle, g.opportunity_id,
                o.title AS opportunity_title, w.workflow_type
         FROM email_grounding g
         JOIN improvement_opportunity o ON o.id = g.opportunity_id
         JOIN workflow w ON w.id = o.workflow_id
         WHERE g.email_id = $1 ORDER BY g.rank`,
        [email.id],
      )
    ).map(mapGrounding);

    const citations = (
      await this.q<Record<string, unknown>>(
        `SELECT efc.fact_id, f.claim, f.source_url, efc.note
         FROM email_fact_citation efc
         JOIN fact f ON f.id = efc.fact_id WHERE efc.email_id = $1`,
        [email.id],
      )
    ).map(mapCitation);

    return { email, grounding, citations };
  }

  async getSenderProfile(slug?: string): Promise<SenderProfile | null> {
    const [row] = slug
      ? await this.q<Record<string, unknown>>(
          `SELECT * FROM sender_profile WHERE slug = $1`,
          [slug],
        )
      : await this.q<Record<string, unknown>>(
          `SELECT * FROM sender_profile WHERE is_default = TRUE`,
        );
    return row ? mapSender(row) : null;
  }

  async listSenderProfiles(): Promise<SenderProfile[]> {
    return (
      await this.q<Record<string, unknown>>(
        `SELECT * FROM sender_profile ORDER BY slug`,
      )
    ).map(mapSender);
  }

  async listLessons(): Promise<Lesson[]> {
    return (
      await this.q<Record<string, unknown>>(
        `SELECT scope_industry, scope_region, scope_workflow_type, lesson,
                polarity, support_count
         FROM lessons_learned ORDER BY support_count DESC, last_seen_at DESC`,
      )
    ).map(mapLesson);
  }

  async lessonRollup(): Promise<LessonRollup[]> {
    return (
      await this.q<Record<string, unknown>>(
        `SELECT industry, region, workflow_type, landed, failed, n
         FROM v_lesson_rollup ORDER BY n DESC`,
      )
    ).map(mapRollup);
  }

  async facets() {
    const distinct = async (col: string, table = "company"): Promise<string[]> =>
      (
        await this.q<{ v: string }>(
          `SELECT DISTINCT ${col} AS v FROM ${table} WHERE ${col} IS NOT NULL AND ${col} <> '' ORDER BY v`,
        )
      ).map((r) => r.v);
    return {
      industryGroups: await distinct("industry_group"),
      prefectures: await distinct("prefecture"),
      statuses: await distinct("status"),
      workflowTypes: await distinct("workflow_type", "workflow"),
    };
  }

  async close(): Promise<void> {
    await this.pool.end();
  }
}

// buildConfig translates a DSN into a pg PoolConfig, honoring the SSL params.
// node-postgres ignores the negotiation param, so we parse it out: `direct`
// means TLS is started immediately (PostgreSQL 17+ direct SSL negotiation);
// `postgres` (the default) uses the legacy StartTLS negotiation. We surface the
// choice via pg's `ssl` option and keep the rest of the DSN intact.
//
// libpq spells the parameter `sslnegotiation` (with the "ion"); earlier drafts
// of this code and docs used `sslnegotiate`. Accept both so existing DSNs work,
// preferring the canonical libpq name.
export function buildConfig(connectionString: string): PoolConfig {
  const url = new URL(connectionString);
  const negotiate =
    url.searchParams.get("sslnegotiation") ??
    url.searchParams.get("sslnegotiate"); // "direct" | "postgres" | null
  const sslmode = url.searchParams.get("sslmode");

  // Strip params pg can't parse (it warns about sslmode's non-libpq aliasing,
  // and ignores the negotiation param); we translate TLS ourselves below.
  url.searchParams.delete("sslnegotiation");
  url.searchParams.delete("sslnegotiate");
  url.searchParams.delete("sslmode");

  // verify-full/verify-ca demand certificate validation; require/prefer accept
  // any server cert (encryption without authentication).
  const verify = sslmode === "verify-full" || sslmode === "verify-ca";
  const wantsTLS =
    negotiate === "direct" || (sslmode != null && sslmode !== "disable");

  const config: PoolConfig = {
    connectionString: url.toString(),
  };
  if (!wantsTLS) return config;

  if (negotiate === "direct") {
    // Direct negotiation: hand pg a socket that does TLS from the first byte, so
    // it never sends the StartTLS preamble (which a direct-only v17+ server
    // resets). `ssl: false` keeps pg from attempting its own StartTLS upgrade.
    config.ssl = false;
    config.stream = () => directTlsStream(verify);
  } else {
    // Legacy StartTLS: pg sends SSLRequest, waits for 'S', then upgrades.
    config.ssl = { rejectUnauthorized: verify };
  }
  return config;
}

// directTlsStream returns a façade socket satisfying pg's net.Socket contract
// while doing TLS from the first byte (PostgreSQL 17+ direct negotiation). pg
// drives the stream like a plain socket: it calls `.connect(port, host)`, then
// writes the startup packet as soon as the stream emits `connect`.
//
// The subtlety: pg writes the startup the moment it sees a `connect` event. A
// tls.TLSSocket bubbles the *underlying* TCP `connect` (which fires BEFORE the
// TLS handshake), so pg would write the cleartext startup over a not-yet-secured
// socket and the server resets. We must withhold `connect` until `secureConnect`.
//
// So we return a bare (unconnected) net.Socket as the façade pg holds, and in its
// `connect(port, host)` we open a real `tls.connect({host, port})` — which
// connects AND handshakes, buffering any early writes until secure — then bridge
// the TLS socket's I/O and lifecycle onto the façade. The façade only emits
// `connect` on the TLS `secureConnect`, so pg's startup write happens post-TLS.
// Fully in-process — no external proxy.
function directTlsStream(verify: boolean): net.Socket {
  // pg holds this façade and drives it like a plain socket: it calls
  // `.connect(port, host)`, then writes the startup packet as soon as the stream
  // emits `connect`. We must (a) make the bytes flow over TLS and (b) withhold
  // `connect` until TLS is established — otherwise pg writes the cleartext startup
  // over an un-negotiated socket and the server resets.
  const facade = new net.Socket();

  (facade as unknown as { connect: (port: number, host: string) => net.Socket }).connect = (
    port: number,
    host: string,
  ): net.Socket => {
    // tls.connect({host, port}) connects AND handshakes in one step, buffering any
    // early write until secure — so the startup never leaks in cleartext.
    const secure = tls.connect({
      host,
      port,
      servername: host, // SNI — the cluster's SNI router needs it to route.
      rejectUnauthorized: verify,
      // PostgreSQL 17+ direct SSL negotiation REQUIRES the client to offer ALPN
      // "postgresql"; a strict server/SNI-router silently drops a direct-TLS
      // connection that omits it (TLS handshakes, then the startup is ignored).
      ALPNProtocols: ["postgresql"],
    });

    // Outbound: pg's writes (startup, queries) and control calls go to the TLS
    // socket. Each returns the façade so pg's chaining keeps working.
    facade.write = ((...a: unknown[]) =>
      (secure.write as (...x: unknown[]) => boolean)(...a)) as typeof facade.write;
    facade.end = ((...a: unknown[]) => (
      (secure.end as (...x: unknown[]) => void)(...a), facade
    )) as typeof facade.end;
    facade.destroy = ((err?: Error) => (secure.destroy(err), facade)) as typeof facade.destroy;
    facade.setNoDelay = ((nd?: boolean) => (secure.setNoDelay(nd), facade)) as typeof facade.setNoDelay;
    facade.setKeepAlive = ((en?: boolean, ms?: number) => (
      secure.setKeepAlive(en, ms), facade
    )) as typeof facade.setKeepAlive;

    // Inbound + lifecycle: forward what pg listens for. `connect` is emitted
    // strictly on `secureConnect`, so pg's startup write happens only post-TLS.
    secure.on("secureConnect", () => facade.emit("connect"));
    secure.on("data", (chunk: Buffer) => facade.emit("data", chunk));
    secure.on("error", (err: Error) => facade.emit("error", err));
    secure.on("close", (hadErr: boolean) => facade.emit("close", hadErr));
    secure.on("end", () => facade.emit("end"));

    return facade;
  };

  return facade;
}

// ---- row mappers (Postgres returns proper types; JSON cols come back as text
// unless a column is jsonb, so we tolerate both) ----

function b(v: unknown): boolean {
  return v === true || v === 1 || v === "1" || v === "t";
}
function jsonArr(v: unknown): string[] {
  if (Array.isArray(v)) return v as string[];
  if (typeof v !== "string" || v.trim() === "") return [];
  try {
    const parsed = JSON.parse(v);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}
function s(v: unknown): string | null {
  return v == null || v === "" ? null : String(v);
}
function jsonObj(v: unknown): Record<string, unknown> {
  if (v && typeof v === "object" && !Array.isArray(v))
    return v as Record<string, unknown>;
  if (typeof v !== "string" || v.trim() === "") return {};
  try {
    const parsed = JSON.parse(v);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed)
      ? parsed
      : {};
  } catch {
    return {};
  }
}
function n(v: unknown): number | null {
  return v == null ? null : Number(v);
}

/* eslint-disable @typescript-eslint/no-explicit-any */
function mapCompany(r: any): Company {
  return {
    id: r.id,
    canonical_name: r.canonical_name,
    corporate_number: s(r.corporate_number),
    website: s(r.website),
    prefecture: s(r.prefecture),
    industry: s(r.industry),
    industry_norm: s(r.industry_norm),
    industry_group: s(r.industry_group),
    employee_count: n(r.employee_count),
    representative: s(r.representative),
    identity_confidence: Number(r.identity_confidence),
    status: r.status,
    founded_year: n(r.founded_year),
    created_at: String(r.created_at),
    updated_at: String(r.updated_at),
  };
}
function mapFact(r: any): Fact {
  return {
    id: r.id,
    company_id: r.company_id,
    category: r.category,
    claim: r.claim,
    value: s(r.value),
    source_url: r.source_url,
    source_kind: r.source_kind,
    confidence: Number(r.confidence),
    observed_at: s(r.observed_at),
    is_current: b(r.is_current),
  };
}
function mapAnalysis(r: any): Analysis {
  return {
    id: r.id,
    company_id: r.company_id,
    version: Number(r.version),
    is_current: b(r.is_current),
    summary: r.summary,
    business_model: s(r.business_model),
    tech_maturity: s(r.tech_maturity),
    structured: jsonObj(r.structured),
    created_at: String(r.created_at),
  };
}
function mapOpportunity(r: any): Opportunity {
  return {
    id: r.id,
    workflow_id: r.workflow_id,
    company_id: r.company_id,
    title: r.title,
    rationale: r.rationale,
    impact: Number(r.impact),
    confidence: Number(r.confidence),
    feasibility: Number(r.feasibility),
    priority: Number(r.priority),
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
    est_effort: s(r.est_effort),
  };
}
function mapEmail(r: any): OutreachEmail {
  return {
    id: r.id,
    company_id: r.company_id,
    version: Number(r.version),
    is_current: b(r.is_current),
    subject: r.subject,
    body: r.body,
    language: r.language,
    tone: r.tone,
    is_template: b(r.is_template),
    placeholders: jsonArr(r.placeholders),
    cta_type: s(r.cta_type),
    cta_meeting_min: n(r.cta_meeting_min),
    status: r.status,
    created_at: String(r.created_at),
  };
}
function mapGrounding(r: any): Grounding {
  return {
    rank: Number(r.rank),
    pitch_angle: s(r.pitch_angle),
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
    note: s(r.note),
  };
}
function mapSender(r: any): SenderProfile {
  return {
    slug: r.slug,
    sender_org: r.sender_org,
    sender_name: r.sender_name,
    sender_title: r.sender_title,
    sender_contact: s(r.sender_contact),
    is_default: b(r.is_default),
  };
}
function mapLesson(r: any): Lesson {
  return {
    scope_industry: s(r.scope_industry),
    scope_region: s(r.scope_region),
    scope_workflow_type: s(r.scope_workflow_type),
    lesson: r.lesson,
    polarity: r.polarity,
    support_count: Number(r.support_count),
  };
}
function mapRollup(r: any): LessonRollup {
  return {
    industry: s(r.industry),
    region: s(r.region),
    workflow_type: s(r.workflow_type),
    landed: Number(r.landed),
    failed: Number(r.failed),
    n: Number(r.n),
  };
}
/* eslint-enable @typescript-eslint/no-explicit-any */
