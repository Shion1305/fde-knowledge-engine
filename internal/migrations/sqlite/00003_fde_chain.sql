-- +goose Up
-- workflow_type は参照テーブル(§9 D1; CHECK enum だと追加毎にテーブル再構築。14社1バッチで
-- 8値不足が判明 = 開放系)。追加は seed-insert のみ。Go ハンドラが is_active=1 の code を検証。
-- 集計/lessons の安定 JOIN キーとしての性質は参照テーブルでも保たれる。
-- +goose StatementBegin
CREATE TABLE workflow_type (
    code      TEXT PRIMARY KEY,
    label     TEXT NOT NULL,
    wf_group  TEXT NOT NULL CHECK (wf_group IN ('ops','sales','production','service','compliance','media','other')),
    is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0,1))
);
INSERT INTO workflow_type (code, label, wf_group) VALUES
    -- §2(10社)実証の基本16値:
    ('estimating_quoting','見積・原価計算','sales'),
    ('production_scheduling','生産計画・工程管理(工場内)','production'),
    ('qc_inspection','品質検査・記録','production'),
    ('design_cad','設計・CAD/CAM/CAE','production'),
    ('inquiry_handling','問い合わせ一次対応','ops'),
    ('procurement','調達・仕入れ','ops'),
    ('inventory','在庫管理','ops'),
    ('order_fulfillment','受注〜出荷','ops'),
    ('invoicing_billing','請求・課金','ops'),
    ('maintenance','保守・予知保全','service'),
    ('recruiting','採用','ops'),
    ('compliance_reporting','法令・環境報告(旧 compliance_env_reporting)','compliance'),
    ('marketing_sns','マーケ・SNS集客','sales'),
    ('import_export_customs','輸出入・通関','ops'),
    ('accounting','会計・経理','ops'),
    ('other','その他','other'),
    -- §2.5(14社)で不足判明し追加(各 evidence は §2.5 表):
    ('field_service_dispatch','現場作業・巡回・据付管理(現場系)','service'),  -- 5社
    ('regulatory_permit_compliance','許認可・補助金・入札資格維持','compliance'),  -- 4社
    ('technical_translation','技術翻訳・多言語化','ops'),                        -- 3社
    ('technical_documentation','技術文書・マニュアル制作','ops'),
    ('content_media_production','番組・メディア制作・編成','media'),            -- 2社
    ('dispatch_staffing','登録スタッフ招集・シフト・アサイン(≠採用)','service'),-- 2社
    ('service_provisioning','開通・プロビジョニング(通信)','service'),          -- 厚木
    ('network_ops','ネットワーク運用・障害対応','service'),
    ('subscriber_lifecycle','加入者ライフサイクル管理','service'),
    ('ip_licensing_mgmt','特許・IPライセンス・ロイヤリティ管理','ops'),          -- テイクティ
    ('care_visit_scheduling','福祉・訪問/外出支援スケジューリング','service');   -- C-Design CLARAS
-- (旧 'compliance_env_reporting' を参照する既存データがあれば alias 行で移行)
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE workflow (
    id            TEXT PRIMARY KEY,
    company_id    TEXT NOT NULL REFERENCES company(id) ON DELETE RESTRICT,
    name          TEXT NOT NULL CHECK (length(trim(name)) > 0),   -- 例 '見積もり作成'
    name_norm     TEXT NOT NULL DEFAULT '',                       -- dedup 用
    workflow_type TEXT NOT NULL REFERENCES workflow_type(code),   -- 参照テーブル。Go が is_active=1 を検証
    -- scope: 改善対象が自社内オペか / 顧客に売るサービスか / 自社製品か(§2.5 Cluster A, §9 D2)。
    -- BPO・受託・SaaS は client_delivered/product_embedded。FDE の提案 angle が根本的に異なる軸。
    scope         TEXT NOT NULL DEFAULT 'internal_ops'
                    CHECK (scope IN ('internal_ops','client_delivered','product_embedded')),
    description   TEXT NOT NULL CHECK (length(trim(description)) > 0),
    current_state TEXT,                                            -- as-is プロセス
    is_active     INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0,1)),
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
CREATE INDEX ix_workflow_company ON workflow(company_id) WHERE is_active = 1;
CREATE INDEX ix_workflow_type    ON workflow(workflow_type);
CREATE INDEX ix_workflow_scope   ON workflow(scope);
CREATE UNIQUE INDEX ux_workflow_dedup ON workflow(company_id, workflow_type, name_norm) WHERE is_active = 1;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE improvement_opportunity (
    id          TEXT PRIMARY KEY,
    workflow_id TEXT NOT NULL REFERENCES workflow(id) ON DELETE RESTRICT,
    company_id  TEXT NOT NULL REFERENCES company(id) ON DELETE RESTRICT,  -- 企業横断ランク用 denorm
    title       TEXT NOT NULL CHECK (length(trim(title)) > 0),
    rationale   TEXT NOT NULL CHECK (length(trim(rationale)) > 0),
    -- 3軸スコア、整数 1..5; 意味はプロンプトで固定。
    impact      INTEGER NOT NULL CHECK (impact      BETWEEN 1 AND 5),  -- 業務削減効果
    confidence  INTEGER NOT NULL CHECK (confidence  BETWEEN 1 AND 5),  -- 分析の確信度
    feasibility INTEGER NOT NULL CHECK (feasibility BETWEEN 1 AND 5),  -- FDE実装の現実性
    -- 加重和 priority(impact主導; 緩やかに degrade)。0..100: ((impact*2+conf+feas)*5)/4
    priority    INTEGER GENERATED ALWAYS AS (((impact*2 + confidence + feasibility) * 5) / 4) STORED,
    status      TEXT NOT NULL DEFAULT 'proposed'
                  CHECK (status IN ('proposed','pitched','validated','won','rejected')),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX ix_oppo_workflow ON improvement_opportunity(workflow_id);
CREATE INDEX ix_oppo_company  ON improvement_opportunity(company_id, priority DESC);
-- +goose StatementEnd

-- proposed_solution: 独立テーブル、opportunity と 1:1(独自ライフサイクル/再利用シーム)。
-- +goose StatementBegin
CREATE TABLE proposed_solution (
    id             TEXT PRIMARY KEY,
    opportunity_id TEXT NOT NULL UNIQUE REFERENCES improvement_opportunity(id) ON DELETE RESTRICT,
    headline       TEXT NOT NULL CHECK (length(trim(headline)) > 0),
    detail         TEXT NOT NULL CHECK (length(trim(detail)) > 0),
    components     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(components)),
    tech_stack     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tech_stack)),
    est_effort     TEXT CHECK (est_effort IN ('S','M','L','XL') OR est_effort IS NULL),
    created_at     TEXT NOT NULL
);
-- +goose StatementEnd

-- evidence: 全 opportunity はソース付き fact で裏付け必須。fact_id RESTRICT(不変fact倫理)。
-- +goose StatementBegin
CREATE TABLE opportunity_evidence (
    opportunity_id TEXT NOT NULL REFERENCES improvement_opportunity(id) ON DELETE CASCADE,
    fact_id        TEXT NOT NULL REFERENCES fact(id) ON DELETE RESTRICT,
    note           TEXT,
    created_at     TEXT NOT NULL,
    PRIMARY KEY (opportunity_id, fact_id)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS opportunity_evidence;
DROP TABLE IF EXISTS proposed_solution;
DROP TABLE IF EXISTS improvement_opportunity;
DROP TABLE IF EXISTS workflow;
DROP TABLE IF EXISTS workflow_type;
-- +goose StatementEnd
