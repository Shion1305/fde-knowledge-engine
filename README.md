# fde-knowledge-engine-mcp

AIで営業先企業をリサーチし、業務ワークフローから **AI改善機会** を見つけ、企業ごとにカスタマイズした **営業メール下書き** を生成・蓄積する、FDE (Forward Deployed Engineering) 向けナレッジベース。

単一の Go バイナリが **MCP stdio サーバー** と **CLI** を兼ねます。CLI が pluggable なコーディングエージェント(`claude` / `codex`)を起動し、エージェントはこのバイナリの MCP サーバーに接続し直して、構造化されたリサーチ結果を保存します。データは企業横断の学習ナレッジベースとして蓄積されます。

> 設計の単一情報源は [`DESIGN.md`](./DESIGN.md)(実企業24社のリサーチで検証・補正済み)。

## 何をするか

`fde-knowledge-engine research "<企業に関するフリーテキスト>"` を実行すると、1リサーチタスクで **3つの成果物** を生成・永続化します:

- **D1 包括的企業分析** — `fact`(客観・出典必須・不変)+ `analysis`(AI解釈・バージョン管理)
- **D2 AI改善機会分析** — `workflow`(業務工程)→ `improvement_opportunity`(impact / confidence / feasibility の3軸スコア)→ `proposed_solution`(1:1)+ `opportunity_evidence`(fact 参照)
- **D3 カスタマイズ営業メール下書き** — `outreach_email`(テンプレート・バージョン管理)を opportunity に grounding し、本文が引用した fact を citation

最終ゴールは、企業分析を踏まえた営業メールを送ること。メール送信自体は人間が行い、結果を `interaction` として記録すると、`lessons_learned` に一般化されて次のリサーチに還元されます(学習フライホイール)。

## アーキテクチャ

```
fde-knowledge-engine research "<freetext>"  [--engine claude|codex]
        │
        ▼  ResearchRunner アダプタが agent CLI を起動(既定 claude)。
        │  ユーザー設定は一切触らず ephemeral に MCP サーバーを配線。
        ▼
agent が `fde-knowledge-engine serve --agent-mode` (MCP stdio) に接続し、
D1/D2/D3 ツールを順に呼んで保存:

  STEP 0  ORIENT(読)  find_company · get_research_brief · find_similar_companies
                       · search_lessons · what_landed
  STEP 1  D1  upsert_company              → company_id(二段dedup・低確信度はメールゲート)
  STEP 2  D1  save_facts (batch)          → fact_ids[](出典必須・不変)
  STEP 3  D1  save_analysis               → analysis_id(version・1 current)
  STEP 4  D2  save_workflow_opportunities → opportunity_ids(workflow+opp+solution+evidence を1tx)
  STEP 5  D3  save_outreach_email         → email_id(テンプレ+grounding+fact citation)

  (人間/CLI のみ・agent には不可視)
          log_interaction → roll_up_lessons → lessons_learned
          render-email(テンプレ→送信者/宛名を置換、読み取り専用)
```

### パッケージ構成(依存は一方向)

```
cmd → {research, mcpserver, store};  mcpserver/store → domain;  research → config/prompt
```

| パッケージ | 役割 |
|---|---|
| `internal/domain` | 純粋な型 + `Repository`/`Similarity` インターフェース(SQL/MCP を import しない)。UUIDv7 採番 |
| `internal/store` | SQLite 実装(modernc.org/sqlite, pure-Go, WAL, single writer)。二段dedup・不変fact・企業跨ぎ grounding ガード・代表値ミラー同期 |
| `internal/migrations` | goose v3 マイグレーション(`//go:embed`)。スキーマで整合性を強制 |
| `internal/mcpserver` | MCP ツール層(go-sdk)。agent-mode でのツール withholding、テンプレート render エンジン |
| `internal/research` | エンジンアダプタ(`claude` + `codex`、`init()` 自己登録)。ユーザー設定非汚染の ephemeral 配線 |
| `internal/cmd` | cobra CLI |

将来の差し替えはシーム単位: SQLite→Postgres は `store/` のみ、新エンジンは `research/` に1ファイル追加、ベクトル検索は新しい `domain.Similarity` 実装。

### スキーマで強制する整合性

- **出典なし fact は物理的に挿入不可**(`source_url` NOT NULL + CHECK)
- **fact は不変** — 訂正は新規 fact を append し supersede チェーンを張る(BEFORE-UPDATE トリガー)
- **analysis / email は 1 current**(部分ユニーク索引)、バージョン管理
- **企業跨ぎの grounding / citation を拒否**(FK では防げない箇所をリポジトリ層で検証)
- **priority は生成列** `((impact*2 + confidence + feasibility) * 5) / 4`

