// Package cmd defines the cobra CLI. The same binary serves MCP over stdio
// (`serve`) and exposes human/CLI verbs. See DESIGN.md §7.
package cmd

import (
	"fmt"
	"os"

	"github.com/shion1305/fde-knowledge-engine/internal/config"
	"github.com/spf13/cobra"
)

// cfg holds the globally-resolved configuration, populated by persistent flags
// in PersistentPreRun before any subcommand runs.
var cfg = config.Defaults()

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "fde-knowledge-engine",
		Short: "Research prospect SMBs and accumulate an FDE knowledge base",
		Long: "fde-knowledge-engine is a single binary that is both an MCP stdio server (serve)\n" +
			"and a CLI. It drives a coding agent to research a Japanese SMB and persist\n" +
			"three deliverables (company analysis, AI-improvement opportunities, a\n" +
			"customized outreach-email draft) into a cross-company knowledge base.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	// Global flags (override config.Defaults). Bound to the shared cfg.
	pf := root.PersistentFlags()
	pf.StringVar(&cfg.DatabaseURL, "database-url", cfg.DatabaseURL, "Postgres connection string (env DATABASE_URL; supports sslnegotiation=direct)")
	pf.StringVar((*string)(&cfg.Engine), "engine", string(cfg.Engine), "research engine: claude|codex (env FIRM_ENGINE)")
	pf.StringVar(&cfg.LogLevel, "log-level", cfg.LogLevel, "log level: debug|info|warn|error (env FIRM_LOG_LEVEL)")
	pf.BoolVar(&cfg.NoAutoMigrate, "no-auto-migrate", cfg.NoAutoMigrate, "disable startup auto-migrate")

	root.AddCommand(
		newServeCmd(),
		newResearchCmd(),
		newCodexLoginCmd(),
		newMigrateCmd(),
		newDoctorCmd(),
		newLogInteractionCmd(),
		newRollUpLessonsCmd(),
		newRenderEmailCmd(),
		newSenderProfileCmd(),
		newPitchKitCmd(),
	)
	return root
}

// Execute runs the CLI. Called from main.
func Execute() {
	if err := newRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
