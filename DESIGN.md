# fde-knowledge-engine-mcp — 設計書 (DESIGN.md)

> AIで営業先企業をリサーチし、業務ワークフローからAI改善機会を見つけ、カスタマイズした営業メール下書きを生成・蓄積する FDE 向けナレッジベース。

このドキュメントは設計の単一情報源。実装はここから着手する。2つの設計ワークフロー(FDEデータモデル競合設計、実企業リサーチによるスキーマ逆算)と、複数回のユーザー意思決定を統合したもの。スキーマは実企業 **24社**(名前のみ10社 + URL/業種既知14社)の並行リサーチで検証・補正済み(§2, §2.5)。

---

## 0. 目的とFDEワークフロー

**チーム目的**: FDE (Forward Deployed Engineering)。営業先 SMB の業務ワークフローのうち AI で改善できるものを見つけ、ソリューションを提供する。最終ゴールは**企業ごとにカスタマイズした営業メールを送ること**。DB は企業横断の学習ナレッジベースとして機能する。

**Codex/Claude への1リサーチタスク = 3成果物 (D1/D2/D3) を生成・永続化:**
- **D1 包括的企業分析** — `fact`(客観・ソース必須・不変) + `analysis`(AI解釈・バージョン管理)
- **D2 AI改善機会分析** — `workflow`(業務工程) → `improvement_opportunity`(3軸スコア) → `proposed_solution`(1:1) + `opportunity_evidence`(fact参照)
- **D3 カスタマイズ営業メール** — `outreach_email`(下書き・バージョン管理・1current) を opportunity に紐づけて grounding

```
fde-knowledge-engine research "<企業に関するフリーテキスト>"  [--engine claude|codex]
        │
        ▼
ResearchRunner アダプタが agent CLI を起動 (既定 claude)。このバイナリの `serve`
MCP stdio サーバーを、ユーザー設定を触らずに配線 (codex=一時CODEX_HOME+-c / claude=
inline --mcp-config + --strict-mcp-config + --setting-sources "")。
        │
        ▼
agent が `fde-knowledge-engine serve` に接続し、以下の順で MCP ツールを呼ぶ:

  STEP 0  ORIENT(読)  find_company → get_research_brief (既存なら)
                       find_similar_companies · search_lessons · what_landed
  STEP 1  D1  upsert_company             → company_id
  STEP 2  D1  save_facts (batched)       → fact_ids[]   (ソース必須・不変)
  STEP 3  D1  save_analysis              → analysis_id  (バージョン・1 current)
  STEP 4  D2  save_workflow_opportunities (1回の batched call)
                  → workflow + improvement_opportunity + proposed_solution(1:1)
                    + opportunity_evidence(→facts)
                  → opportunity_ids_by_workflow{name: [opp_id...]}
  STEP 5  D3  save_outreach_email (バージョン・下書きのみ)
                  grounding=[{opportunity_id (step4の返り値), rank, pitch_angle}]
                  → email_id

  (後で・人間/CLIのみ — agent には不可視)
          log_interaction → 実商談結果 → roll_up_lessons → lessons_learned
```

**メールが opportunity id を引用する仕組み(load-bearing)**: opportunity id は `save_workflow_opportunities` がサーバー側で採番して返す。agent はその id だけを `save_outreach_email` の `grounding[]` に渡す。`email_grounding.opportunity_id` は FK なので幻覚 id は挿入失敗。さらに `save_outreach_email` は grounding 対象 opportunity の `company_id` がメールの `company_id` と一致するか検証(FK だけでは防げない企業跨ぎ grounding を捕捉)。結果、任意の下書きから `email → email_grounding(rank=1) → improvement_opportunity → proposed_solution → workflow.workflow_type → company.industry/region` と `opportunity_evidence → fact → source_url` まで完全に辿れる(§4 の provenance view、§7 の学習 rollup)。

---

## 1. 確定済み決定(再議論しない)

| 項目 | 決定 |
|---|---|
| 言語 | **Go**。単一バイナリ = MCP stdio サーバー(`serve`)+ CLI |
| DB | **SQLite** (modernc.org/sqlite, pure-Go, WAL)。repository 層で抽象化し将来 Postgres へ |
| Migration | **pressly/goose** v3。`//go:embed` 埋め込み + 起動時オート + `migrate` サブコマンド。dialect 別ディレクトリ |
| PK | **UUIDv7** (`uuid.NewV7()`)、Go側で採番、TEXT、時系列ソート可、移行可 |
| 入口 | `fde-knowledge-engine research "<freetext>"` |
| エンジン | **ResearchRunner アダプタ**で codex / claude 切替 (`--engine`/`FIRM_ENGINE`、既定 **claude**)。新エンジンは1ファイル追加 |
| 連携 | agent がこのバイナリの `serve` MCP サーバーに接続し直接ツールを呼んで保存 |
| ユーザー設定 | **絶対に触らない**。`~/.codex/config.toml` も `~/.claude.json` も不変。起動時一時注入のみ。mtime スナップショットテストで証明 |
| 整合性 | **スキーマで強制**。ソースなし Fact は物理的に挿入不可、Fact 不変(トリガー)、Analysis/Email は 1 current(部分ユニーク)。全て modernc + goose v3 で実機検証済み |
| MCP SDK | `github.com/modelcontextprotocol/go-sdk` v1.x。`mcp.NewServer` + `mcp.AddTool[In,Out]`(struct からスキーマ自動導出)+ `server.Run(ctx, &mcp.StdioTransport{})`。論理失敗=`res.SetError`(モデルが自己修正)、システム失敗=Go `error` |
| 検索 | **単純な SQL フィルタのみ**(get/list/industry/region/tags/score/workflow_type)。全文検索・ベクトルは無し。`domain.Similarity` は将来シーム |
| 評価軸 | improvement_opportunity を **impact / confidence / feasibility** の3軸(各1-5)でスコア。緊急度は不採用 |
| 業務WF | **独立層**として保持: company → workflow → improvement_opportunity → proposed_solution → outreach_email |
| メール | **下書き保存のみ**。送信は人間。送信結果は interaction で記録。`approved`/`archived` で将来の送信自動化に余地 |
| 重複 | **エージェントに任せる**(find_company + upsert を提供) |
| 揮発属性 | 従業員数/資本金/認証/設備は **Fact 行(出典+as_of付き)+ 代表値カラムの両方**。食い違う値も併存し、表示用は代表値 |
| 低確信度 | `identity_confidence < 0.70` の企業は**保存するがメール生成をゲート**(人間の企業特定を待つ)。同名候補は `data.identity_notes` に記録 |

---

## 2. 実企業10社リサーチが教えた事実(スキーマの根拠)

机上設計を避けるため、実在の営業先候補10社(千代田工業・栄高工業・エスピード・ホウコーポレーション・グローバルインデックス・ベイテクノロジーズ・フラワーふじ・細川樹脂・グローカリズム・シーアイエス)を subagent で並行リサーチし、属性ごとに `value/source_url/found` を取得。**業種はバラバラ**(自動車部品/精密板金/中古車販売/音響輸入/PR配信SaaS/AV機器卸/生花/樹脂/マーケ/カメラ製造)で、金属加工特化の設計は誤りと判明。

### 属性取得率(n=10)と保存方針

| 属性 | found/10 | 保存方針 | 根拠 |
|---|---|---|---|
| website | 10/10 | **カラム昇格** | 全社。enrichment の起点 |
| industry | 10/10 | **カラム昇格**(raw + `industry_norm`) | 主セグメント軸。業種で WF が分岐 |
| sub_industry / business_description / products_services | 10/10 | **JSON `raw`** | 全社あるが長文・非検索キー。WF/機会の LLM 入力 |
| location_hq | 10/10 | **分解してカラム**(`prefecture` + `address_hq`) | dedup と地域フィルタに必須 |
| founded_year | 10/10 | **カラム昇格** | 安いソート可 int。創業/設立の生文字列は fact に |
| representative | 10/10 | **Fact + 代表値ミラー** | 客観・出典あり・変化する |
| phone | 10/10 | JSON `raw` | 一部 stale。連絡先で検索キーでない |
| corporate_number(法人番号) | **9/10** | **カラム昇格(UNIQUE・nullable)** | 最も権威ある dedup キー。栄高のみ欠落 → 唯一キー化は不可 |
| email | 8/10 | JSON `raw` | 営業に有用だが検索軸でない |
| capital(資本金) | 8/10 | **Fact + 代表値** | 客観・時点性(栄高「1996増資」) |
| employee_count(従業員数) | 7/10 | **Fact + 代表値カラム** | 出典で食い違う(CIS 91/94/96名・千代田 433 vs 493)。Fact なら併存可 |
| recruiting_status | 6/10 | **Fact**(+ `data.is_hiring` 派生) | 時点性高(404/終了が4件)。営業タイミング信号 |
| equipment_facilities | 5/10 → 14社で~8/14 | **Fact** | ~~製造業のみ~~ **誤り**: 北湘(ジム/事務所)・厚木(FTTH/ヘッドエンド)・C-Design(福祉施設CLARAS)・アップコン(建設R&D)も保有。製造+建設+設備+通信で出現(§9 D9c) |
| social_media | 5/10 | JSON `raw` | URL 配列、非検索 |
| certifications | 4/10 → 14社で7/14 | **Fact**(種別を分割) | ISO だけでない。建設/設備は**法的許認可**(建設業許可・指定給水装置・消防表示登録)+**個人国家資格**(施工管理技士・消防設備士)を持つ → `cert`/`license`/`qualification` に分割(§9 D6) |
| key_customers | 3/10 | **Fact**(低収量) | HOHは過去取引先。出典+as_of で注記 |
| **annual_revenue(売上)** | **1/10** | **Fact(実質取得不可)** | 千代田のみ。非上場SMBは取れない。**プロンプトでも追わせない** |
| it_digital_signals | 10/10 | **Analysis / JSON(Factにしない)** | 「DX成熟度低い」は解釈であって客観事実でない。Fact規律を汚さない |
| identity_confidence | 10/10 | **カラム昇格** | パイプライン制御。<0.70 はメール生成ゲート |
| query_name / canonical_name | 10/10 | **両方カラム昇格** | 原クエリ文字列と解決名の両方が dedup/表示に必要 |

