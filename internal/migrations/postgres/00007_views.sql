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
-- 注: Postgres は HAVING で SELECT エイリアス(n)を参照できないため COUNT(*) を直接書く。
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
HAVING COUNT(*) >= 3;        -- 支持がある時のみ一般化
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP VIEW IF EXISTS v_lesson_rollup;
DROP VIEW IF EXISTS v_email_fact_provenance;
DROP VIEW IF EXISTS v_email_provenance;
-- +goose StatementEnd
