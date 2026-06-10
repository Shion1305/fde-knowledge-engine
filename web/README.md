# fde-knowledge-engine — Web

`fde-knowledge-engine` の蓄積データ(企業分析 / AI改善機会 / 営業メール / 学習)を可視化する Next.js アプリ。**認証なし**(内部閲覧用)。

DB は抽象層 `lib/db/` 経由で読み取り、**今は SQLite / 将来 Postgres** に `DB_DRIVER` で切替できます。データは Go CLI 側が書き込み、この web は **読み取り専用**です。

## ビュー

| ページ | 内容 |
|---|---|
| `/` 企業一覧 | company を業種グループ/地域/ステータス/検索で絞り込み |
| `/companies/[id]` 企業詳細 | D1(分析・出典付き fact)+ D2(workflow → opportunity の3軸/priority/solution)+ D3(営業メールを送信者プロファイル+宛名で **render** プレビュー、grounding/fact citation 付き) |
| `/opportunities` 機会スコア | improvement_opportunity を priority 順に企業横断表示。workflow_type/scope/業種で絞り込み |
| `/lessons` 学習 | lessons_learned / v_lesson_rollup(interaction 蓄積後に埋まる) |

## ローカル実行

```sh
cd web
npm install            # better-sqlite3 の native ビルドあり
# Go CLI が作った DB を指す(既定は ../data/firm.db)
SQLITE_PATH=/path/to/firm.db npm run dev
# 本番ビルド
npm run build && SQLITE_PATH=/path/to/firm.db npm run start
```

ブラウザで http://localhost:3000 。

## 環境変数

| 変数 | 既定 | 説明 |
|---|---|---|
| `DB_DRIVER` | `sqlite` | `sqlite` または `postgres` |
| `SQLITE_PATH` | `../data/firm.db` | SQLite 使用時の DB パス(読み取り専用で開く) |
| `DATABASE_URL` | — | Postgres 使用時の DSN。`sslnegotiate=direct` 対応(下記) |

### 将来の Postgres 移行と `sslnegotiate=direct`

Go 側スキーマは Postgres 移植性を意識して設計済み。web 側は `DB_DRIVER=postgres` にして `DATABASE_URL` を渡すだけです:

```sh
DB_DRIVER=postgres \
DATABASE_URL="postgres://user:pass@host:5432/fde?sslmode=verify-full&sslnegotiate=direct" \
npm run start
```

`sslnegotiate=direct` は **PostgreSQL 17+ の直接 TLS ネゴシエーション**(従来の StartTLS 往復を省き、接続直後に TLS ハンドシェイク)。node-postgres は `sslnegotiate` を DSN から解釈しないため、`lib/db/postgres.ts` の `buildConfig` がこのパラメータを取り出して pg の TLS 設定に翻訳します(`direct` 指定で TLS を即時に張る)。`sslmode=verify-full`/`verify-ca` のときは証明書検証を有効化します。

> SQL は両方言で動く形(プレースホルダのみ `?`↔`$N` の差)で書いており、JSON カラム(placeholders/components 等)・boolean(0/1↔true/false)は各実装の mapper が吸収します。

## Docker

マルチステージ Dockerfile を同梱(standalone 出力。better-sqlite3 の native addon を含む)。

```sh
# build
docker build -t fde-knowledge-engine-web ./web

# run (SQLite: DB をマウント)
docker run --rm -p 3000:3000 \
  -e DB_DRIVER=sqlite -e SQLITE_PATH=/data/firm.db \
  -v /path/to/data:/data:ro \
  fde-knowledge-engine-web

# run (Postgres)
docker run --rm -p 3000:3000 \
  -e DB_DRIVER=postgres \
  -e DATABASE_URL="postgres://user:pass@host:5432/fde?sslmode=verify-full&sslnegotiate=direct" \
  fde-knowledge-engine-web
```

SQLite をマウントする場合は `:ro`(読み取り専用)で十分です。

## 注意

- メールの render(トークン置換)は Go の `internal/mcpserver/render.go` を TS に移植したもの(`lib/db/render.ts`)。挙動は同じ: `{{name|fallback}}` 文法、値があれば置換 → 無ければ fallback → どちらも無ければ未置換として警告表示。**書き込みは一切しません**。
- この web は読み取り専用。データ生成・更新は Go CLI(`research` / `log-interaction` / `sender-profile set` 等)で行います。
