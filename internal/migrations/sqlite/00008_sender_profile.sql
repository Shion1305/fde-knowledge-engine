-- +goose Up
-- +goose StatementBegin
CREATE TABLE sender_profile (
    id             TEXT PRIMARY KEY,                 -- UUIDv7
    slug           TEXT NOT NULL UNIQUE,             -- 例 'default'; render-email --sender <slug>
    sender_org     TEXT NOT NULL,                    -- 送信者の所属団体名(人間が CLI で設定)
    sender_name    TEXT NOT NULL,                    -- 送信者氏名
    sender_title   TEXT NOT NULL,                    -- 送信者肩書
    sender_contact TEXT,                             -- 署名用連絡先(任意)
    is_default     INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0,1)),
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_sender_default ON sender_profile(is_default) WHERE is_default = 1;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS sender_profile;
-- +goose StatementEnd