### dedup 戦略(二段構え) — 同名異社問題への対処

実データは2つの失敗モードを示した: ①低確信度の同名衝突(千代田 0.55 で同名4社以上、エスピード 0.60、CIS 0.62 で名古屋SIerと別法人)、②権威キーはほぼ常に存在(法人番号 9/10)。

1. **主キー(存在時)**: `corporate_number`(13桁 NTA 法人番号)に UNIQUE(nullable)。取得できれば全 merge を支配。
2. **フォールバック(法人番号 NULL 時)**: `(name_norm, prefecture)` の部分ユニーク。`name_norm` は 株式会社/有限会社/全半角/空白/大小を正規化。地域必須(同名が全国に居るため)。

`identity_confidence` をゲート列にし、<0.70(実データで3/10)は outreach_email ステージへ自動前進させない。同名候補リストや登記住所≠営業所(HOH:渋谷 vs 鎌倉)の矛盾は `data.identity_notes` に保存して人間が裁定。

### workflow_type 語彙の実証

約85個の候補業務をクラスタリングすると安定した語彙が出現し、FDEモデルの enum を裏付けた。特に **`inquiry_handling`(問い合わせ一次対応)は10/10全社**に存在 = 最も汎用性の高い AI 機会。設備・認証は製造業+建設/設備/通信で出現(後述 §2.5 で「製造業のみ」を是正)。

---

## 2.5 実企業14社(URL/業種既知)のストレステスト

2回目の検証として、**公式URL・業種・サブ業種が事前に与えられた14社**(C-Design/アップコン/インフォコムス/オフィスリバティ/テイクティ/ナリタ工業/ヘルシーコーヨー/三和マニュアルシステムズ/令和/伸和工業/北湘防災/厚木伊勢原CATV/大野設備/富士精工 — BPO/建設/電子部品/広告/印刷/EC/通信/金属加工/機械と多様)をリサーチし、§3-§7のスキーマに**実際にマッピングしてみて壊れる点**を収集した。

### URL既知が変えたこと(前回 名前のみ10社 との比較)

- **URL到達 14/14、identity_confidence 平均0.96(全社 ≥0.92)、ゲート(<0.70)発動 0/14**。前回は3/10発動(千代田0.55等)。→ **同名異社問題はURL付与でほぼ消滅。ただしゲート閾値0.70は変更しない**(前回は正しく発動、今回は正しく非発動 = 較正済み)。
- **URL があっても法人番号は ~9/14 しか取れない**(gBizINFO/houjin.jp の JS描画がブロック)。ナリタ(確信0.97)・インフォコムス(0.92)は高確信だが法人番号NULL。→ **「高確信だが権威キー無し」が常態**。到達率は website(14/14)> 法人番号(~9/14)なので **`website_host` を dedup の中間フォールバックキーに追加**(§9 D8)。
- **事前業種は6/14が不正確**(インフォコムス・オフィスリバティ・テイクティ・三和・令和・富士精工 — pivot や「ラベルに見えないサービス」)。→ 固定enumは誤分類を凍結する。`industry_norm` は自由文のまま、集計キー用に粗い `industry_group` enum を別途追加(§9 D3)。

### workflow_type enum ストレス(最重要・56機会)

クリーン~44 / こじつけ~9 / `other`強制3。足りない値が明確にクラスタ化したため **CHECK enum → 参照テーブルへ移行**(§9 D1、§9.5 の保留事項を解決):

| 不足した workflow_type | 必要とした企業数 |
|---|---|
| `field_service_dispatch`(現場作業/巡回/据付管理) | **5社**(アップコン・ナリタ・北湘・大野・厚木) — 最多 |
| `regulatory_permit_compliance`(許認可/補助金 ≠ 環境報告) | 4社(大野・令和・北湘・厚木) |
| `technical_translation` / `technical_documentation` | 3社(令和・インフォコムス・三和) |
| `content_media_production`(番組/メディア制作) | 2社(厚木・C-Design) |
| `dispatch_staffing`(登録クルー招集 ≠ 採用) | 2社(リバティ・C-Design) |
| `service_provisioning`/`network_ops`/`subscriber_lifecycle`(通信) | 1社(厚木)だが3動詞欠落 |
| `ip_licensing_mgmt`(特許/ロイヤリティ管理) | 1社(テイクティ)だが事業の核 |
| `care_visit_scheduling`(福祉外出支援調整) | 1社(C-Design CLARAS) |

### Cluster A(構造的最重要): 「改善対象 = 顧客に売るサービス」

BPO/受託/SaaS の企業は、改善すべき業務が**自社内オペでなく顧客に提供しているサービスそのもの**(C-Design=行政向けコールセンター、令和=受託CAD/CAE設計、三和=自社マニュアルSaaS、リバティ=イベントクルー派遣)。現スキーマは `workflow`=自社内処理が前提で、これらを内部扱いすると impact スコアが歪む。→ **`workflow.scope`(internal_ops / client_delivered / product_embedded)を追加**(§9 D2)。FDE の提案 angle が根本的に変わる軸。

### その他のクラスタ → 差分(§9 に集約)

- **B グループ/持株/子会社**: 伸和(取得した法人番号は持株会社の)・富士精工(親 東栄産業)・厚木(TOKAI子会社99.2%+第三セクター)・三和(星州子会社)。フラットな company では親子も表現できず、誤った法人の番号を保存しうる → `parent_company_id` + `entity_role`(§9 D4)。
- **C 多拠点/サービスエリア**: アップコン(本社+5支店+越南)等 → `company_location` 子テーブル(§9 D5)。
- **D 許認可 ≠ ISO ≠ 個人資格**: 大野(建設業許可×5+指定給水+産廃+フロン回収)・北湘(消防表示登録+個人資格)→ `fact.category` に `license`/`qualification` 追加(§9 D6)。
- **F 補助金/入札資格(強い営業タイミング信号)**: 令和(事業再構築補助金2000万円 交付確認済 = capex 意欲)・大野(法務省 競争入札参加資格)→ `fact.category='gov_program'`(§9 D6)。
- **G 上場/第三セクター**: アップコン(名証ネクスト5075で売上四半期開示)・厚木 → `listing_status`+`ticker`、プロンプトの「売上を追わない」を分岐(§9 D7)。

---

## 3. 最終エンティティモデル

ベース = FDE競合設計の勝者 **fde-learning**(学習フライホイール設計、審査 91/72/79 で勝利)。company テーブルは§2の実データ検証版で**上書き**。fde-rigorous からメール不変+grounding 防御トリガー・加重和 priority・ツール withholding、fde-lean から per-item `SetError` 回復・Go側JSON検証を移植。

```
                          ┌─────────────┐
                          │   company   │ (dedup: corporate_number → name_norm+prefecture)
                          │ +identity_  │
                          │  confidence │
                          └──────┬──────┘
        ┌──────────────┬─────────┼──────────────┬───────────────┬─────────────┐
        ▼              ▼         ▼              ▼               ▼             ▼
   ┌─────────┐   ┌──────────┐ ┌──────────┐ ┌──────────────┐ ┌───────────┐ ┌──────────┐
   │  fact   │   │ analysis │ │ workflow │ │outreach_email│ │interaction│ │company_  │
   │(不変・   │   │(version  │ │(D2,      │ │(D3,version   │ │(学習・     │ │  tag     │
   │ ソース) │   │ 1current)│ │ ctrl type│ │ 下書きのみ,   │ │ 人間入力) │ └────┬─────┘
   └────┬────┘   └──────────┘ └────┬─────┘ │ 1current)    │ └─────┬─────┘      ▼
        │                          │       └──────┬───────┘       │        ┌──────┐
        │                          ▼              │               │        │ tag  │
        │            ┌─────────────────────────┐  │               │        └──────┘
        │            │ improvement_opportunity │  │               │
        │            │ (3軸: impact/conf/      │  │               │
        │            │  feasibility; priority) │  │               │
        │            └──────┬──────────┬───────┘  │               │
        │                   │ 1:1      │          │               │
        │                   ▼          ▼          ▼               │
        │          ┌──────────────┐  ┌──────────────────┐         │
        └──────────┤opportunity_  │  │ email_grounding  │◄────────┘ (email→opp, rank, angle)
   (M:N)           │  evidence    │  │ (RESTRICT)       │
                   └──────────────┘  └──────────────────┘
                   ▲ proposed_solution (1:1, 独立テーブル)

   lessons_learned (一般化・企業横断; industry/region/workflow_type でキー;
                    roll_up_lessons が interaction→email→grounding→...→company を集計)
```

| テーブル | 層 | 役割 | 正規化 vs JSON |
|---|---|---|---|
| `company` | core | SMB。dedup anchor。`identity_confidence` ゲート列。§2の実データ検証版 | 正規化列 + `raw` JSON + `aliases` |
| `fact` | D1 | 不変・append-only・**ソース必須**の原子的主張 | 完全正規化。`claim` は TEXT |
| `analysis` | D1 | 企業ごとの AI 解釈。version 管理、1 `is_current` | 正規化列 + `structured` JSON |
| `workflow` | D2 | 独立した業務工程。`workflow_type`(enum)が企業横断 JOIN キー | 正規化。free-text `name` + enum |
| `improvement_opportunity` | D2 | 1 workflow への AI 改善。3軸スコア、`priority` 生成列 | 正規化スコア + `rationale` |
| `proposed_solution` | D2 | **独立テーブル、opportunity と 1:1**。提供物 | 正規化 + `components` JSON |
| `opportunity_evidence` | D2 | opportunity → fact の M:N。`fact_id` RESTRICT | 純 join |
| `outreach_email` | D3 | 第一級の**下書き**成果物。不変バージョン、1 `is_current` | 正規化。`subject`/`body` TEXT |
| `email_grounding` | D3 | email → opportunity の M:N、順序(`rank`)+ `pitch_angle` | join + `pitch_angle` |
| `interaction` | 学習 | 実商談結果。agent は作れない | 正規化 + `raw` JSON |
| `interaction_opportunity` | 学習 | interaction → 刺さった opportunity の M:N | 純 join |
| `lessons_learned` | 学習 | 一般化・企業横断。(industry, region, workflow_type) で nullable キー | 正規化 scope キー + `lesson` |
| `tag` / `company_tag` | 横断 | 統制語彙ラベル + join。SQL フィルタ駆動 | tag 行 + 純 join |
| `v_email_provenance` | view | email→opp→solution→workflow→facts の全 grounding 監査証跡 | view |
| `v_lesson_rollup` | view | interaction→email→grounding(rank=1)→opp→workflow_type→company 集計 | view |