## 前提

- Go 1.26+
- リサーチを実走するなら `claude` または `codex` CLI(認証済み)。スキーマ操作・render だけならエンジンは不要。

## ビルド

```sh
go build -o fde-knowledge-engine .
go test ./...      # ユニット + 統合テスト
```

ライブのエンジン疎通テスト(実際に CLI を起動)は `FIRM_LIVE_TEST=1` を付けたときのみ走ります:

```sh
FIRM_LIVE_TEST=1 go test ./internal/cmd/ -run TestUserConfigUntouched
```

## 使い方

### 1. リサーチ(D1/D2/D3 を生成)

```sh
# 既定エンジン(claude)で実行
fde-knowledge-engine research "神奈川県横浜市の造園会社 株式会社○○"

# codex で実行
fde-knowledge-engine --engine codex research "..."

# 拡張プロンプトと配線内容だけ確認(起動しない)
fde-knowledge-engine research "..." --dry-run
```

`--db <path>`(既定 `data/firm.db`)で DB を指定。起動時に自動マイグレーションします。

### 2. 送信者プロファイル(メール render に必要)

メール本文は送信者・宛名を実名で持たず placeholder トークン(`{{sender_org}}` 等)を保持します。実値はここで設定し、render 時に差し込みます(**agent には不可視 = credential 捏造を物理的に防止**)。

```sh
fde-knowledge-engine sender-profile set --slug default \
  --org "<送信者団体>" --name "<氏名>" --title "<肩書>" --default
fde-knowledge-engine sender-profile list
```

### 3. メールを render(送信時の置換、読み取り専用)

```sh
# 宛名を指定
fde-knowledge-engine render-email --company <company_id> --sender default --recipient "平松"

# 宛名省略 → {{recipient_name|ご担当者様}} の fallback が発火
fde-knowledge-engine render-email --company <company_id> --sender default
```

render は **一切書き込まず、新しいバージョンも作りません**。未置換トークンが残ると非0終了します。

### 4. 学習ループ(実商談結果の記録と一般化)

```sh
# 実際の結果を記録(人間/CLI のみ)
fde-knowledge-engine log-interaction --company <id> --email <id> \
  --kind won --outcome positive --opportunity <opp_id>

# (industry_group, prefecture, workflow_type) ごとに lessons_learned へ集計
fde-knowledge-engine roll-up-lessons
```

次回以降の `get_research_brief` / `search_lessons` / `what_landed` にこの学習が反映されます。

### 5. その他

```sh
fde-knowledge-engine doctor                 # エンジン疎通 + ephemeral 配線をライブ検証
fde-knowledge-engine migrate up|down|status # マイグレーション操作
fde-knowledge-engine pitch-kit set ...      # 任意の参考スニペット(空でも可)
fde-knowledge-engine serve                  # MCP stdio サーバー(通常は research が自動起動)
```

## エンジン分離の保証(ユーザー設定を触らない)

リサーチは外部 CLI を起動しますが、**`~/.codex/config.toml` も `~/.claude.json`(の MCP / 設定)も書き換えません**。各エンジンは ephemeral・プロセスローカルな設定だけで配線します:

- **claude:** `claude -p "<prompt>" --mcp-config <一時ファイル> --strict-mcp-config --setting-sources ""` — 一時 JSON が `fde-knowledge-engine serve` を指し、ユーザー設定は読み込みも書き込みもしない。
- **codex:** 認証は本物の `CODEX_HOME`(`auth.json`)を使いつつ、MCP サーバー登録と承認は `-c` オーバーライド(`mcp_servers.fde-knowledge-engine.*`, `default_tools_approval_mode="approve"`)のみ。`-c` は CLI 限定で `config.toml` に永続化されない。

> 注: `claude` CLI は実行のたびに自身の内部キャッシュ欄(`cachedGrowthBookFeaturesAt`)を更新します。これは CLI 自身の bookkeeping であり、本ツールが書き込む MCP / 設定の内容は一切変わりません。`internal/cmd/config_safety_test.go` がこれを意味的に検証します。

## 監査と provenance

任意のメール下書きから完全な根拠チェーンを辿れます:

```
email → email_grounding(rank=1) → improvement_opportunity → proposed_solution
      → workflow.workflow_type → company.industry/region
email → email_fact_citation → fact → source_url
```

`v_email_provenance` / `v_email_fact_provenance` / `v_lesson_rollup` ビューが用意されています。

## ライセンス

未定。
