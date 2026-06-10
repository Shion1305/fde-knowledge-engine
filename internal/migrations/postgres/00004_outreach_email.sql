-- +goose Up
-- +goose StatementBegin
CREATE TABLE outreach_email (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES company(id) ON DELETE RESTRICT,
    version     INTEGER NOT NULL CHECK (version > 0),
    is_current  BOOLEAN NOT NULL DEFAULT TRUE,
    subject     TEXT NOT NULL CHECK (length(trim(subject)) > 0),
    body        TEXT NOT NULL CHECK (length(trim(body))    > 0),
    language    TEXT NOT NULL DEFAULT 'ja' CHECK (language IN ('ja','en')),
    tone        TEXT NOT NULL DEFAULT 'formal_ja'
                  CHECK (tone IN ('formal_ja','casual_ja','formal_en','casual_en')),
    analysis_id TEXT REFERENCES analysis(id) ON DELETE RESTRICT,
    -- D-E1 テンプレート化: body/subject は送信者・宛名を実名で書かず placeholder トークンを残す。
    -- render 時(人間/CLI)に sender_profile + 宛名で置換。保存物は再利用可能なテンプレート。
    is_template     BOOLEAN NOT NULL DEFAULT TRUE,
    -- body/subject に出現する必須トークン名(値は持たない。render が未置換を検出する契約)。
    -- トークン文法: {{name}} または {{name|fallback}}(name は ^[a-z][a-z0-9_]*$、|fallback は1段のみ)。
    -- 予約語: sender_org/sender_name/sender_title/sender_contact/recipient_name/company_name。
    -- 例: ["sender_org","sender_name","sender_title","recipient_name"]
    placeholders    JSONB NOT NULL DEFAULT '[]',
    -- D-E5 構造化 CTA(本文の文言は agent が自然生成。これは学習/フィルタ用のメタデータ):
    cta_type        TEXT CHECK (cta_type IN ('intro_call','meeting','demo','reply','info_packet') OR cta_type IS NULL),
    cta_meeting_min INTEGER CHECK (cta_meeting_min IS NULL OR cta_meeting_min BETWEEN 5 AND 120),
    pitch_kit_slugs JSONB NOT NULL DEFAULT '[]',  -- 参考にした pitch_kit hint があれば(任意)
    -- 下書きのみ。'sent' は interaction が持つ。'approved' で将来の送信自動化に余地。
    status      TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','approved','archived')),
    created_at  TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX ux_email_current ON outreach_email(company_id) WHERE is_current;
CREATE UNIQUE INDEX ux_email_version ON outreach_email(company_id, version);
-- +goose StatementEnd

-- email 不変: 内容は事後に drift しない。is_current flip と draft→approved/archived のみ許可。
-- D-E6: テンプレート契約(is_template/placeholders)も凍結。render は読み取り専用でここを通らない。
-- +goose StatementBegin
CREATE FUNCTION trg_email_immutable_fn() RETURNS trigger AS $$
BEGIN
    IF ( OLD.subject <> NEW.subject OR OLD.body <> NEW.body
      OR OLD.language <> NEW.language OR OLD.tone <> NEW.tone
      OR OLD.company_id <> NEW.company_id OR OLD.version <> NEW.version
      OR OLD.is_template <> NEW.is_template OR OLD.placeholders <> NEW.placeholders ) THEN
        RAISE EXCEPTION 'outreach_email is immutable: create a new version instead of editing';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER trg_email_immutable
BEFORE UPDATE ON outreach_email FOR EACH ROW
EXECUTE FUNCTION trg_email_immutable_fn();
-- +goose StatementEnd

-- email grounding: どの opportunity を、順序付きで、どの framing で売り込むか。
-- +goose StatementBegin
CREATE TABLE email_grounding (
    email_id       TEXT NOT NULL REFERENCES outreach_email(id) ON DELETE CASCADE,
    opportunity_id TEXT NOT NULL REFERENCES improvement_opportunity(id) ON DELETE RESTRICT,
    rank           INTEGER NOT NULL CHECK (rank > 0),   -- 1 = lead pitch
    pitch_angle    TEXT,                                 -- 学習可能な framing
    created_at     TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (email_id, opportunity_id)
);
CREATE INDEX ix_grounding_oppo ON email_grounding(opportunity_id);
CREATE UNIQUE INDEX ux_grounding_rank ON email_grounding(email_id, rank);
-- +goose StatementEnd

-- D-E4: メール本文が引用したソース付き fact(opportunity_evidence の email 版)。
-- 冒頭の descriptor を generic 業種ラベルでなく、出典のある企業固有 fact に必ず紐づけ、
-- 無根拠なパーソナライズを防ぐ(実例の最大の弱点を是正)。opportunity_evidence と同型。
-- +goose StatementBegin
CREATE TABLE email_fact_citation (
    email_id   TEXT NOT NULL REFERENCES outreach_email(id) ON DELETE CASCADE,
    fact_id    TEXT NOT NULL REFERENCES fact(id) ON DELETE RESTRICT,
    note       TEXT,                          -- どの本文文をこの fact が裏付けるか
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (email_id, fact_id)
);
CREATE INDEX ix_email_fact_citation_fact ON email_fact_citation(fact_id);
-- +goose StatementEnd

-- 防御 backstop: grounding 0 件の email を 'approved' に昇格不可。最小カーディナリティは
-- 純スキーマで表現不可(FK不可、行レベル INSERT トリガーは後挿入の grounding を見られない)
-- ため、主たる強制は save_outreach_email tx。これは将来のバグ writer への最終防衛線。
-- +goose StatementBegin
CREATE FUNCTION trg_email_requires_grounding_fn() RETURNS trigger AS $$
BEGIN
    IF NEW.status = 'approved'
       AND (SELECT COUNT(*) FROM email_grounding WHERE email_id = NEW.id) = 0 THEN
        RAISE EXCEPTION 'cannot approve an email with no grounding opportunities';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER trg_email_requires_grounding
BEFORE UPDATE OF status ON outreach_email FOR EACH ROW
WHEN (NEW.status = 'approved')
EXECUTE FUNCTION trg_email_requires_grounding_fn();
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS trg_email_requires_grounding ON outreach_email;
DROP FUNCTION IF EXISTS trg_email_requires_grounding_fn();
DROP TRIGGER IF EXISTS trg_email_immutable ON outreach_email;
DROP FUNCTION IF EXISTS trg_email_immutable_fn();
DROP TABLE IF EXISTS email_fact_citation;
DROP TABLE IF EXISTS email_grounding;
DROP TABLE IF EXISTS outreach_email;
-- +goose StatementEnd