**JSON vs カラムの規則(確定)**: `WHERE`/`JOIN`/スコア/集計に使うものは**カラム**(workflow_type, 3軸全て, priority, status, language, industry, region, prefecture, corporate_number, identity_confidence)。agent が出力し丸ごと読み戻す自由文は **JSON/TEXT**(`analysis.structured`, `proposed_solution.components`, `interaction.raw`, `company.raw`/`aliases`)。フィルタ/ソート/JOIN が必要になった瞬間にカラムへ昇格。JSON 形状は **Go ハンドラで `json.Unmarshal`** 検証(DB スキーマでなく)— migration を安定させつつ codex/claude 間のペイロード drift をツールで弾く。

---

## 4. 最終 goose migration SQL

規約(Postgres移植性): UUIDv7 を Go で採番(`DEFAULT` 不使用 — 移植可・テスト可)。`TEXT` PK。タイムスタンプは RFC3339 UTC TEXT(Go で生成、SQLite/PG で同一、`timestamptz` へ cast 可)。repository 層が接続毎に `PRAGMA foreign_keys=ON`。bool は `INTEGER` 0/1(→ PG `BOOLEAN`)。部分ユニーク索引と `GENERATED ALWAYS AS (...) STORED` は SQLite ≥3.31 / Postgres ≥12 両対応。`json_valid()` のみ SQLite固有(PG では落として `jsonb`)。dialect 別ファイルを `migrations/sqlite/`(将来 `migrations/postgres/`)に置く。

### `00001_company_fact.sql`

```sql
-- +goose Up
-- +goose StatementBegin
CREATE TABLE company (
    id                  TEXT PRIMARY KEY,                      -- UUIDv7
    query_name          TEXT NOT NULL,                         -- 原クエリ文字列 (10/10)
    canonical_name      TEXT NOT NULL CHECK (length(trim(canonical_name)) > 0), -- 解決名 (10/10)
    name_norm           TEXT NOT NULL,                         -- 株式会社等 strip・正規化、フォールバック dedup
    corporate_number    TEXT,                                  -- 13桁 NTA法人番号; 9/10 → UNIQUE但しNULLABLE
    website             TEXT,                                  -- 14/14 だが多ドメイン企業あり、防御的に nullable
    website_host        TEXT,                                  -- 登録可能ドメイン正規化。dedup 中間フォールバックキー(§9 D8; 到達14/14>法人番号9/14)
    prefecture          TEXT,                                  -- location_hq から分解 地域 dedup/filter(HQ 代表値; 全拠点は company_location)
    address_hq          TEXT,                                  -- HQ 住所全文
    industry            TEXT,                                  -- 生 industry テキスト (14/14)
    industry_norm       TEXT,                                  -- 自由文の細かい業種(6/14で事前業種が誤り → enum 化しない)
    industry_group      TEXT                                   -- 粗い閉 enum。lessons/find_similar/rollup の安定 JOIN キー(§9 D3)
                          CHECK (industry_group IN (
                            'manufacturing','construction_setsubi','engineering_design_services',
                            'bpo_business_services','ecommerce_retail','wholesale_trading',
                            'telecom_infrastructure','media_broadcasting','marketing_creative',
                            'software_saas','facility_maintenance_services','welfare_healthcare','other')
                            OR industry_group IS NULL),
    founded_year        INTEGER,                               -- 年のみ (14/14); 創業/設立/移転で食い違う生文字列は fact へ
    -- グループ/持株構造(§9 D4; 伸和=持株番号・厚木=TOKAI子会社・富士精工=親 東栄産業):
    parent_company_id   TEXT REFERENCES company(id) ON DELETE SET NULL,
    entity_role         TEXT NOT NULL DEFAULT 'operating'
                          CHECK (entity_role IN ('operating','holding','subsidiary','branch','unknown')),
    -- 上場/第三セクター(§9 D7; アップコン=名証ネクスト5075で売上開示・厚木=第三セクター):
    listing_status      TEXT NOT NULL DEFAULT 'private'
                          CHECK (listing_status IN ('private','listed','third_sector','subsidiary_of_listed','unknown')),
    ticker              TEXT,
    -- 代表値ミラー(揮発属性; 真実は fact 行、これは表示/フィルタ用キャッシュ。NULL 表示状態を許容):
    employee_count      INTEGER,                               -- 代表値。全履歴は fact(8/14、5社で出典食い違い)
    representative      TEXT,                                  -- 現代表者の表示用ミラー(11/14; リバティ/インフォ/富士は非公開→NULL可)
    identified          INTEGER NOT NULL DEFAULT 0 CHECK (identified IN (0,1)),
    identity_confidence REAL NOT NULL DEFAULT 0 CHECK (identity_confidence BETWEEN 0 AND 1), -- <0.70 でメールゲート(URL既知なら通常≥0.92)
    status              TEXT NOT NULL DEFAULT 'researched'
                          CHECK (status IN ('researched','email_gated','ready','contacted','archived')),
    aliases             TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(aliases)),
    raw                 TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(raw)), -- sub_industry/desc/products/phone/email/contact_form_url/social_media[]/it_digital_signals/is_hiring/identity_notes/sources_used[]/notable_missing[]
    created_at          TEXT NOT NULL,
    updated_at          TEXT NOT NULL
);
-- dedup 順: corporate_number → website_host → (name_norm, prefecture)
-- 権威 merge キー(存在時, ~9/14):
CREATE UNIQUE INDEX ux_company_corporate_number ON company(corporate_number) WHERE corporate_number IS NOT NULL;
-- 中間フォールバック: 正規化ホスト。多ドメイン企業(ナリタ/インフォコムスは2ドメイン)があるため今は非ユニーク索引:
CREATE INDEX ix_company_website_host ON company(website_host);
-- 最終フォールバック(法人番号無し): 名前+地域。同名が全国衝突するため地域必須:
CREATE UNIQUE INDEX ux_company_name_region ON company(name_norm, prefecture) WHERE corporate_number IS NULL;
CREATE INDEX ix_company_industry_norm  ON company(industry_norm);
CREATE INDEX ix_company_industry_group ON company(industry_group);
CREATE INDEX ix_company_prefecture     ON company(prefecture);
CREATE INDEX ix_company_parent         ON company(parent_company_id);
-- +goose StatementEnd

-- 多拠点/サービスエリア(§9 D5; アップコン=本社+5支店+越南・北湘=本社+営業所)。
-- company.prefecture/address_hq は安価な HQ 代表値として残す。
-- +goose StatementBegin
CREATE TABLE company_location (
    id         TEXT PRIMARY KEY,
    company_id TEXT NOT NULL REFERENCES company(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('hq','branch','plant','service_area','overseas')),
    prefecture TEXT,
    address    TEXT,
    note       TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX ix_company_location ON company_location(company_id);
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE fact (
    id            TEXT PRIMARY KEY,
    company_id    TEXT NOT NULL REFERENCES company(id) ON DELETE RESTRICT,
    category      TEXT NOT NULL                          -- employee_count|capital|revenue|cert|license|qualification|equipment|customer|representative|recruiting|founding|gov_program|other (§9 D6; free TEXT なので追加は migration 不要)
                    CHECK (length(trim(category)) > 0),
    claim         TEXT NOT NULL CHECK (length(trim(claim)) > 0),
    value         TEXT,                                  -- 任意の正規化値。license={authority,number,expiry,jurisdiction} / gov_program={program,amount,status,date} を JSON で(§9 D6)
    -- 整合性をスキーマで: ソースなし fact は物理的に挿入不可能。
    source_url    TEXT NOT NULL CHECK (length(trim(source_url)) > 0),
    source_kind   TEXT NOT NULL DEFAULT 'web'
                    CHECK (source_kind IN ('web','doc','registry','filing','social','interview','observation','manual')),
    confidence    REAL NOT NULL DEFAULT 0.8 CHECK (confidence BETWEEN 0 AND 1),
    observed_at   TEXT,                                  -- as-of(揮発属性の時点)
    superseded_by TEXT REFERENCES fact(id) ON DELETE RESTRICT,  -- append-only 訂正チェーン
    is_current    INTEGER NOT NULL DEFAULT 1 CHECK (is_current IN (0,1)),
    created_at    TEXT NOT NULL
);
CREATE INDEX ix_fact_company  ON fact(company_id) WHERE is_current = 1;
CREATE INDEX ix_fact_category ON fact(company_id, category);
-- +goose StatementEnd

-- fact は不変: supersede 簿記(superseded_by, is_current)のみ変更可。
-- +goose StatementBegin
CREATE TRIGGER trg_fact_immutable
BEFORE UPDATE ON fact FOR EACH ROW
WHEN ( OLD.claim <> NEW.claim OR OLD.source_url <> NEW.source_url
    OR OLD.source_kind <> NEW.source_kind OR OLD.company_id <> NEW.company_id
    OR OLD.category <> NEW.category OR OLD.confidence <> NEW.confidence
    OR OLD.created_at <> NEW.created_at )
BEGIN
    SELECT RAISE(ABORT, 'fact is immutable: append a new fact and set superseded_by');
END;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS trg_fact_immutable;
DROP TABLE IF EXISTS fact;
DROP TABLE IF EXISTS company_location;
DROP TABLE IF EXISTS company;
-- +goose StatementEnd
```

### `00002_analysis.sql`

