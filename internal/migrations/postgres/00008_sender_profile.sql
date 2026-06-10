-- +goose Up
-- +goose StatementBegin
CREATE TABLE sender_profile (
    id             TEXT PRIMARY KEY,                 -- UUIDv7
    slug           TEXT NOT NULL UNIQUE,             -- 例 'default'; render-email --sender <slug>
    sender_org     TEXT NOT NULL,                    -- 送信者の所属団体名(人間が CLI で設定)
    sender_name    TEXT NOT NULL,                    -- 送信者氏名
    sender_title   TEXT NOT NULL,                    -- 送信者肩書
    sender_contact TEXT,                             -- 署名用連絡先(任意)
    is_default     BOOLEAN NOT NULL DEFAULT FALSE,
    created_at     TIMESTAMPTZ NOT NULL,
    updated_at     TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX ux_sender_default ON sender_profile(is_default) WHERE is_default;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS sender_profile;
-- +goose StatementEnd
