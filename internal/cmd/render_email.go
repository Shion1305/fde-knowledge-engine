package cmd

import (
	"context"
	"fmt"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
	"github.com/shion1305/fde-knowledge-engine/internal/mcpserver"
	"github.com/shion1305/fde-knowledge-engine/internal/store"
	"github.com/spf13/cobra"
)

func newRenderEmailCmd() *cobra.Command {
	var (
		companyID  string
		senderSlug string
		recipient  string
		version    int
	)
	c := &cobra.Command{
		Use:   "render-email",
		Short: "Render an outreach-email template by substituting sender/recipient (read-only)",
		Long: "render-email loads the stored email TEMPLATE and substitutes the sender_profile\n" +
			"and recipient at send time. It writes nothing and does not create a new version.\n" +
			"If the recipient is omitted, the {{recipient_name|ご担当者様}} fallback fires.\n" +
			"Exits non-zero if any token is left unsubstituted.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withRepo(cmd.Context(), func(ctx context.Context, repo *store.Repo) error {
				email, err := repo.GetOutreachEmail(ctx, companyID, version)
				if err != nil {
					return err
				}
				sender, err := repo.GetSenderProfile(ctx, senderSlug)
				if err != nil {
					if err == domain.ErrNotFound {
						where := "default"
						if senderSlug != "" {
							where = fmt.Sprintf("slug %q", senderSlug)
						}
						return fmt.Errorf("no sender_profile (%s); set one with `sender-profile set`", where)
					}
					return err
				}
				brief, _ := repo.GetResearchBrief(ctx, companyID)
				companyName := ""
				if brief != nil && brief.Company != nil {
					companyName = brief.Company.CanonicalName
				}
				vals := mcpserver.RenderValues{
					SenderOrg:     sender.SenderOrg,
					SenderName:    sender.SenderName,
					SenderTitle:   sender.SenderTitle,
					SenderContact: sender.SenderContact,
					RecipientName: recipient,
					CompanyName:   companyName,
				}
				subj, u1 := mcpserver.Render(email.Subject, vals)
				body, u2 := mcpserver.Render(email.Body, vals)
				cmd.Printf("Subject: %s\n\n%s\n", subj, body)

				if un := append(u1, u2...); len(un) > 0 {
					return fmt.Errorf("unsubstituted tokens (no value, no fallback): %v", dedupStrings(un))
				}
				return nil
			})
		},
	}
	f := c.Flags()
	f.StringVar(&companyID, "company", "", "company id [required]")
	f.StringVar(&senderSlug, "sender", "", "sender_profile slug (empty = default profile)")
	f.StringVar(&recipient, "recipient", "", "recipient name (empty fires the ご担当者様 fallback)")
	f.IntVar(&version, "version", 0, "email version (0 = current)")
	_ = c.MarkFlagRequired("company")
	return c
}

func dedupStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
