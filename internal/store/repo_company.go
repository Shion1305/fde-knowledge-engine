package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// companyColumns lists every selectable company column in a fixed order shared
// by all company scans.
const companyColumns = `id, query_name, canonical_name, name_norm, corporate_number,
	website, website_host, prefecture, address_hq, industry, industry_norm,
	industry_group, founded_year, parent_company_id, entity_role, listing_status,
	ticker, employee_count, representative, identified, identity_confidence,
	status, aliases, raw, created_at, updated_at`

// scanCompany scans one company row in companyColumns order.
func scanCompany(row interface{ Scan(...any) error }) (*domain.Company, error) {
	var (
		c                                  domain.Company
		corpNum, website, host, pref, addr sql.NullString
		industry, indNorm, indGroup        sql.NullString
		foundedYear                        sql.NullInt64
		parentID, ticker, rep              sql.NullString
		empCount                           sql.NullInt64
		identified                         int
		aliasesJSON, rawJSON               string
		createdAt, updatedAt               string
	)
	err := row.Scan(
		&c.ID, &c.QueryName, &c.CanonicalName, &c.NameNorm, &corpNum,
		&website, &host, &pref, &addr, &industry, &indNorm,
		&indGroup, &foundedYear, &parentID, &c.EntityRole, &c.ListingStatus,
		&ticker, &empCount, &rep, &identified, &c.IdentityConfidence,
		&c.Status, &aliasesJSON, &rawJSON, &createdAt, &updatedAt,
	)
	if err != nil {
		return nil, err
	}
	c.CorporateNumber = strOf(corpNum)
	c.Website = strOf(website)
	c.WebsiteHost = strOf(host)
	c.Prefecture = strOf(pref)
	c.AddressHQ = strOf(addr)
	c.Industry = strOf(industry)
	c.IndustryNorm = strOf(indNorm)
	c.IndustryGroup = strOf(indGroup)
	c.FoundedYear = intOf(foundedYear)
	c.ParentCompanyID = strOf(parentID)
	c.Ticker = strOf(ticker)
	c.EmployeeCount = intOf(empCount)
	c.Representative = strOf(rep)
	c.Identified = i2b(identified)
	c.CreatedAt = parseTime(createdAt)
	c.UpdatedAt = parseTime(updatedAt)
	if c.Aliases, err = unmarshalJSONArray(aliasesJSON); err != nil {
		return nil, err
	}
	if c.Raw, err = unmarshalJSONObject(rawJSON); err != nil {
		return nil, err
	}
	return &c, nil
}