```sql
-- +goose Up
-- +goose StatementBegin
CREATE TABLE analysis (
    id             TEXT PRIMARY KEY,
    company_id     TEXT NOT NULL REFERENCES company(id) ON DELETE RESTRICT,
    version        INTEGER NOT NULL CHECK (version > 0),
    is_current     INTEGER NOT NULL DEFAULT 1 CHECK (is_current IN (0,1)),
    summary        TEXT NOT NULL CHECK (length(trim(summary)) > 0),
    business_model TEXT,
    tech_maturity  TEXT CHECK (tech_maturity IN ('low','medium','high','unknown') OR tech_maturity IS NULL), -- it_digital_signals はここ(Factでなく)
    structured     TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(structured)),
    created_at     TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_analysis_current ON analysis(company_id) WHERE is_current = 1;
CREATE UNIQUE INDEX ux_analysis_version ON analysis(company_id, version);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS analysis;
-- +goose StatementEnd
```

### `00003_fde_chain.sql` (D2)

```sql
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
```

### `00004_outreach_email.sql` (D3)

```sql
-- +goose Up
-- +goose StatementBegin
CREATE TABLE outreach_email (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES company(id) ON DELETE RESTRICT,
    version     INTEGER NOT NULL CHECK (version > 0),
    is_current  INTEGER NOT NULL DEFAULT 1 CHECK (is_current IN (0,1)),
    subject     TEXT NOT NULL CHECK (length(trim(subject)) > 0),
    body        TEXT NOT NULL CHECK (length(trim(body))    > 0),
    language    TEXT NOT NULL DEFAULT 'ja' CHECK (language IN ('ja','en')),
    tone        TEXT NOT NULL DEFAULT 'formal_ja'
                  CHECK (tone IN ('formal_ja','casual_ja','formal_en','casual_en')),
    analysis_id TEXT REFERENCES analysis(id) ON DELETE RESTRICT,
    -- D-E1 テンプレート化: body/subject は送信者・宛名を実名で書かず placeholder トークンを残す。
    -- render 時(人間/CLI)に sender_profile + 宛名で置換。保存物は再利用可能なテンプレート。
    is_template     INTEGER NOT NULL DEFAULT 1 CHECK (is_template IN (0,1)),
    -- body/subject に出現する必須トークン名(値は持たない。render が未置換を検出する契約)。
    -- トークン文法: {{name}} または {{name|fallback}}(name は ^[a-z][a-z0-9_]*$、|fallback は1段のみ)。
    -- 予約語: sender_org/sender_name/sender_title/sender_contact/recipient_name/company_name。
    -- 例: ["sender_org","sender_name","sender_title","recipient_name"]
    placeholders    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(placeholders)),
    -- D-E5 構造化 CTA(本文の文言は agent が自然生成。これは学習/フィルタ用のメタデータ):
    cta_type        TEXT CHECK (cta_type IN ('intro_call','meeting','demo','reply','info_packet') OR cta_type IS NULL),
    cta_meeting_min INTEGER CHECK (cta_meeting_min IS NULL OR cta_meeting_min BETWEEN 5 AND 120),
    pitch_kit_slugs TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(pitch_kit_slugs)),  -- 参考にした pitch_kit hint があれば(任意)
    -- 下書きのみ。'sent' は interaction が持つ。'approved' で将来の送信自動化に余地。
    status      TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','approved','archived')),
    created_at  TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_email_current ON outreach_email(company_id) WHERE is_current = 1;
CREATE UNIQUE INDEX ux_email_version ON outreach_email(company_id, version);
-- +goose StatementEnd

-- email 不変: 内容は事後に drift しない。is_current flip と draft→approved/archived のみ許可。
-- D-E6: テンプレート契約(is_template/placeholders)も凍結。render は読み取り専用でここを通らない。
-- +goose StatementBegin
CREATE TRIGGER trg_email_immutable
BEFORE UPDATE ON outreach_email FOR EACH ROW
WHEN ( OLD.subject <> NEW.subject OR OLD.body <> NEW.body
    OR OLD.language <> NEW.language OR OLD.tone <> NEW.tone
    OR OLD.company_id <> NEW.company_id OR OLD.version <> NEW.version
    OR OLD.is_template <> NEW.is_template OR OLD.placeholders <> NEW.placeholders )
BEGIN
    SELECT RAISE(ABORT, 'outreach_email is immutable: create a new version instead of editing');
END;
-- +goose StatementEnd

-- email grounding: どの opportunity を、順序付きで、どの framing で売り込むか。
-- +goose StatementBegin
CREATE TABLE email_grounding (
    email_id       TEXT NOT NULL REFERENCES outreach_email(id) ON DELETE CASCADE,
    opportunity_id TEXT NOT NULL REFERENCES improvement_opportunity(id) ON DELETE RESTRICT,
    rank           INTEGER NOT NULL CHECK (rank > 0),   -- 1 = lead pitch
    pitch_angle    TEXT,                                 -- 学習可能な framing
    created_at     TEXT NOT NULL,
    PRIMARY KEY (email_id, opportunity_id)
);
CREATE INDEX ix_grounding_oppo ON email_grounding(opportunity_id);
CREATE UNIQUE INDEX ux_grounding_rank ON email_grounding(email_id, rank);
-- +goose StatementEnd

-- D-E4: メール本文が引用したソース付き fact(opportunity_evidence の email 版)。
-- 冒頭の descriptor を generic 業種ラベルでなく、出典のある企業固有 fact に必ず紐づけ、
-- 無根拠なパーソナライズを防ぐ(実例の最大の弱点を是正)。opportunity_evidence と同型。
-- +goose StatementBegin
CREATE TABLE email_fact_citation (
    email_id   TEXT NOT NULL REFERENCES outreach_email(id) ON DELETE CASCADE,
    fact_id    TEXT NOT NULL REFERENCES fact(id) ON DELETE RESTRICT,
    note       TEXT,                          -- どの本文文をこの fact が裏付けるか
    created_at TEXT NOT NULL,
    PRIMARY KEY (email_id, fact_id)
);
CREATE INDEX ix_email_fact_citation_fact ON email_fact_citation(fact_id);
-- +goose StatementEnd

-- 防御 backstop: grounding 0 件の email を 'approved' に昇格不可。最小カーディナリティは
-- 純スキーマで表現不可(FK不可、行レベル INSERT トリガーは後挿入の grounding を見られない)
-- ため、主たる強制は save_outreach_email tx。これは将来のバグ writer への最終防衛線。
-- +goose StatementBegin
CREATE TRIGGER trg_email_requires_grounding
BEFORE UPDATE OF status ON outreach_email FOR EACH ROW
WHEN NEW.status = 'approved'
 AND (SELECT COUNT(*) FROM email_grounding WHERE email_id = NEW.id) = 0
BEGIN
    SELECT RAISE(ABORT, 'cannot approve an email with no grounding opportunities');
END;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS trg_email_requires_grounding;
DROP TRIGGER IF EXISTS trg_email_immutable;
DROP TABLE IF EXISTS email_fact_citation;
DROP TABLE IF EXISTS email_grounding;
DROP TABLE IF EXISTS outreach_email;
-- +goose StatementEnd
```

### `00005_interaction_lessons.sql` (学習ループ)

```sql
-- +goose Up
-- +goose StatementBegin
CREATE TABLE interaction (
    id          TEXT PRIMARY KEY,
    company_id  TEXT NOT NULL REFERENCES company(id) ON DELETE RESTRICT,
    email_id    TEXT REFERENCES outreach_email(id) ON DELETE RESTRICT,  -- 送った下書き
    kind        TEXT NOT NULL CHECK (kind IN ('sent','opened','replied','meeting','call','won','lost','no_response')),
    outcome     TEXT NOT NULL DEFAULT 'pending' CHECK (outcome IN ('pending','positive','neutral','negative')),
    occurred_at TEXT NOT NULL,                  -- 人間記録の実時刻
    notes       TEXT,
    raw         TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(raw)),
    created_at  TEXT NOT NULL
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
    last_seen_at          TEXT NOT NULL,
    created_at            TEXT NOT NULL,
    updated_at            TEXT NOT NULL
);
CREATE INDEX ix_lessons_scope ON lessons_learned(scope_industry, scope_region, scope_workflow_type);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS lessons_learned;
DROP TABLE IF EXISTS interaction_opportunity;
DROP TABLE IF EXISTS interaction;
-- +goose StatementEnd
```

### `00006_tags.sql`

```sql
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
```

### `00007_views.sql` (フライホイール + 監査ビュー)

```sql
-- +goose Up
-- +goose StatementBegin
-- 任意 email の grounding/provenance 全証跡(監査): email→opp→solution→workflow_type
-- + 各 opportunity を裏付ける evidence fact + source_url。
CREATE VIEW v_email_provenance AS
SELECT e.id AS email_id, e.company_id, e.version AS email_version,
       g.rank, g.pitch_angle,
       o.id AS opportunity_id, o.title AS opportunity_title, o.priority,
       w.workflow_type, w.name AS workflow_name,
       ps.headline AS solution_headline,
       ev.fact_id, f.claim AS fact_claim, f.source_url
FROM outreach_email e
JOIN email_grounding         g  ON g.email_id = e.id
JOIN improvement_opportunity o  ON o.id = g.opportunity_id
JOIN workflow                w  ON w.id = o.workflow_id
LEFT JOIN proposed_solution  ps ON ps.opportunity_id = o.id
LEFT JOIN opportunity_evidence ev ON ev.opportunity_id = o.id
LEFT JOIN fact               f  ON f.id = ev.fact_id;

-- D-E4: メール本文「自身」が引用した fact(opportunity の一般 evidence とは別の証跡)。
-- 監査者が「冒頭 descriptor がどの出典に紐づくか」を直接確認できる。
CREATE VIEW v_email_fact_provenance AS
SELECT e.id AS email_id, e.company_id, e.version AS email_version,
       efc.fact_id, efc.note AS citation_note,
       f.category, f.claim AS fact_claim, f.source_url, f.source_kind
FROM outreach_email e
JOIN email_fact_citation efc ON efc.email_id = e.id
JOIN fact                f   ON f.id = efc.fact_id;

-- フライホイール: interaction 結果を (industry, region, workflow_type) の一般化信号へ集計。
-- roll_up_lessons がこれを読み lessons_learned に upsert。
-- 集計キーは自由文 industry_norm でなく粗い閉 enum industry_group(§2.5, §9 D3)。
CREATE VIEW v_lesson_rollup AS
SELECT c.industry_group AS industry, c.prefecture AS region, w.workflow_type,
       SUM(CASE WHEN i.outcome='positive' THEN 1 ELSE 0 END) AS landed,
       SUM(CASE WHEN i.outcome='negative' THEN 1 ELSE 0 END) AS failed,
       COUNT(*) AS n
FROM interaction i
JOIN outreach_email          e ON e.id = i.email_id
JOIN email_grounding         g ON g.email_id = e.id AND g.rank = 1   -- lead pitch
JOIN improvement_opportunity o ON o.id = g.opportunity_id
JOIN workflow                w ON w.id = o.workflow_id
JOIN company                 c ON c.id = i.company_id
WHERE i.outcome IN ('positive','negative')
GROUP BY c.industry_group, c.prefecture, w.workflow_type
HAVING n >= 3;        -- 支持がある時のみ一般化
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP VIEW IF EXISTS v_lesson_rollup;
DROP VIEW IF EXISTS v_email_fact_provenance;
DROP VIEW IF EXISTS v_email_provenance;
-- +goose StatementEnd
```

