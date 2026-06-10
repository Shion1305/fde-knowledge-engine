package cmd

import (
	"context"
	"os/signal"
	"syscall"

	"github.com/shion1305/fde-knowledge-engine/internal/mcpserver"
	"github.com/shion1305/fde-knowledge-engine/internal/store"
	"github.com/spf13/cobra"
)

func newServeCmd() *cobra.Command {
	var withholdLearning bool
	c := &cobra.Command{
		Use:   "serve",
		Short: "Run the MCP stdio server (invoked by the research agent)",
		Long: "serve runs the MCP server over stdio. The research agent connects to it\n" +
			"and calls the D1/D2/D3 tools. Pass --agent-mode to withhold the human-only\n" +
			"learning/render tools (the research command sets this automatically).",
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Auto-migrate on startup: the agent launches serve non-interactively
			// and cannot run goose by hand (DESIGN.md §7).
			db, err := store.Open(cmd.Context(), cfg.DatabaseURL, store.Options{AutoMigrate: !cfg.NoAutoMigrate})
			if err != nil {
				return err
			}
			defer db.Close()

			repo := store.NewRepo(db)
			srv := mcpserver.New(repo, mcpserver.Options{WithholdLearningTools: withholdLearning})

			// Stop cleanly on SIGINT/SIGTERM (and when the parent agent closes stdio).
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			return srv.Run(ctx)
		},
	}
	c.Flags().BoolVar(&withholdLearning, "agent-mode", false, "withhold human-only tools (log_interaction/roll_up_lessons/get_rendered_email)")
	return c
}

// withRepo opens the DB (auto-migrating unless disabled) and runs fn with a repo.
func withRepo(ctx context.Context, fn func(context.Context, *store.Repo) error) error {
	db, err := store.Open(ctx, cfg.DatabaseURL, store.Options{AutoMigrate: !cfg.NoAutoMigrate})
	if err != nil {
		return err
	}
	defer db.Close()
	return fn(ctx, store.NewRepo(db))
}
