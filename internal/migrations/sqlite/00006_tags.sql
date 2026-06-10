-- +goose Up
-- +goose StatementBegin
CREATE TABLE tag (
    id    TEXT PRIMARY KEY,
    kind  TEXT NOT NULL CHECK (kind IN ('industry','region','signal','tech','size','theme')),
    value TEXT NOT NULL CHECK (length(trim(value)) > 0)
);
CREATE UNIQUE INDEX ux_tag ON tag(kind, value);

CREATE TABLE company_tag (
    company_id TEXT NOT NULL REFERENCES company(id) ON DELETE CASCADE,
    tag_id     TEXT NOT NULL REFERENCES tag(id) ON DELETE CASCADE,
    PRIMARY KEY (company_id, tag_id)
);
CREATE INDEX ix_company_tag_tag ON company_tag(tag_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS company_tag;
DROP TABLE IF EXISTS tag;
-- +goose StatementEnd