### `00008_sender_profile.sql` (D-E2 送信者プロファイル)

送信者アイデンティティ。人間が CLI で設定し、企業横断で不変。**リサーチ agent には読み書きツールを一切与えない**(§5 ツール withholding と同原則)— credential 捏造を物理的に防ぐ。メール本文には実値を書かず `{{sender_*}}` placeholder を残し、render 時にここから差し込む。

```sql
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
```

値の出所は3系統で明確に分離: `sender_*` ← `sender_profile`(キャンペーン定数)/ `company_name` ← `company.canonical_name`(リサーチ結果)/ `recipient_name` ← render 時の `--recipient` 引数、無ければ `|ご担当者様` フォールバック。`recipient_name` はどのテーブルにも保存しない。

### `00009_pitch_kit.sql` (D-E3 任意の参考スニペット集)

**任意**の参考スニペット集。FDE の方法論(「いきなり大規模導入でなく1業務に絞って短期検証」)や CTA の**姿勢はプロンプト(§6)が指示**し、agent は**自分の言葉で**自然に書く — 固定テンプレ文を逐語で焼き付けない(毎回同じ文言になる硬さを避ける)。このテーブルは、人間が「使いたい言い回し / NG 表現」を**任意で**登録したいときの置き場で、**seed は空**。登録があればプロンプトが**参考として**渡す(逐語強制ではない)。空でもメールは方針指示のみで自然生成される。

```sql
-- +goose Up
-- +goose StatementBegin
CREATE TABLE pitch_kit (
    id         TEXT PRIMARY KEY,
    slug       TEXT NOT NULL UNIQUE,
    kind       TEXT NOT NULL CHECK (kind IN ('methodology','cta','signoff','opening','avoid')), -- 'avoid'=NG表現
    language   TEXT NOT NULL DEFAULT 'ja' CHECK (language IN ('ja','en')),
    body       TEXT NOT NULL CHECK (length(trim(body)) > 0),
    is_default INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0,1)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_pitchkit_default ON pitch_kit(kind, language, is_default) WHERE is_default = 1;
-- seed なし。内容は `pitch-kit set` CLI で人間が任意登録。
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS pitch_kit;
-- +goose StatementEnd
```

登録があれば、CLI は run の言語に合う `pitch_kit` 行(default 優先)をプロンプトの `{{.PitchHints}}` スロットに**参考として**注入。agent はそれを参考にしつつ自分の言葉で書く。何も無ければ §6 の方針指示のみで生成。`avoid` 種別は「使わない表現」のヒント。

**移植メモ**: SQLite固有 = `json_valid()` CHECK(PG では落とし `jsonb`)、`strftime` は不使用(Go で生成)。両対応 = `TEXT` PK・部分ユニーク索引・`GENERATED...STORED`・`RAISE(ABORT)`(→ PG の `RAISE EXCEPTION` を BEFORE UPDATE トリガー関数で)・`ON DELETE RESTRICT/CASCADE/SET NULL`・`INTEGER` 0/1 bool(→ `BOOLEAN`)。トリガーは PG では PL/pgSQL トリガー関数に書き換え。repository 層が bool/timestamp/trigger の dialect 差を隠す。

---

## 5. 最終 MCP ツールセット

`mcp.NewServer` + `mcp.AddTool[In,Out]`(struct からスキーマ自動導出)+ `server.Run(ctx, &mcp.StdioTransport{})`。**層ごとに書き込みパスは1つ**、往復削減のため batch。論理失敗 → `res.SetError`(モデル自己修正)、システム失敗 → Go `error`。**ツール withholding**: リサーチ agent には orient + D1/D2/D3 ツールのみ付与。`log_interaction`/`roll_up_lessons`/`get_rendered_email` は agent のツールセットに物理的に存在しない(結果捏造・送信者 credential の読取/捏造を防ぐ) — CLI/人間専用。`sender_profile`/`pitch_kit` への書込ツールも agent には与えない(人間が CLI で設定)。

| ツール | D | 目的 | 入力 | 書込/返却 |
|---|---|---|---|---|
| `find_company` | 読 | 作成前の dedup probe | `name`, `corporate_number?`, `domain?`, `prefecture?` | `{matches:[{company_id,name,score}]}`。書込なし |
| `get_research_brief` | 読 | 「現在地」を1回でまとめ読み。関連 lessons も同梱 | `company_id?` or `query?` | company + 現 analysis + workflows + opportunities(+solutions) + 現 email + 直近 interactions + `relevant_lessons[]` + `is_new`。書込なし |
| `find_similar_companies` | 読 | 企業横断オリエント(analysis のみでも動く cold-start fallback) | `industry?`, `prefecture?`, `workflow_type?`, `tags?[]` | 過去企業 + 上位 pitched workflow + 結果。書込なし |
| `search_lessons` | 読 | 企業横断学習の想起 | `scope_industry?`, `scope_region?`, `scope_workflow_type?`, `polarity?`, `limit?` | `lessons_learned[]`。書込なし |
| `what_landed` | 読 | 刺さった lead-pitch angle + solution component。メール angle に供給 | `industry?`, `region?`, `workflow_type?` | ランク付き `{pitch_angle, components, landed, n}`。書込なし |
| `upsert_company` | D1 | SMB を特定/作成。冪等 dedup。低確信度はゲート | `name!`, `corporate_number?`, `domain?`, `prefecture?`, `industry?`, `industry_norm?`, `identity_confidence!`, `aliases?[]`, `tags?[]`, `raw?` | corporate_number 優先、無ければ name_norm+prefecture で upsert。`identity_confidence<0.70` は `status='email_gated'`。company_tag 同期。`{company_id, created, gated}` |
| `save_facts` | D1 | batch ソース付き fact 書込 | `company_id!`, `facts:[{category!, claim!, value?, source_url!, source_kind?, confidence?, observed_at?}]` | 1 tx で N 不変 fact。`{fact_ids[]}`(入力順)。空 source_url は per-item `SetError`(スキーマ CHECK が真の backstop)。代表値カラム(employee_count/representative)も同期 |
| `supersede_fact` | D1 | 唯一許される fact「変更」 | `old_fact_id!`, `new:{category!, claim!, source_url!, ...}` | 新 fact 挿入、`old.superseded_by` セット、`old.is_current=0`。`{fact_id}` |
| `save_analysis` | D1 | 新バージョン analysis | `company_id!`, `summary!`, `business_model?`, `tech_maturity?`, `structured?` | 新 version、旧 current→0。`{analysis_id, version}` |
| `save_workflow_opportunities` | D2 | **D2 ツリー全体を1回**(最小書込パス) | `company_id!`, `workflows:[{name!, workflow_type!, description!, current_state?, opportunities:[{title!, rationale!, impact!, confidence!, feasibility!, evidence_fact_ids:[]!, solution:{headline!, detail!, components?, tech_stack?, est_effort?}!}]}]` | workflow upsert(company+type+name_norm で dedup)+ opportunity + 1:1 solution + evidence。全 evidence_fact_id が company に属するか・スコア∈1..5 を検証。1 tx、失敗時は workflow名+opportunity title+理由を構造化 `SetError`(`partial=true` で有効分のみ commit 可)。`{opportunity_ids_by_workflow:{name:[opp_id...]}, priorities}` |
| `save_outreach_email` | D3 | バージョン・下書き・**テンプレート**・grounded メール | `company_id!`, `subject!`, `body!`(placeholder トークン含む), `placeholders:[]!`, `cited_fact_ids:[]!`, `language?`, `tone?`, `analysis_id?`, `cta_type?`, `cta_meeting_min?`, `pitch_kit_slugs?[]`, `grounding:[{opportunity_id!, rank!, pitch_angle?, body_anchor?}]!` | 新 version(旧 current→0)+ email_grounding + email_fact_citation、1 tx。検証(論理失敗=`SetError`): ①`placeholders` の各トークンが body/subject に実在 & body 中の全 `{{…}}` が予約語(typo 検出)& `sender_org`/`sender_name` が placeholder なら送信者の実名直書きを禁止(本文に実名が混入していたら拒否)②全 `cited_fact_id`/`opportunity_id` が company に属する(企業跨ぎガード)**空 grounding/空 cited_fact_ids 拒否** ③rank=1 の `body_anchor` は body の逐語部分文字列(リード機会が本文で実言及=drift 防止、全文検索不要)。status `draft` 固定。`{email_id, version}` |
| `get_rendered_email` | 読(CLI/人間専用) | テンプレートを render(置換)。**agent には不可視・書込なし** | `company_id!`, `sender_slug?`(空=is_default), `recipient?`(空=`|ご担当者様` fallback), `email_version?`(0=current) | sender_profile + recipient で全トークン置換し `{subject, body, unsubstituted[]}` を返す。`unsubstituted` 非空なら render 失敗。**INSERT/UPDATE 一切なし・version 不変・is_current 不変** |
| `log_interaction` | 学習(CLI専用) | 実結果を記録。**agent には不可視** | `company_id!`, `email_id?`, `kind!`, `outcome!`, `occurred_at!`, `notes?`, `opportunity_ids?[]`, `raw?` | interaction + interaction_opportunity。`{interaction_id}` |
| `roll_up_lessons` | 学習(CLI/cron専用) | `v_lesson_rollup` 実行、lessons_learned upsert。**agent には不可視** | `min_support?` (既定3) | lesson upsert(landed vs failed で polarity、`support_count=n`)。`{lessons_upserted}` |

