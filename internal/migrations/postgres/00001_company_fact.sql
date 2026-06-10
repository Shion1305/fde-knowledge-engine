-- +goose Up
-- +goose StatementBegin
CREATE TABLE company (
    id                  TEXT PRIMARY KEY,                      -- UUIDv7
    query_name          TEXT NOT NULL,                         -- 原クエリ文字列 (10/10)
    canonical_name      TEXT NOT NULL CHECK (length(trim(canonical_name)) > 0), -- 解決名 (10/10)
    name_norm           TEXT NOT NULL,                         -- 株式会社等 strip・正規化、フォールバック dedup
    corporate_number    TEXT,                                  -- 13桁 NTA法人番号; 9/10 → UNIQUE但しNULLABLE
    website             TEXT,                                  -- 14/14 だが多ドメイン企業あり、防御的に nullable
    website_host        TEXT,                                  -- 登録可能ドメイン正規化。dedup 中間フォールバックキー(§9 D8; 到達14/14>法人番号9/14)
    prefecture          TEXT,                                  -- location_hq から分解 地域 dedup/filter(HQ 代表値; 全拠点は company_location)
    address_hq          TEXT,                                  -- HQ 住所全文
    industry            TEXT,                                  -- 生 industry テキスト (14/14)
    industry_norm       TEXT,                                  -- 自由文の細かい業種(6/14で事前業種が誤り → enum 化しない)
    industry_group      TEXT                                   -- 粗い閉 enum。lessons/find_similar/rollup の安定 JOIN キー(§9 D3)
                          CHECK (industry_group IN (
                            'manufacturing','construction_setsubi','engineering_design_services',
                            'bpo_business_services','ecommerce_retail','wholesale_trading',
                            'telecom_infrastructure','media_broadcasting','marketing_creative',
                            'software_saas','facility_maintenance_services','welfare_healthcare','other')
                            OR industry_group IS NULL),
    founded_year        INTEGER,                               -- 年のみ (14/14); 創業/設立/移転で食い違う生文字列は fact へ
    -- グループ/持株構造(§9 D4; 伸和=持株番号・厚木=TOKAI子会社・富士精工=親 東栄産業):
    parent_company_id   TEXT REFERENCES company(id) ON DELETE SET NULL,
    entity_role         TEXT NOT NULL DEFAULT 'operating'
                          CHECK (entity_role IN ('operating','holding','subsidiary','branch','unknown')),
    -- 上場/第三セクター(§9 D7; アップコン=名証ネクスト5075で売上開示・厚木=第三セクター):
    listing_status      TEXT NOT NULL DEFAULT 'private'
                          CHECK (listing_status IN ('private','listed','third_sector','subsidiary_of_listed','unknown')),
    ticker              TEXT,
    -- 代表値ミラー(揮発属性; 真実は fact 行、これは表示/フィルタ用キャッシュ。NULL 表示状態を許容):
    employee_count      INTEGER,                               -- 代表値。全履歴は fact(8/14、5社で出典食い違い)
    representative      TEXT,                                  -- 現代表者の表示用ミラー(11/14; リバティ/インフォ/富士は非公開→NULL可)
    identified          BOOLEAN NOT NULL DEFAULT FALSE,
    identity_confidence REAL NOT NULL DEFAULT 0 CHECK (identity_confidence BETWEEN 0 AND 1), -- <0.70 でメールゲート(URL既知なら通常≥0.92)
    status              TEXT NOT NULL DEFAULT 'researched'
                          CHECK (status IN ('researched','email_gated','ready','contacted','archived')),
    aliases             JSONB NOT NULL DEFAULT '[]',
    raw                 JSONB NOT NULL DEFAULT '{}', -- sub_industry/desc/products/phone/email/contact_form_url/social_media[]/it_digital_signals/is_hiring/identity_notes/sources_used[]/notable_missing[]
    created_at          TIMESTAMPTZ NOT NULL,
    updated_at          TIMESTAMPTZ NOT NULL
);
-- dedup 順: corporate_number → website_host → (name_norm, prefecture)
-- 権威 merge キー(存在時, ~9/14):
CREATE UNIQUE INDEX ux_company_corporate_number ON company(corporate_number) WHERE corporate_number IS NOT NULL;
-- 中間フォールバック: 正規化ホスト。多ドメイン企業(ナリタ/インフォコムスは2ドメイン)があるため今は非ユニーク索引:
CREATE INDEX ix_company_website_host ON company(website_host);
-- 最終フォールバック(法人番号無し): 名前+地域。同名が全国衝突するため地域必須:
CREATE UNIQUE INDEX ux_company_name_region ON company(name_norm, prefecture) WHERE corporate_number IS NULL;
CREATE INDEX ix_company_industry_norm  ON company(industry_norm);
CREATE INDEX ix_company_industry_group ON company(industry_group);
CREATE INDEX ix_company_prefecture     ON company(prefecture);
CREATE INDEX ix_company_parent         ON company(parent_company_id);
-- +goose StatementEnd

