# fde-knowledge-engine — Web

`fde-knowledge-engine` の蓄積データ(企業分析 / AI改善機会 / 営業メール / 学習)を可視化する Next.js アプリ。**認証なし**(内部閲覧用)。

DB は抽象層 `lib/db/` 経由で読み取り、接続先は **Postgres**(`DATABASE_URL`)です。データは Go CLI 側が書き込み、この web は **読み取り専用**です。

## ビュー

| ページ | 内容 |
|---|---|
| `/` 企業一覧 | company を業種グループ/地域/ステータス/検索で絞り込み |
| `/companies/[id]` 企業詳細 | D1(分析・出典付き fact)+ D2(workflow → opportunity の3軸/priority/solution)+ D3(営業メールを送信者プロファイル+宛名で **render** プレビュー、grounding/fact citation 付き) |
| `/opportunities` 機会スコア | improvement_opportunity を priority 順に企業横断表示。workflow_type/scope/業種で絞り込み |
| `/lessons` 学習 | lessons_learned / v_lesson_rollup(interaction 蓄積後に埋まる) |

## ローカル実行

`DATABASE_URL` はリポジトリ直下の `.env` から読み込みます(`.env.example` をコピーして設定)。`.env` は **gitignore** 済みで、認証情報を含むためコミットされません。環境変数 `DATABASE_URL` が直接渡された場合はそちらが優先されます。

```sh
cd web
npm install
# DATABASE_URL はリポジトリ直下の .env から自動で読み込む
npm run dev
# 本番ビルド
npm run build && npm run start
# 直接渡す場合(.env より優先)
DATABASE_URL="postgresql://user:pass@host:5432/fde?sslmode=verify-full&sslnegotiate=direct" npm run start
```

ブラウザで http://localhost:3000 。

## 環境変数

| 変数 | 既定 | 説明 |
|---|---|---|
| `DATABASE_URL` | リポジトリ直下 `.env` | Postgres DSN(唯一の接続先)。`sslnegotiate=direct` 対応(下記) |
| `FDE_JOB_NAMESPACE` | (Pod の namespace) | リサーチ/codex-login Job を作成する namespace。クラスタでは Downward API で注入 |
| `FDE_RUNNER_IMAGE` | (なし・必須) | Job が実行する runner イメージ(Go バイナリ + codex CLI) |
| `FDE_CODEX_HOME_PVC` | `codex-home` | `CODEX_HOME` にマウントする PVC 名(auth.json を永続化) |
| `FDE_DB_SECRET_NAME` | `fde-knowledge-engine-db-credentials` | Job が `DATABASE_URL` を参照する Secret 名 |
| `FDE_DB_SECRET_KEY` | `DATABASE_URL` | 上記 Secret のキー |

> `FDE_*` はクラスタ内でのリサーチ実行(下記「リサーチ実行」)にのみ必要。ローカルで可視化だけを動かす場合は不要です。

### `sslnegotiate=direct`

`sslnegotiate=direct` は **PostgreSQL 17+ の直接 TLS ネゴシエーション**(従来の StartTLS 往復を省き、接続直後に TLS ハンドシェイク)。node-postgres は `sslnegotiate` を DSN から解釈しないため、`lib/db/postgres.ts` の `buildConfig` がこのパラメータを取り出して pg の TLS 設定に翻訳します(`direct` 指定で TLS を即時に張る)。`sslmode=verify-full`/`verify-ca` のときは証明書検証を有効化します。

> Go 側スキーマは Postgres 互換で設計済み。SQL のプレースホルダは `$N`、JSON カラム(placeholders/components 等)・boolean は `lib/db/postgres.ts` の mapper が吸収します。

## Docker

マルチステージ Dockerfile を同梱(standalone 出力、pure-JS のみ。native addon なし)。`DATABASE_URL` は認証情報を含むためイメージには焼き込まず、実行時に渡します。

```sh
# build
docker build -t fde-knowledge-engine-web ./web

# run
docker run --rm -p 3000:3000 \
  -e DATABASE_URL="postgresql://user:pass@host:5432/fde?sslmode=verify-full&sslnegotiate=direct" \
  fde-knowledge-engine-web
```

## リサーチ実行(クラスタ内・隔離環境)

CLI を直接叩かずに、Web からリサーチを起動できます。Web は **K8s Job を1件ずつ生成**し、runner イメージ(Go バイナリ + codex CLI)が隔離環境でリサーチを実行します(`lib/k8s/`)。

| API | 動作 |
|---|---|
| `POST /api/research` `{freeText}` | リサーチ Job を起動(202)。別の CODEX_HOME Job が実行中なら 409 |
| `GET /api/research` | リサーチ Job 一覧(新しい順) |
| `GET /api/research/:id?tail=N` | 1 Job の状態 + ログ末尾 |
| `GET /api/codex-auth` | codex 認証状態(直近 codex-login Job から推定) |
| `POST /api/codex-auth/login` | device-code 認証 Job を起動(202 / 409) |
| `GET /api/codex-auth/login/:id` | 認証 URL・ワンタイムコード・完了状態 |

### codex 認証(device-code)

codex の認証(`auth.json`)は **共有 PVC(`CODEX_HOME`)** に永続化し、Vault/Secret は使いません。認証が切れたら `POST /api/codex-auth/login` で device-code Job を起動 → `GET /api/codex-auth/login/:id` が返す URL を自分の端末で開き、ワンタイムコードを入力して承認 → `auth.json` が PVC に書かれ、以降のリサーチ Job が利用します。**事前に ChatGPT 側で device-code login を有効化**しておく必要があります。

> CODEX_HOME PVC は ReadWriteOnce のため、リサーチ/codex-login Job は **同時に1つだけ**(`fde.shion1305.com/codex-home` ラベルで直列化)。runner 内では Job/コンテナが隔離境界なので codex は `sandbox_mode=danger-full-access` で実行します(`FDE_CODEX_SANDBOX_MODE`)。

## 注意

- メールの render(トークン置換)は Go の `internal/mcpserver/render.go` を TS に移植したもの(`lib/db/render.ts`)。挙動は同じ: `{{name|fallback}}` 文法、値があれば置換 → 無ければ fallback → どちらも無ければ未置換として警告表示。**書き込みは一切しません**。
- データの **可視化は読み取り専用**(`lib/db/`)。データ生成・更新は Go CLI(`research` / `log-interaction` / `sender-profile set` 等)、または上記「リサーチ実行」API 経由で行います。
