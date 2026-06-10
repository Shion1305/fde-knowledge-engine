package cmd

import (
	"context"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
	"github.com/shion1305/fde-knowledge-engine/internal/store"
	"github.com/spf13/cobra"
)

func newSenderProfileCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "sender-profile",
		Short: "Manage sender identities used to render email templates (human-set, agent-invisible)",
	}
	c.AddCommand(newSenderSetCmd(), newSenderListCmd())
	return c
}

func newSenderSetCmd() *cobra.Command {
	var p domain.SenderProfile
	c := &cobra.Command{
		Use:   "set",
		Short: "Create or update a sender profile",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withRepo(cmd.Context(), func(ctx context.Context, repo *store.Repo) error {
				if err := repo.SetSenderProfile(ctx, p); err != nil {
					return err
				}
				cmd.Printf("sender-profile %q saved (default=%v)\n", p.Slug, p.IsDefault)
				return nil
			})
		},
	}
	f := c.Flags()
	f.StringVar(&p.Slug, "slug", "", "profile slug (e.g. default) [required]")
	f.StringVar(&p.SenderOrg, "org", "", "sender organization name [required]")
	f.StringVar(&p.SenderName, "name", "", "sender person name [required]")
	f.StringVar(&p.SenderTitle, "title", "", "sender title [required]")
	f.StringVar(&p.SenderContact, "contact", "", "signature contact (optional)")
	f.BoolVar(&p.IsDefault, "default", false, "mark this profile as the default")
	_ = c.MarkFlagRequired("slug")
	_ = c.MarkFlagRequired("org")
	_ = c.MarkFlagRequired("name")
	_ = c.MarkFlagRequired("title")
	return c
}

func newSenderListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List sender profiles",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withRepo(cmd.Context(), func(ctx context.Context, repo *store.Repo) error {
				ps, err := repo.ListSenderProfiles(ctx)
				if err != nil {
					return err
				}
				if len(ps) == 0 {
					cmd.Println("(no sender profiles; set one with `sender-profile set`)")
					return nil
				}
				for _, p := range ps {
					def := ""
					if p.IsDefault {
						def = " [default]"
					}
					cmd.Printf("%s%s: %s / %s / %s\n", p.Slug, def, p.SenderOrg, p.SenderTitle, p.SenderName)
				}
				return nil
			})
		},
	}
}