-- 多拠点/サービスエリア(§9 D5; アップコン=本社+5支店+越南・北湘=本社+営業所)。
-- company.prefecture/address_hq は安価な HQ 代表値として残す。
-- +goose StatementBegin
CREATE TABLE company_location (
    id         TEXT PRIMARY KEY,
    company_id TEXT NOT NULL REFERENCES company(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('hq','branch','plant','service_area','overseas')),
    prefecture TEXT,
    address    TEXT,
    note       TEXT,
    created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX ix_company_location ON company_location(company_id);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE fact (
    id            TEXT PRIMARY KEY,
    company_id    TEXT NOT NULL REFERENCES company(id) ON DELETE RESTRICT,
    category      TEXT NOT NULL                          -- employee_count|capital|revenue|cert|license|qualification|equipment|customer|representative|recruiting|founding|gov_program|other (§9 D6; free TEXT なので追加は migration 不要)
                    CHECK (length(trim(category)) > 0),
    claim         TEXT NOT NULL CHECK (length(trim(claim)) > 0),
    value         TEXT,                                  -- 任意の正規化値。license={authority,number,expiry,jurisdiction} / gov_program={program,amount,status,date} を JSON で(§9 D6)
    -- 整合性をスキーマで: ソースなし fact は物理的に挿入不可能。
    source_url    TEXT NOT NULL CHECK (length(trim(source_url)) > 0),
    source_kind   TEXT NOT NULL DEFAULT 'web'
                    CHECK (source_kind IN ('web','doc','registry','filing','social','interview','observation','manual')),
    confidence    REAL NOT NULL DEFAULT 0.8 CHECK (confidence BETWEEN 0 AND 1),
    observed_at   TEXT,                                  -- as-of(揮発属性の時点; 自由文 free-form なので TEXT)
    superseded_by TEXT REFERENCES fact(id) ON DELETE RESTRICT,  -- append-only 訂正チェーン
    is_current    BOOLEAN NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL
);
CREATE INDEX ix_fact_company  ON fact(company_id) WHERE is_current;
CREATE INDEX ix_fact_category ON fact(company_id, category);
-- +goose StatementEnd

-- fact は不変: supersede 簿記(superseded_by, is_current)のみ変更可。
-- SQLite の RAISE(ABORT) を PL/pgSQL トリガー関数 + RAISE EXCEPTION に移植。
-- +goose StatementBegin
CREATE FUNCTION trg_fact_immutable_fn() RETURNS trigger AS $$
BEGIN
    IF ( OLD.claim <> NEW.claim OR OLD.source_url <> NEW.source_url
      OR OLD.source_kind <> NEW.source_kind OR OLD.company_id <> NEW.company_id
      OR OLD.category <> NEW.category OR OLD.confidence <> NEW.confidence
      OR OLD.created_at <> NEW.created_at ) THEN
        RAISE EXCEPTION 'fact is immutable: append a new fact and set superseded_by';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER trg_fact_immutable
BEFORE UPDATE ON fact FOR EACH ROW
EXECUTE FUNCTION trg_fact_immutable_fn();
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS trg_fact_immutable ON fact;
DROP FUNCTION IF EXISTS trg_fact_immutable_fn();
DROP TABLE IF EXISTS fact;
DROP TABLE IF EXISTS company_location;
DROP TABLE IF EXISTS company;
-- +goose StatementEnd
