package cmd

import (
	"context"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
	"github.com/shion1305/fde-knowledge-engine/internal/store"
	"github.com/spf13/cobra"
)

func newPitchKitCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "pitch-kit",
		Short: "Manage optional reference snippets injected as PITCH HINTS into the research prompt",
	}
	c.AddCommand(newPitchKitSetCmd(), newPitchKitListCmd())
	return c
}

func newPitchKitSetCmd() *cobra.Command {
	var k domain.PitchKit
	c := &cobra.Command{
		Use:   "set",
		Short: "Create or update a pitch-kit snippet (kind: methodology|cta|signoff|opening|avoid)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withRepo(cmd.Context(), func(ctx context.Context, repo *store.Repo) error {
				if err := repo.SetPitchKit(ctx, k); err != nil {
					return err
				}
				cmd.Printf("pitch-kit %q saved (kind=%s, default=%v)\n", k.Slug, k.Kind, k.IsDefault)
				return nil
			})
		},
	}
	f := c.Flags()
	f.StringVar(&k.Slug, "slug", "", "snippet slug [required]")
	f.StringVar(&k.Kind, "kind", "", "methodology|cta|signoff|opening|avoid [required]")
	f.StringVar(&k.Language, "language", "ja", "ja|en")
	f.StringVar(&k.Body, "body", "", "the snippet text (avoid kind = an expression to NOT use) [required]")
	f.BoolVar(&k.IsDefault, "default", false, "mark default for its (kind,language)")
	_ = c.MarkFlagRequired("slug")
	_ = c.MarkFlagRequired("kind")
	_ = c.MarkFlagRequired("body")
	return c
}

func newPitchKitListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List pitch-kit snippets",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withRepo(cmd.Context(), func(ctx context.Context, repo *store.Repo) error {
				ks, err := repo.ListPitchKits(ctx)
				if err != nil {
					return err
				}
				if len(ks) == 0 {
					cmd.Println("(no pitch-kit snippets; the prompt uses methodology guidance only)")
					return nil
				}
				for _, k := range ks {
					def := ""
					if k.IsDefault {
						def = " [default]"
					}
					cmd.Printf("%s%s (%s/%s): %s\n", k.Slug, def, k.Kind, k.Language, k.Body)
				}
				return nil
			})
		},
	}
}
