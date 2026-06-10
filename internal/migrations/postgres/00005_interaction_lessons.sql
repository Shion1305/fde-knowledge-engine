-- +goose Up
-- +goose StatementBegin
CREATE TABLE interaction (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES company(id) ON DELETE RESTRICT,
    email_id    TEXT REFERENCES outreach_email(id) ON DELETE RESTRICT,  -- 送った下書き
    kind        TEXT NOT NULL CHECK (kind IN ('sent','opened','replied','meeting','call','won','lost','no_response')),
    outcome     TEXT NOT NULL DEFAULT 'pending' CHECK (outcome IN ('pending','positive','neutral','negative')),
    occurred_at TIMESTAMPTZ NOT NULL,                  -- 人間記録の実時刻
    notes       TEXT,
    raw         JSONB NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX ix_interaction_company ON interaction(company_id);
CREATE INDEX ix_interaction_email   ON interaction(email_id);

CREATE TABLE interaction_opportunity (
    interaction_id TEXT NOT NULL REFERENCES interaction(id) ON DELETE CASCADE,
    opportunity_id TEXT NOT NULL REFERENCES improvement_opportunity(id) ON DELETE RESTRICT,
    PRIMARY KEY (interaction_id, opportunity_id)
);
-- +goose StatementEnd

-- lessons_learned: 一般化・企業横断。nullable scope_* = ワイルドカード(緩やかに degrade)。
-- +goose StatementBegin
CREATE TABLE lessons_learned (
    id                    TEXT PRIMARY KEY,
    scope_industry        TEXT,                    -- nullable = ワイルドカード
    scope_region          TEXT,
    scope_workflow_type   TEXT,                    -- workflow.workflow_type 語彙に一致
    lesson                TEXT NOT NULL CHECK (length(trim(lesson)) > 0),
    polarity              TEXT NOT NULL CHECK (polarity IN ('what_landed','what_failed','neutral')),
    support_count         INTEGER NOT NULL DEFAULT 1 CHECK (support_count > 0),
    source_interaction_id TEXT REFERENCES interaction(id) ON DELETE SET NULL,
    last_seen_at          TIMESTAMPTZ NOT NULL,
    created_at            TIMESTAMPTZ NOT NULL,
    updated_at            TIMESTAMPTZ NOT NULL
);
CREATE INDEX ix_lessons_scope ON lessons_learned(scope_industry, scope_region, scope_workflow_type);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS lessons_learned;
DROP TABLE IF EXISTS interaction_opportunity;
DROP TABLE IF EXISTS interaction;
-- +goose StatementEnd