D2 batch ツールの Go 型(SDK がスキーマ導出、JSON 形状は in-handler で `json.Unmarshal` 検証):

```go
type SaveWorkflowOppsIn struct {
    CompanyID string       `json:"company_id" jsonschema:"required"`
    Workflows []WorkflowIn `json:"workflows"  jsonschema:"required,minItems=1"`
}
type WorkflowIn struct {
    Name          string          `json:"name" jsonschema:"required"`
    // workflow_type は参照テーブル(§9 D1)。jsonschema に enum を凍結せず、ハンドラが
    // `SELECT code FROM workflow_type WHERE is_active=1` に対して検証(不正値は per-item SetError)。
    // description に現行 code 一覧を動的注入し agent を誘導。scope も同様にハンドラ検証。
    WorkflowType  string          `json:"workflow_type" jsonschema:"required"`
    Scope         string          `json:"scope" jsonschema:"enum=internal_ops,enum=client_delivered,enum=product_embedded"`
    Description   string          `json:"description" jsonschema:"required"`
    CurrentState  string          `json:"current_state"`
    Opportunities []OpportunityIn `json:"opportunities" jsonschema:"required,minItems=1"`
}
type OpportunityIn struct {
    Title           string     `json:"title" jsonschema:"required"`
    Rationale       string     `json:"rationale" jsonschema:"required"`
    Impact          int        `json:"impact"      jsonschema:"required,minimum=1,maximum=5"`
    Confidence      int        `json:"confidence"  jsonschema:"required,minimum=1,maximum=5"`
    Feasibility     int        `json:"feasibility" jsonschema:"required,minimum=1,maximum=5"`
    EvidenceFactIDs []string   `json:"evidence_fact_ids" jsonschema:"required,minItems=1"`
    Solution        SolutionIn `json:"solution" jsonschema:"required"`
}
type SolutionIn struct {
    Headline   string   `json:"headline" jsonschema:"required"`
    Detail     string   `json:"detail"   jsonschema:"required"`
    Components []string `json:"components"`
    TechStack  []string `json:"tech_stack"`
    EstEffort  string   `json:"est_effort" jsonschema:"enum=S,enum=M,enum=L,enum=XL"`
}
type SaveWorkflowOppsOut struct {
    OpportunityIDsByWorkflow map[string][]string `json:"opportunity_ids_by_workflow"`
}
```

---

## 6. リサーチプロンプトテンプレート (Go const)

```go
// ResearchPromptTmpl は text/template。CLI が .FreeText, .Date, ツール名を差し込む。
const ResearchPromptTmpl = `あなたは FDE (Forward Deployed Engineering) リサーチ agent で、作業を永続化する
MCP サーバー("fde-knowledge-engine")に接続しています。仕事: 営業先候補企業1社を分析し、3つの
成果物を MCP ツール経由で、以下の正確な順序で保存すること。本日は {{.Date}}。成果物を
散文で出力しないこと; 永続する唯一の output はツールで保存したもの。

対象: {{.FreeText}}

== 規律(交渉不可) ==
保存前に全ての記述を分類せよ:
  FACT        = 客観的で外部検証可能な観測。全 fact は実際に参照した本物の source_url 必須。
                URL 無し → fact ではない。URL を捏造・推測しない。save_facts で保存。
  ANALYSIS    = fact の上に築く解釈/統合。save_analysis で保存。新しい外部事実を主張せず、
                source_url を持たない。it_digital_signals(DX成熟度)等の「解釈」はここ。
  OPPORTUNITY = workflow 改善の仮説。本質的に不確実。save_workflow_opportunities で正直な
                3軸スコアと共に保存。未来についての主張であり、fact でも interaction でもない。
  実世界の結果を記録するツールは持たず、何も起きていない: メールは送っておらず、誰とも
  会っていない。interaction の捏造は致命的失敗。

== STEP 0 - ORIENT(既習を再利用) ==
1. 対象に find_company。存在すれば get_research_brief を呼びその record を継続(重複作成
   しない); fact の訂正は better-sourced な supersede のみ。
2. この industry / prefecture / 想定 workflow_type で find_similar_companies + search_lessons
   + what_landed を呼ぶ。読め。過去に「刺さった」ものを、優先する workflow とメールの
   angle に反映せよ。

== STEP 1 - 企業特定/UPSERT (D1) ==
3. upsert_company を呼ぶ(name, corporate_number があれば必須で渡す, prefecture, industry,
   industry_norm, identity_confidence, tags)。同名異社が多いため、確信が持てなければ
   identity_confidence を正直に低く(<0.70 はメール生成がゲートされる)。返却 company_id を
   以降全呼出で使う。

== STEP 2 - リサーチ & FACT 保存 (D1) ==
4. ソース付き fact を収集: 規模・製品・顧客・業務プロセス・技術成熟度・採用・登記・許認可。
   save_facts を1回(batch)。全 fact に本物の source_url。category は employee_count/capital/
   revenue/cert/license(法的許認可)/qualification(個人国家資格)/equipment/customer/representative/
   recruiting/founding/gov_program(補助金・入札資格 = 強い営業タイミング信号)/other。建設/設備業は
   建設業許可・施工管理技士等を license/qualification で確実に拾う。補助金交付・入札資格は gov_program。
   年商(annual_revenue)は非上場SMBではまず公開されない — listing_status が listed/third_sector の
   時のみ追う(それ以外は労力を割かない)。返却 fact_ids を保持(evidence に引用する)。

== STEP 3 - ANALYSIS 保存 (D1) ==
5. save_analysis を客観的統合(summary, business_model, tech_maturity, structured)で呼ぶ。
   it_digital_signals(DX成熟度の解釈)はここ(fact でない)。上の fact に根ざした解釈。

== STEP 4 - WORKFLOW・OPPORTUNITY・SOLUTION (D2) ==
6. 具体的な業務 WORKFLOW を 2-5 特定(見積/生産計画/QC検査記録/問い合わせ対応/調達/請求/現場作業...)。
   各に最も近い workflow_type を選ぶ(ツール description が現行 code 一覧を提示。該当なしの時のみ
   'other'、実名は 'name' に保持)。各 workflow に scope を設定: 自社内オペは internal_ops、顧客に
   売る受託サービス(BPO/受託設計等)は client_delivered、自社製品への組込は product_embedded。
   設備/認証は製造・建設・設備・通信で出現しうる(サービス業でも CLARAS/ヘッドエンド等あり)。各 workflow
   に 1-3 の AI改善 OPPORTUNITY を特定。各を3軸・整数 1-5 でスコア:
     impact      = 解決時の業務削減効果,
     confidence  = ギャップが実在する確信度(evidence の強さで決まる),
     feasibility = FDE が SMB 向けに実装する現実性。
   各 opportunity は保存した fact_ids から evidence_fact_ids を必ず挙げ(非空)、proposed_solution
   (headline + detail + components + est_effort = 我々が作る/提供するもの)を持つ。
   save_workflow_opportunities を全ツリーで1回。返却 opportunity id (opportunity_ids_by_workflow)
   を保持。

== STEP 5 - 営業メール下書き1通(テンプレート形式)(D3) ==
7. opportunity を priority(impact主導)でランク付けし、lead 1件(rank=1)+ 隣接して widening する
   1-2件(rank=2,3)を選ぶ(例:「現場日報の自動整理」を起点に 見積・請求・協力会社管理…へ小さく
   広げる)。what_landed に支持(n>=3)があればその pitch_angle を優先。
8. 本文は**テンプレート**として起草する。送信者と宛名は**絶対に実名を書かない**。必ず次のトークンを
   使う(架空の大学/サークル/人物を捏造しない。実値は render 時に人間が差し込む):
     宛名      = {{recipient_name|ご担当者様}}
     送信者所属 = {{sender_org}}   送信者氏名 = {{sender_name}}   送信者肩書 = {{sender_title}}
9. 本文構成(固定テンプレ穴埋めではない。下記要素を満たす自然な文章を**自分の言葉で**書く):
   ①{{recipient_name|ご担当者様}}宛の挨拶 +「{{sender_org}}{{sender_title}}の{{sender_name}}と申します」
   と名乗る → ②貴社の**具体的 descriptor を1度だけ**引用(保存した fact 由来。許認可・施工実績・採用・
   サービス名等、出典のある企業固有の具体に紐づける。generic な業種ラベルを断定せず、同じ語句を2回以上
   そのまま繰り返さない)→ ③rank=1 の opportunity を起点に提示し、rank>=2 を隣接領域として軽く広げる
   (根拠のない業務を断定しない)→ ④FDE の姿勢を**自分の言葉で**伝える(いきなり大規模システム導入を
   前提にせず、まず1業務に絞って AI でどこまで作業時間を減らせるかを短期間で検証する、という de-risk な
   進め方)→ ⑤低摩擦な CTA(短時間の打ち合わせ等、具体的で軽い依頼)→ ⑥{{sender_*}} トークンで結ぶ。
   短く・敬意ある初回接触(契約書でない)。下記 PITCH HINTS があれば**参考**にする(逐語コピーは不要)。
10. save_outreach_email を呼ぶ:
    - placeholders = ["sender_org","sender_name","sender_title","recipient_name"]
    - cited_fact_ids = ②で引用した descriptor を裏付ける保存済み fact_id(非空必須)
    - grounding = TOP opportunity id(rank=1=lead、rank>=2=隣接 widening)、各 pitch_angle、
      rank=1 には body_anchor(本文中でその opportunity に言及した箇所を逐語で)
    - cta_type(例 'intro_call')、cta_meeting_min(任意)、pitch_kit_slugs=参考にした hint があれば
    メールは下書きテンプレートとして保存; render と送信は人間。

