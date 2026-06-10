package cmd

import (
	"context"

	"github.com/shion1305/fde-knowledge-engine/internal/store"
	"github.com/spf13/cobra"
)

func newMigrateCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "migrate",
		Short: "Apply or inspect database migrations",
	}
	c.AddCommand(
		&cobra.Command{
			Use:   "up",
			Short: "Migrate to the latest version",
			RunE: func(cmd *cobra.Command, _ []string) error {
				return withDB(cmd.Context(), func(ctx context.Context, db *store.DB) error {
					if err := store.MigrateUp(ctx, db.SQL); err != nil {
						return err
					}
					v, err := store.MigrateStatus(ctx, db.SQL)
					if err != nil {
						return err
					}
					cmd.Printf("migrated up: version %d (%s)\n", v, db.Redacted())
					return nil
				})
			},
		},
		&cobra.Command{
			Use:   "down",
			Short: "Roll back one migration",
			RunE: func(cmd *cobra.Command, _ []string) error {
				return withDB(cmd.Context(), func(ctx context.Context, db *store.DB) error {
					if err := store.MigrateDown(ctx, db.SQL); err != nil {
						return err
					}
					v, err := store.MigrateStatus(ctx, db.SQL)
					if err != nil {
						return err
					}
					cmd.Printf("migrated down: version %d (%s)\n", v, db.Redacted())
					return nil
				})
			},
		},
		&cobra.Command{
			Use:   "status",
			Short: "Show current migration version",
			RunE: func(cmd *cobra.Command, _ []string) error {
				return withDB(cmd.Context(), func(ctx context.Context, db *store.DB) error {
					v, err := store.MigrateStatus(ctx, db.SQL)
					if err != nil {
						return err
					}
					cmd.Printf("version: %d (%s)\n", v, db.Redacted())
					return nil
				})
			},
		},
	)
	return c
}

// withDB opens the database WITHOUT auto-migrating (migrate verbs control
// migration explicitly) and passes it to fn, closing afterward.
func withDB(ctx context.Context, fn func(context.Context, *store.DB) error) error {
	db, err := store.Open(ctx, cfg.DatabaseURL, store.Options{AutoMigrate: false})
	if err != nil {
		return err
	}
	defer db.Close()
	return fn(ctx, db)
}
