package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
)

// SetSenderProfile creates or updates a sender profile by slug. Setting
// is_default=true clears the default flag on any other profile first (the
// partial unique index ux_sender_default allows only one default).
func (r *Repo) SetSenderProfile(ctx context.Context, in domain.SenderProfile) error {
	if strings.TrimSpace(in.Slug) == "" {
		return fmt.Errorf("%w: slug is required", domain.ErrValidation)
	}
	if in.SenderOrg == "" || in.SenderName == "" || in.SenderTitle == "" {
		return fmt.Errorf("%w: sender_org, sender_name, sender_title are required", domain.ErrValidation)
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		if in.IsDefault {
			if _, err := tx.ExecContext(ctx, `UPDATE sender_profile SET is_default = 0 WHERE is_default = 1 AND slug <> ?`, in.Slug); err != nil {
				return fmt.Errorf("clear default sender: %w", err)
			}
		}
		now := nowRFC3339()
		var existingID string
		err := tx.QueryRowContext(ctx, `SELECT id FROM sender_profile WHERE slug = ?`, in.Slug).Scan(&existingID)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(ctx, `
				INSERT INTO sender_profile (id, slug, sender_org, sender_name, sender_title, sender_contact, is_default, created_at, updated_at)
				VALUES (?,?,?,?,?,?,?,?,?)`,
				domain.NewID(), in.Slug, in.SenderOrg, in.SenderName, in.SenderTitle,
				nullStr(in.SenderContact), b2i(in.IsDefault), now, now)
			return wrapExec("insert sender_profile", err)
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE sender_profile SET sender_org=?, sender_name=?, sender_title=?, sender_contact=?, is_default=?, updated_at=?
			WHERE id=?`,
			in.SenderOrg, in.SenderName, in.SenderTitle, nullStr(in.SenderContact), b2i(in.IsDefault), now, existingID)
		return wrapExec("update sender_profile", err)
	})
}

// GetSenderProfile loads a profile by slug; slug "" returns the default profile.
func (r *Repo) GetSenderProfile(ctx context.Context, slug string) (*domain.SenderProfile, error) {
	var row *sql.Row
	const cols = `id, slug, sender_org, sender_name, sender_title, COALESCE(sender_contact,''), is_default, created_at, updated_at`
	if slug == "" {
		row = r.db.QueryRowContext(ctx, `SELECT `+cols+` FROM sender_profile WHERE is_default = 1`)
	} else {
		row = r.db.QueryRowContext(ctx, `SELECT `+cols+` FROM sender_profile WHERE slug = ?`, slug)
	}
	p, err := scanSender(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return p, err
}

// ListSenderProfiles returns all profiles ordered by slug.
func (r *Repo) ListSenderProfiles(ctx context.Context) ([]domain.SenderProfile, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, slug, sender_org, sender_name, sender_title, COALESCE(sender_contact,''), is_default, created_at, updated_at
		FROM sender_profile ORDER BY slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.SenderProfile
	for rows.Next() {
		p, err := scanSender(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func scanSender(row interface{ Scan(...any) error }) (*domain.SenderProfile, error) {
	var (
		p                domain.SenderProfile
		isDefault        int
		contact          string
		created, updated string
	)
	if err := row.Scan(&p.ID, &p.Slug, &p.SenderOrg, &p.SenderName, &p.SenderTitle, &contact, &isDefault, &created, &updated); err != nil {
		return nil, err
	}
	p.SenderContact = contact
	p.IsDefault = i2b(isDefault)
	p.CreatedAt = parseTime(created)
	p.UpdatedAt = parseTime(updated)
	return &p, nil
}

// SetPitchKit creates or updates a pitch-kit snippet by slug.
func (r *Repo) SetPitchKit(ctx context.Context, in domain.PitchKit) error {
	if strings.TrimSpace(in.Slug) == "" {
		return fmt.Errorf("%w: slug is required", domain.ErrValidation)
	}
	if !validPitchKind(in.Kind) {
		return fmt.Errorf("%w: invalid kind %q", domain.ErrValidation, in.Kind)
	}
	if strings.TrimSpace(in.Body) == "" {
		return fmt.Errorf("%w: body is required", domain.ErrValidation)
	}
	lang := in.Language
	if lang == "" {
		lang = "ja"
	}
	return r.withTx(ctx, func(tx *sql.Tx) error {
		if in.IsDefault {
			if _, err := tx.ExecContext(ctx,
				`UPDATE pitch_kit SET is_default = 0 WHERE is_default = 1 AND kind = ? AND language = ? AND slug <> ?`,
				in.Kind, lang, in.Slug); err != nil {
				return fmt.Errorf("clear default pitch_kit: %w", err)
			}
		}
		now := nowRFC3339()
		var existingID string
		err := tx.QueryRowContext(ctx, `SELECT id FROM pitch_kit WHERE slug = ?`, in.Slug).Scan(&existingID)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(ctx, `
				INSERT INTO pitch_kit (id, slug, kind, language, body, is_default, created_at, updated_at)
				VALUES (?,?,?,?,?,?,?,?)`,
				domain.NewID(), in.Slug, in.Kind, lang, in.Body, b2i(in.IsDefault), now, now)
			return wrapExec("insert pitch_kit", err)
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE pitch_kit SET kind=?, language=?, body=?, is_default=?, updated_at=? WHERE id=?`,
			in.Kind, lang, in.Body, b2i(in.IsDefault), now, existingID)
		return wrapExec("update pitch_kit", err)
	})
}

// ListPitchKits returns all snippets ordered by kind, slug.
func (r *Repo) ListPitchKits(ctx context.Context) ([]domain.PitchKit, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, slug, kind, language, body, is_default, created_at, updated_at
		FROM pitch_kit ORDER BY kind, slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PitchKit
	for rows.Next() {
		var (
			k                domain.PitchKit
			isDefault        int
			created, updated string
		)
		if err := rows.Scan(&k.ID, &k.Slug, &k.Kind, &k.Language, &k.Body, &isDefault, &created, &updated); err != nil {
			return nil, err
		}
		k.IsDefault = i2b(isDefault)
		k.CreatedAt = parseTime(created)
		k.UpdatedAt = parseTime(updated)
		out = append(out, k)
	}
	return out, rows.Err()
}

func validPitchKind(k string) bool {
	switch k {
	case "methodology", "cta", "signoff", "opening", "avoid":
		return true
	}
	return false
}

func wrapExec(what string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