メール下書き保存後に停止。opportunity 保存(step 6)を、メールで引用(step 10)する前に行うこと —
メールは返却された本物の opportunity id にしか grounding できない。interaction/lesson ツールは
呼ばない。company_id、保存した #facts/#workflows/#opportunities、email_id+version を3行で締めよ。

== PITCH HINTS(任意。登録があれば参考にする。無ければ無視。逐語コピー不要)==
{{.PitchHints}}
`
```

CLI が両エンジンをユーザー設定を触らず配線:
- **claude:** `claude -p "<prompt>" --mcp-config <ephemeral.json> --strict-mcp-config --setting-sources ""`(ephemeral JSON が `fde-knowledge-engine` を `<thisBinary> serve` に向ける)
- **codex:** `CODEX_HOME=<tmp> codex -c mcp_servers.fde-knowledge-engine.command="<thisBinary>" -c mcp_servers.fde-knowledge-engine.args='["serve"]' exec "<prompt>"`

### §6.5 render 例(テンプレート → 送信時置換)

**保存されるテンプレート本文**(不変の成果物、`is_template=1`、`placeholders=["sender_org","sender_name","sender_title","recipient_name"]`):
```
{{recipient_name|ご担当者様}}
突然のご連絡失礼いたします。{{sender_org}}{{sender_title}}の{{sender_name}}と申します。
貴社の「<②で引用した出典付き descriptor>」を拝見し…特に「<rank=1 の opportunity>」の領域で…
<agent が自分の言葉で書いた FDE 方法論(1業務に絞って短期検証)>…<低摩擦な CTA>…
{{sender_org}} {{sender_title}} {{sender_name}}
```

**`render-email --sender <slug> --recipient "<担当者姓>"`**(sender_profile から org/title/name を解決)
→ 「<担当者姓>様 … <団体><肩書>の<氏名>と申します。…」(担当者名を差込)

**`render-email --sender <slug>`(担当者不明)**
→ `{{recipient_name|ご担当者様}}` の fallback 発火 → 「ご担当者様 … <団体><肩書>の<氏名>と申します。…」

両方とも**同じ保存行を読むだけ**。`render-email` は何も書かず、`version` も `is_current` も変えない → 1テンプレートを送信者/キャンペーン横断で再利用でき、不変性・バージョン管理は無傷。

---

## 7. Go パッケージ構成と実装基盤

```
fde-knowledge-engine-mcp/
├── go.mod                          # module github.com/shion1305/fde-knowledge-engine-mcp (go 1.26)
├── main.go                         # thin: cmd.Execute()
├── DESIGN.md                       # 本書
├── .gitignore                      # /data/
├── data/                           # 実行時 DB (gitignored)
├── internal/
│   ├── cmd/                        # cobra CLI: root, serve, research, migrate, doctor,
│   │                               #            log-interaction, roll-up-lessons,
│   │                               #            render-email(テンプレ→置換, 読取専用),
│   │                               #            sender-profile(set/list), pitch-kit(set/list)
│   ├── config/                     # env + flag 解決 (--db, --engine, --log-level)
│   ├── domain/                     # 純型 + interface。SQL/MCP SDK を import しない
│   │   ├── models.go               # Company, Fact, Analysis, Workflow, Opportunity,
│   │   │                           #   Solution, OutreachEmail, Interaction, Lesson, Tag
│   │   ├── repository.go           # Repository interface (Postgres シーム)
│   │   ├── similarity.go           # Similarity interface (将来 vector/graph シーム)
│   │   ├── ids.go                  # UUIDv7 採番
│   │   └── errors.go
│   ├── store/                      # repository 実装 (SQLite)
│   │   ├── open.go                 # DSN(FK/WAL/busy_timeout) + SetMaxOpenConns(1) + auto-migrate
│   │   ├── sqlite_repo.go          # Repository 実装
│   │   ├── similarity_sql.go       # SQLSimilarity
│   │   ├── scan.go                 # row↔domain, JSON (de)serialize + 検証
│   │   └── tx.go                   # WithTx + SQLITE_BUSY 一回 retry
│   ├── migrations/                 # goose SQL を embed.go と同居(parent-path embed は不可)
│   │   ├── embed.go                # //go:embed sqlite/*.sql ; var FS embed.FS
│   │   └── sqlite/                 # 00001..00009 (+将来 postgres/)
│   ├── mcpserver/                  # MCP ツール層 (go-sdk)。Repository/Similarity の薄ラッパ
│   │   ├── server.go               # New(repo, sim, opts) → ツール登録; Run(ctx) over stdio
│   │   │                           #   opts.withholdLearningTools で agent から学習ツールを隠す
│   │   ├── types.go                # 全 In/Out struct (jsonschema タグ)
│   │   ├── tools_*.go              # company/fact/analysis/workflow/email/interaction/learning
│   │   └── render.go               # トークン置換エンジン({{name|fallback}})+ get_rendered_email
│   └── research/                   # エンジンアダプタ層 (エンジンシーム)
│       ├── runner.go               # ResearchRunner iface, Registry, ResearchEvent
│       ├── codex.go                # CodexRunner (init() 自己登録, 一時 CODEX_HOME + -c)
│       ├── claude.go               # ClaudeCodeRunner (init() 自己登録, inline --mcp-config)
│       ├── wiring.go               # ephemeral config builder, tomlStrArray
│       ├── stream.go               # JSONL → ResearchEvent
│       └── prompt.go               # ResearchPromptTmpl + BuildResearchPrompt
```

**依存方向(一方向)**: `cmd → {research, mcpserver, store}`; `mcpserver → domain`; `store → domain`; `research` は `config`/`prompt` のみ import し `serve` を subprocess 起動。`domain` は内部を何も import しない。SQLite→Postgres は `store/` のみ、新エンジンは `research/` のみ、vector backend は新 `domain.Similarity` 実装。

**検証済み基盤(再議論しない)**: 整合性スキーマ(ソースなし fact 不可・不変トリガー・1 current 部分ユニーク)、`goose.NewProvider` 埋め込みオート migrate、`modernc.org/sqlite`(pure-Go, CGO不要)、MCP Go SDK の `mcp.AddTool[In,Out]` パターン、`CODEX_HOME`/`-c` と inline `--mcp-config`/`--strict-mcp-config`/`--setting-sources ""` のユーザー設定非汚染配線 — 全て Go 1.26.1 + modernc + goose v3 で実機検証済み。

**移行戦略**: 単一バイナリ。migration をバイナリに埋め込み、`serve`/CLI 起動毎に `goose.NewProvider` でオート migrate(agent が非対話起動するため人間が `goose up` を打てない)+ ops 用 `migrate up|down|status` サブコマンド(オートは up のみ、`--no-auto-migrate` で opt-out)。SQLite 並行性: agent は `serve` 経由でのみ DB に触る(1 writer プロセス)。WAL + `busy_timeout=5000` + `SetMaxOpenConns(1)` + `WithTx` の一回 retry。

---

## 8. 段階的実装計画

| マイルストン | 内容 | 完了条件 |
|---|---|---|
| **M0 Scaffold** | `go mod init`、deps(go-sdk, goose/v3, modernc.org/sqlite, cobra, uuid)、main.go→cmd.Execute、root.go(global flags)、config、.gitignore | `go build ./...` 成功、`fde-knowledge-engine --help` が serve/research/migrate/doctor/log-interaction/roll-up-lessons/render-email/sender-profile/pitch-kit を表示 |
| **M1 Migration+store** | migrations/embed.go + sqlite/00001..00009(sender_profile/pitch_kit/email 拡張含む)、store/open.go、cmd/migrate.go | `migrate up` で全テーブル/索引/トリガー/ビュー作成、`status` が version 9、再実行冪等(pitch_kit は seed なし=空) |
| **M2 Domain+repo** | domain 型/interface/ids/errors、store の Repository 実装(RETURNING ベース supersede/versioning)、tx、scan、similarity_sql | unit test: 企業作成→ソース付き fact→supersede→analysis 2世代→workflow+opportunity+solution+evidence→email(テンプレ+placeholders+cited_facts)+grounding。検証: 空 source_url 拒否、fact 変更拒否、1 current analysis/email、企業跨ぎ grounding/citation 拒否、二段 dedup(法人番号→website_host→name+prefecture) |
| **M3 MCP server+tools** | mcpserver/server.go(withhold オプション付)、types、tools_*、render.go。cmd/serve.go | `serve` 起動、MCP inspector が agent モードで11ツール(学習2つ + get_rendered_email を除く)、CLI モードで全ツール。round-trip: upsert_company → save_facts(空ソース拒否) → save_workflow_opportunities → save_outreach_email(空 grounding/空 cited_facts/実名ハードコード/企業跨ぎ拒否) |
| **M4 Research cmd+prompt** | research/prompt.go、runner.go、wiring.go、stream.go。cmd/research.go | stub runner で `research "test"` が拡張プロンプトと配線内容を表示 |
| **M5 Engine adapters** | codex.go + claude.go(init 自己登録)、一時 CODEX_HOME/config.toml と inline --mcp-config | codex/claude インストール時、`research "<実企業>" --engine {codex,claude}` で agent が serve 接続し data/firm.db に行が落ちる。ResearchEvent にツール呼出が現れる |
| **M6 Doctor** | cmd/doctor.go: codex/claude 存在+version、throwaway DB で serve 起動、最小プロンプトで upsert→終了、行確認 | `doctor --engine claude` が OK、ephemeral 経路で行書込を証明 |
| **M7 E2E + 設定安全テスト** | 統合テスト: doctor 前後で ~/.codex/config.toml と ~/.claude.json の mtime/存在をスナップショット、変化したら fail。fixture 企業でハッピーパス | `go test ./...` green(mtime-diff 表明含む)、手動 research でソース付き fact・現 analysis・スコア付き opportunity・grounded メール下書きが生成 |
| **M8 学習ループ** | cmd/log-interaction、cmd/roll-up-lessons を CLI verb として | 手動で interaction 記録 → roll_up_lessons が v_lesson_rollup から lessons_learned upsert。次の research の get_research_brief に relevant_lessons が現れる |
| **M9 送信者/render** | cmd/sender-profile(set/list)、cmd/pitch-kit(set/list)、cmd/render-email、render.go トークンエンジン | `sender-profile set --slug <slug> --org <団体> --name <氏名> --title <肩書>`。`render-email --company <id> --sender <slug> [--recipient <姓>]` がテンプレを置換出力、宛名省略時は `ご担当者様` fallback、未置換トークンが残れば非0終了。書込ゼロ・version 不変を test で表明 |

