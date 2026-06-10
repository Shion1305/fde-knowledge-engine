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
			if _, err := tx.ExecContext(ctx, `UPDATE sender_profile SET is_default = FALSE WHERE is_default = TRUE AND slug <> $1`, in.Slug); err != nil {
				return fmt.Errorf("clear default sender: %w", err)
			}
		}
		ts := now()
		var existingID string
		err := tx.QueryRowContext(ctx, `SELECT id FROM sender_profile WHERE slug = $1`, in.Slug).Scan(&existingID)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(ctx, `
				INSERT INTO sender_profile (id, slug, sender_org, sender_name, sender_title, sender_contact, is_default, created_at, updated_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
				domain.NewID(), in.Slug, in.SenderOrg, in.SenderName, in.SenderTitle,
				nullStr(in.SenderContact), in.IsDefault, ts, ts)
			return wrapExec("insert sender_profile", err)
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE sender_profile SET sender_org=$1, sender_name=$2, sender_title=$3, sender_contact=$4, is_default=$5, updated_at=$6
			WHERE id=$7`,
			in.SenderOrg, in.SenderName, in.SenderTitle, nullStr(in.SenderContact), in.IsDefault, ts, existingID)
		return wrapExec("update sender_profile", err)
	})
}

// GetSenderProfile loads a profile by slug; slug "" returns the default profile.
func (r *Repo) GetSenderProfile(ctx context.Context, slug string) (*domain.SenderProfile, error) {
	var row *sql.Row
	const cols = `id, slug, sender_org, sender_name, sender_title, COALESCE(sender_contact,''), is_default, created_at, updated_at`
	if slug == "" {
		row = r.db.QueryRowContext(ctx, `SELECT `+cols+` FROM sender_profile WHERE is_default = TRUE`)
	} else {
		row = r.db.QueryRowContext(ctx, `SELECT `+cols+` FROM sender_profile WHERE slug = $1`, slug)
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
		p       domain.SenderProfile
		contact string
	)
	if err := row.Scan(&p.ID, &p.Slug, &p.SenderOrg, &p.SenderName, &p.SenderTitle, &contact, &p.IsDefault, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.SenderContact = contact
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
				`UPDATE pitch_kit SET is_default = FALSE WHERE is_default = TRUE AND kind = $1 AND language = $2 AND slug <> $3`,
				in.Kind, lang, in.Slug); err != nil {
				return fmt.Errorf("clear default pitch_kit: %w", err)
			}
		}
		ts := now()
		var existingID string
		err := tx.QueryRowContext(ctx, `SELECT id FROM pitch_kit WHERE slug = $1`, in.Slug).Scan(&existingID)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(ctx, `
				INSERT INTO pitch_kit (id, slug, kind, language, body, is_default, created_at, updated_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
				domain.NewID(), in.Slug, in.Kind, lang, in.Body, in.IsDefault, ts, ts)
			return wrapExec("insert pitch_kit", err)
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE pitch_kit SET kind=$1, language=$2, body=$3, is_default=$4, updated_at=$5 WHERE id=$6`,
			in.Kind, lang, in.Body, in.IsDefault, ts, existingID)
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
		var k domain.PitchKit
		if err := rows.Scan(&k.ID, &k.Slug, &k.Kind, &k.Language, &k.Body, &k.IsDefault, &k.CreatedAt, &k.UpdatedAt); err != nil {
			return nil, err
		}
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