// getCompany loads one company by id within or outside a tx.
func getCompany(ctx context.Context, q queryer, id string) (*domain.Company, error) {
	row := q.QueryRowContext(ctx, `SELECT `+companyColumns+` FROM company WHERE id = ?`, id)
	c, err := scanCompany(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return c, err
}

// UpsertCompany resolves an existing company via the two-tier dedup order
// (corporate_number → website_host → name_norm+prefecture) or creates a new one.
// identity_confidence < 0.70 sets status='email_gated' (DESIGN.md §1).
func (r *Repo) UpsertCompany(ctx context.Context, in domain.UpsertCompany) (domain.UpsertCompanyResult, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.UpsertCompanyResult{}, fmt.Errorf("%w: name is required", domain.ErrValidation)
	}
	if in.IdentityConfidence < 0 || in.IdentityConfidence > 1 {
		return domain.UpsertCompanyResult{}, fmt.Errorf("%w: identity_confidence must be 0..1", domain.ErrValidation)
	}
	if in.IndustryGroup != "" && !validIndustryGroup(in.IndustryGroup) {
		return domain.UpsertCompanyResult{}, fmt.Errorf("%w: unknown industry_group %q", domain.ErrValidation, in.IndustryGroup)
	}

	nameNorm := normalizeName(name)
	host := websiteHost(in.Domain)
	gated := in.IdentityConfidence < domain.EmailGateThreshold

	var res domain.UpsertCompanyResult
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		existingID, err := dedupFind(ctx, tx, in.CorporateNumber, host, nameNorm, in.Prefecture)
		if err != nil {
			return err
		}
		now := nowRFC3339()
		aliasesJSON, err := marshalJSONArray(in.Aliases)
		if err != nil {
			return err
		}
		rawJSON, err := marshalJSONObject(in.Raw)
		if err != nil {
			return err
		}
		status := "researched"
		if gated {
			status = "email_gated"
		}

		if existingID != "" {
			// Update mutable enrichment fields; keep the strongest known values.
			_, err = tx.ExecContext(ctx, `
				UPDATE company SET
					canonical_name = ?, name_norm = ?,
					corporate_number = COALESCE(NULLIF(?,''), corporate_number),
					website = COALESCE(NULLIF(?,''), website),
					website_host = COALESCE(NULLIF(?,''), website_host),
					prefecture = COALESCE(NULLIF(?,''), prefecture),
					industry = COALESCE(NULLIF(?,''), industry),
					industry_norm = COALESCE(NULLIF(?,''), industry_norm),
					industry_group = COALESCE(NULLIF(?,''), industry_group),
					identity_confidence = ?,
					status = CASE WHEN status IN ('contacted','archived','ready') THEN status ELSE ? END,
					aliases = ?, raw = ?, updated_at = ?
				WHERE id = ?`,
				name, nameNorm, in.CorporateNumber, in.Domain, host, in.Prefecture,
				in.Industry, in.IndustryNorm, in.IndustryGroup, in.IdentityConfidence,
				status, aliasesJSON, rawJSON, now, existingID)
			if err != nil {
				return fmt.Errorf("update company: %w", err)
			}
			res = domain.UpsertCompanyResult{CompanyID: existingID, Created: false, Gated: gated}
		} else {
			id := domain.NewID()
			_, err = tx.ExecContext(ctx, `
				INSERT INTO company
					(id, query_name, canonical_name, name_norm, corporate_number,
					 website, website_host, prefecture, industry, industry_norm,
					 industry_group, identity_confidence, identified, status,
					 aliases, raw, created_at, updated_at)
				VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				id, name, name, nameNorm, nullStr(in.CorporateNumber),
				nullStr(in.Domain), nullStr(host), nullStr(in.Prefecture),
				nullStr(in.Industry), nullStr(in.IndustryNorm), nullStr(in.IndustryGroup),
				in.IdentityConfidence, b2i(!gated && in.IdentityConfidence >= domain.EmailGateThreshold),
				status, aliasesJSON, rawJSON, now, now)
			if err != nil {
				return fmt.Errorf("insert company: %w", err)
			}
			res = domain.UpsertCompanyResult{CompanyID: id, Created: true, Gated: gated}
		}

		return syncTags(ctx, tx, res.CompanyID, in.Tags)
	})
	return res, err
}

// dedupFind applies the two-tier dedup order and returns the matched company id
// or "" if none matched.
func dedupFind(ctx context.Context, tx *sql.Tx, corpNum, host, nameNorm, prefecture string) (string, error) {
	// 1. authoritative key: corporate_number.
	if corpNum != "" {
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id FROM company WHERE corporate_number = ?`, corpNum).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("dedup by corporate_number: %w", err)
		}
	}
	// 2. intermediate fallback: website_host (non-unique; take the single match).
	if host != "" {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM company WHERE website_host = ?`, host)
		if err != nil {
			return "", fmt.Errorf("dedup by website_host: %w", err)
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return "", err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return "", err
		}
		if len(ids) == 1 {
			return ids[0], nil // unambiguous host match
		}
		// >1 means a multi-domain/ambiguous host; fall through to name+region.
	}
	// 3. final fallback: (name_norm, prefecture).
	if nameNorm != "" {
		var id string
		err := tx.QueryRowContext(ctx,
			`SELECT id FROM company WHERE name_norm = ? AND COALESCE(prefecture,'') = COALESCE(?,'')`,
			nameNorm, prefecture).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("dedup by name+region: %w", err)
		}
	}
	return "", nil
}

// syncTags ensures the given tags exist and links them to the company.
func syncTags(ctx context.Context, tx *sql.Tx, companyID string, tags []domain.TagInput) error {
	for _, t := range tags {
		if strings.TrimSpace(t.Value) == "" {
			continue
		}
		var tagID string
		err := tx.QueryRowContext(ctx, `SELECT id FROM tag WHERE kind = ? AND value = ?`, t.Kind, t.Value).Scan(&tagID)
		if errors.Is(err, sql.ErrNoRows) {
			tagID = domain.NewID()
			if _, err = tx.ExecContext(ctx, `INSERT INTO tag (id, kind, value) VALUES (?,?,?)`, tagID, t.Kind, t.Value); err != nil {
				return fmt.Errorf("insert tag: %w", err)
			}
		} else if err != nil {
			return fmt.Errorf("lookup tag: %w", err)
		}
		if _, err = tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO company_tag (company_id, tag_id) VALUES (?,?)`, companyID, tagID); err != nil {
			return fmt.Errorf("link tag: %w", err)
		}
	}
	return nil
}

// FindCompany is the dedup probe used before creation.
func (r *Repo) FindCompany(ctx context.Context, q domain.CompanyProbe) ([]domain.CompanyMatch, error) {
	var matches []domain.CompanyMatch
	seen := map[string]bool{}
	add := func(id, name string, score float64) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		matches = append(matches, domain.CompanyMatch{CompanyID: id, Name: name, Score: score})
	}

	if q.CorporateNumber != "" {
		rows, err := r.db.QueryContext(ctx, `SELECT id, canonical_name FROM company WHERE corporate_number = ?`, q.CorporateNumber)
		if err != nil {
			return nil, err
		}
		collect(rows, func(id, name string) { add(id, name, 1.0) })
	}
	if host := websiteHost(q.Domain); host != "" {
		rows, err := r.db.QueryContext(ctx, `SELECT id, canonical_name FROM company WHERE website_host = ?`, host)
		if err != nil {
			return nil, err
		}
		collect(rows, func(id, name string) { add(id, name, 0.85) })
	}
	if nn := normalizeName(q.Name); nn != "" {
		rows, err := r.db.QueryContext(ctx,
			`SELECT id, canonical_name, prefecture FROM company WHERE name_norm = ?`, nn)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, name string
			var pref sql.NullString
			if err := rows.Scan(&id, &name, &pref); err != nil {
				rows.Close()
				return nil, err
			}
			score := 0.6
			if q.Prefecture != "" && strOf(pref) == q.Prefecture {
				score = 0.75
			}
			add(id, name, score)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return matches, nil
}

// collect drains a 2-column (id,name) rows iterator into fn, closing rows.
func collect(rows *sql.Rows, fn func(id, name string)) {
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if rows.Scan(&id, &name) == nil {
			fn(id, name)
		}
	}
}

// validIndustryGroup mirrors the company.industry_group CHECK enum.
func validIndustryGroup(g string) bool {
	switch g {
	case "manufacturing", "construction_setsubi", "engineering_design_services",
		"bpo_business_services", "ecommerce_retail", "wholesale_trading",
		"telecom_infrastructure", "media_broadcasting", "marketing_creative",
		"software_saas", "facility_maintenance_services", "welfare_healthcare", "other":
		return true
	}
	return false
}

// queryer is the read surface shared by *sql.DB and *sql.Tx.
type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}