---

## 9. 未解決事項 / リスク

1. **コールドスタート(最大の事業リスク)**: `search_lessons`/`what_landed` は interaction が貯まるまで空(`HAVING n>=3`)。緩和: `find_similar_companies` へ degrade(analysis のみで動く)、中立的 FDE prior を lessons_learned に seed、`log_interaction` を摩擦のない CLI verb に。**未解決**: 人間が結果を必ず log する運用をどう担保するか。
2. **同名異社の identity ゲート運用**: `identity_confidence < 0.70` を `email_gated` にするが、人間がどこで企業特定を確定し `ready` に昇格させるかの運用(CLI verb 追加?)が未定。なお §2.5 で **URL既知なら確信度0.96(0/14ゲート)** と判明 → リサーチ入口がURL付きなら実発動はまれ。閾値0.70は据え置き(名前のみ入力では正しく発動)。
3. **揮発属性の代表値カラム同期**: employee_count/representative を fact 行と代表値カラムの両方に持つ。**選定ルール(§2.5 Cluster E で確定)**: 最高 confidence → 同点なら最新 observed_at。さらに**レジストリと自社サイトが「現在値」(従業員数等)で食い違う時は自社サイトの日付付き開示を優先**(大野: 令和6年8月 8名 > stale 3rd-party 6名)。repository 層に固定。
4. **annual_revenue を追わない判断**: 2/24 の実証。`listing_status` が listed/third_sector の時のみ追う(アップコン=名証ネクスト5075・厚木=第三セクター)。それ以外は非推奨。
5. ~~**workflow_type enum drift**~~ **解決(§9 D1)**: §2.5 で14社1バッチ8値不足が判明し、**CHECK enum → 参照テーブル `workflow_type` に移行**。追加は seed-insert、Go ハンドラ検証。`scope` 軸で内部/受託/製品を分離。残課題: enum 追加運用(誰が新 code を seed するか)の軽量フロー。
6. **過剰 batch の atomicity**: `save_workflow_opportunities` は 1 tx。1つの不正 evidence_fact_id が全ツリーを abort。事前検証 + per-item `SetError` + `partial=true` で緩和。**未解決**: `partial=true` のセマンティクス(どの workflow が commit されるか)を実装前に確定。
7. **priority 式**: 加重和 `((impact*2+conf+feas)*5)/4`(0..100, impact主導)を採用。生成列なので重み変更=テーブル再構築 — 3軸の生値を真実とし再導出可能に保つ。interaction 蓄積後に経験的検証。
8. **run 完全性検出**: 部分実行で fact のみ保存しメール無しの可能性。CLI が run 後に outreach_email を query、無ければ run を `incomplete` 化(domain 外の run-status 行)し再 dispatch。**未解決**: run-status テーブルを今入れるか後回しか。
9. **捏造ソース(空でなく偽)**: スキーマは attributability を保証するが truthfulness は保証しない。緩和: プロンプト規律 + per-fact `confidence`/`source_kind` + 将来の async HEAD-check verifier(404/無関係 URL で confidence 低下、挿入はブロックしない)。v1 スコープ外。
10. **Cluster A(scope)の運用**: `workflow.scope` で internal_ops/client_delivered/product_embedded を分離したが、client_delivered の場合「顧客の業務」自体はモデル化しない(scope フラグ + rationale 文脈で表現)。受託サービス企業が多数蓄積したら「顧客業務」もモデル化するか再検討(§2.5 で検討したが現状は scope で十分と判断)。
11. **placeholder トークン文法の拡張余地**: v1 は予約語クローズド + 1段 `|fallback`。将来 `{{company_name}}` 以外の企業固有トークン(業種・地域)を本文に出したくなったら予約語拡張だが、token が増えると render 失敗のリスクも増える。最小集合を維持。
12. **render 時の sender_profile 未設定**: `render-email` で `--sender` 省略かつ `is_default` 未設定なら全 `{{sender_*}}` が未置換で失敗する。`doctor` か初回起動で default profile の存在を warn。
13. **メール品質の経験的検証**: D-E1〜D-E8 でテンプレ/grounding/fact引用/CTA構造を固めたが、「実例を超えた」かは interaction の返信率で初めて測れる(cold-start §9.1 と同根)。`v_lesson_rollup` に `cta_type`/`cta_meeting_min`/`pitch_kit_slugs` 軸を足して A/B 可能にするのは interaction 蓄積後。

### 適用済み差分(§2.5 ストレステスト由来、D1〜D9)

| # | 差分 | 適用先 |
|---|---|---|
| D1 | `workflow_type` を CHECK enum → 参照テーブル化 + 11値追加(field_service_dispatch 他) | §4 `00003`、§5 Go const、§9.5 |
| D2 | `workflow.scope`(internal_ops/client_delivered/product_embedded) | §4 `00003`、§5、§6 プロンプト |
| D3 | `company.industry_group`(粗い閉 enum 13値)を集計キーに。`industry_norm` は自由文据置 | §4 `00001`、`v_lesson_rollup` GROUP BY |
| D4 | `company.parent_company_id` + `entity_role`(グループ/持株構造) | §4 `00001` |
| D5 | `company_location` 子テーブル(多拠点) | §4 `00001` |
| D6 | `fact.category` に `license`/`qualification`/`gov_program` 追加(構造化 `value` JSON) | §4 `00001` コメント、§5・§6 |
| D7 | `company.listing_status` + `ticker`、売上追跡を分岐 | §4 `00001`、§6 プロンプト、§9.4 |
| D8 | `company.website_host` を dedup 中間フォールバックキーに | §4 `00001`(dedup 順: corporate_number→website_host→name_norm+prefecture) |
| D9 | ドキュメント修正: 代表値NULL許容・代表値選定ルール・設備/認証は製造業のみ→製造+建設+設備+通信 | §2 表、§9.3、§6 プロンプト |

### 適用済み差分(実例メール検証由来、D-E1〜D-E8)

実在の高品質営業メールを基準に現設計を逆検証。判定: 現状は**部分的にしか同等を作れず、送信者の placeholder 化要件を満たさない**(送信者の置き場なし・方法論の置き場なし・本文が fact を引用しない)。下記で**同等以上**に。

| # | 差分 | 適用先 |
|---|---|---|
| D-E1 | `outreach_email.is_template` + `placeholders` JSON。トークン文法 `{{name}}`/`{{name|fallback}}`、予約語クローズド | §4 `00004` |
| D-E2 | `sender_profile` テーブル(送信者の実値・人間設定・企業横断不変・**agent 不可視**) | §4 新 `00008` |
| D-E3 | `pitch_kit` テーブル(**任意**の参考スニペット集、seed 空)。FDE 方法論/CTA の姿勢はプロンプト指示で自然生成、登録があれば参考として注入(逐語強制しない) | §4 新 `00009`、§6 PITCH HINTS |
| D-E4 | `email_fact_citation`(本文が引用したソース付き fact)+ `v_email_fact_provenance`。無根拠パーソナライズを防止 | §4 `00004`、§7 view |
| D-E5 | `outreach_email` に `cta_type`/`cta_meeting_min`/`pitch_kit_slugs`(学習/フィルタ用) | §4 `00004` |
| D-E6 | `trg_email_immutable` を拡張し `is_template`/`placeholders` も凍結 | §4 `00004` |
| D-E7 | `render-email` CLI + `get_rendered_email` 読取ツール(置換、**書込ゼロ・version 不変・agent 不可視**) | §5、§6.5、§7 |
| D-E8 | `save_outreach_email` 入力拡張(placeholders/cited_fact_ids/cta/body_anchor)+ 実名ハードコード禁止・本文逐語照合の検証 | §5、§6 STEP 5 |

送信者・宛名は**保存本文に placeholder のまま残り**、送信時に `render-email` が `sender_profile` + 宛名で置換(担当者不明なら `ご担当者様` fallback)。保存物は再利用可能なテンプレートで、不変性・バージョン管理は無傷。

---

## 付録: 設計プロセス

本書は2つの設計ワークフロー(各々が複数の独立設計案を競合させ、独立審査し、統合)と実企業 **24社**(名前のみ10社 + URL/業種既知14社)の並行リサーチ、複数回のユーザー意思決定を統合したもの。FDE データモデルは fde-learning 設計(審査 91 点)を基に fde-rigorous/fde-lean の最良点を移植。company テーブルは実企業の属性取得率で逆算・検証し、机上設計の誤り(売上カラム化・名前単独 dedup・workflow_type CHECK enum・設備=製造業のみ等)を是正した。1回目(名前のみ10社)で基本スキーマを逆算、2回目(URL既知14社)で workflow_type の開放系性・受託サービス業の scope 問題・グループ構造を炙り出し D1〜D9 を適用。

メール品質は実在の高品質営業メールを**サンプル(トーン・構成・長さ感の参考)**として逆検証し、D-E1〜D-E8 を適用。ただしサンプルの**文章を逐語でテンプレ化はしない** — メールは企業ごとに agent が自然生成し、送信者・宛名は placeholder(`{{sender_*}}`/`{{recipient_name|ご担当者様}}`)のまま保存して送信時に `render-email` が差し込む。FDE 方法論や言い回しは固定文の焼き付けでなくプロンプトの方針指示で表現し、任意の `pitch_kit` hint があれば参考として渡す。設計書にはいかなる特定の送信者名・サンプル文言も含めない(仕組みのみを定義)。
