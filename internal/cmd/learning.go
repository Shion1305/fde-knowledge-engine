package cmd

import (
	"context"

	"github.com/shion1305/fde-knowledge-engine/internal/domain"
	"github.com/shion1305/fde-knowledge-engine/internal/store"
	"github.com/spf13/cobra"
)

func newLogInteractionCmd() *cobra.Command {
	var (
		in             domain.InteractionInput
		opportunityIDs []string
	)
	c := &cobra.Command{
		Use:   "log-interaction",
		Short: "Record a real-world outreach outcome (human/CLI only)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			in.OpportunityIDs = opportunityIDs
			return withRepo(cmd.Context(), func(ctx context.Context, repo *store.Repo) error {
				id, err := repo.LogInteraction(ctx, in)
				if err != nil {
					return err
				}
				cmd.Printf("interaction %s recorded (%s/%s)\n", id, in.Kind, in.Outcome)
				return nil
			})
		},
	}
	f := c.Flags()
	f.StringVar(&in.CompanyID, "company", "", "company id [required]")
	f.StringVar(&in.EmailID, "email", "", "email id the outcome relates to (optional)")
	f.StringVar(&in.Kind, "kind", "", "sent|opened|replied|meeting|call|won|lost|no_response [required]")
	f.StringVar(&in.Outcome, "outcome", "pending", "pending|positive|neutral|negative")
	f.StringVar(&in.OccurredAt, "occurred-at", "", "RFC3339 timestamp (empty = now)")
	f.StringVar(&in.Notes, "notes", "", "free-text notes")
	f.StringSliceVar(&opportunityIDs, "opportunity", nil, "opportunity id(s) that landed (repeatable)")
	_ = c.MarkFlagRequired("company")
	_ = c.MarkFlagRequired("kind")
	return c
}

func newRollUpLessonsCmd() *cobra.Command {
	var minSupport int
	c := &cobra.Command{
		Use:   "roll-up-lessons",
		Short: "Aggregate interactions into generalized lessons_learned (CLI/cron only)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withRepo(cmd.Context(), func(ctx context.Context, repo *store.Repo) error {
				n, err := repo.RollUpLessons(ctx, minSupport)
				if err != nil {
					return err
				}
				cmd.Printf("lessons upserted: %d\n", n)
				return nil
			})
		},
	}
	c.Flags().IntVar(&minSupport, "min-support", 3, "minimum support count to generalize a lesson")
	return c
}
