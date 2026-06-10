-- +goose Up
-- +goose StatementBegin
CREATE TABLE pitch_kit (
    id         TEXT PRIMARY KEY,
    slug       TEXT NOT NULL UNIQUE,
    kind       TEXT NOT NULL CHECK (kind IN ('methodology','cta','signoff','opening','avoid')), -- 'avoid'=NG表現
    language   TEXT NOT NULL DEFAULT 'ja' CHECK (language IN ('ja','en')),
    body       TEXT NOT NULL CHECK (length(trim(body)) > 0),
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX ux_pitchkit_default ON pitch_kit(kind, language, is_default) WHERE is_default;
-- seed なし。内容は `pitch-kit set` CLI で人間が任意登録。
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS pitch_kit;
-- +goose StatementEnd
