-- +goose Up
-- +goose StatementBegin
CREATE TABLE analysis (
    id             TEXT PRIMARY KEY,
    company_id     TEXT NOT NULL REFERENCES company(id) ON DELETE RESTRICT,
    version        INTEGER NOT NULL CHECK (version > 0),
    is_current     BOOLEAN NOT NULL DEFAULT TRUE,
    summary        TEXT NOT NULL CHECK (length(trim(summary)) > 0),
    business_model TEXT,
    tech_maturity  TEXT CHECK (tech_maturity IN ('low','medium','high','unknown') OR tech_maturity IS NULL), -- it_digital_signals はここ(Factでなく)
    structured     JSONB NOT NULL DEFAULT '{}',
    created_at     TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX ux_analysis_current ON analysis(company_id) WHERE is_current;
CREATE UNIQUE INDEX ux_analysis_version ON analysis(company_id, version);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS analysis;
-- +goose StatementEnd
