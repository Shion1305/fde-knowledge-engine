package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/shion1305/fde-knowledge-engine/internal/research"
	"github.com/shion1305/fde-knowledge-engine/internal/store"
	"github.com/spf13/cobra"
)

func newResearchCmd() *cobra.Command {
	var dryRun bool
	c := &cobra.Command{
		Use:   "research <freetext>",
		Short: "Research a prospect company via a coding agent and persist D1/D2/D3",
		Long: "research augments your free text with the FDE research prompt and launches\n" +
			"the configured coding agent (claude|codex). The agent connects back to this\n" +
			"binary's MCP server and saves the three deliverables. User config is never\n" +
			"touched: the engine is wired with ephemeral, process-local configuration only.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			freeText := strings.Join(args, " ")
			return runResearch(cmd.Context(), cmd, freeText, dryRun)
		},
	}
	c.Flags().BoolVar(&dryRun, "dry-run", false, "print the augmented prompt and engine wiring, then exit without launching")
	return c
}

func runResearch(ctx context.Context, cmd *cobra.Command, freeText string, dryRun bool) error {
	// Resolve this binary's absolute path for the serve command the agent runs.
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve own path: %w", err)
	}

	// Build the prompt, pulling optional pitch_kit hints from the DB.
	hints, err := pitchHints(ctx)
	if err != nil {
		return err
	}
	prompt, err := research.BuildResearchPrompt(research.PromptData{
		FreeText:   freeText,
		Date:       time.Now().Format("2006-01-02"),
		PitchHints: hints,
	})
	if err != nil {
		return err
	}

	// The agent launches the MCP server in agent-mode (learning tools withheld),
	// pointed at the same DB and log level the CLI uses.
	serveArgs := []string{"serve", "--agent-mode"}
	extra := []string{"--database-url", cfg.DatabaseURL, "--log-level", cfg.LogLevel}
	if cfg.NoAutoMigrate {
		extra = append(extra, "--no-auto-migrate")
	}

	req := research.RunRequest{
		Prompt:         prompt,
		ServerCommand:  self,
		ServerArgs:     serveArgs,
		ExtraServeArgs: extra,
	}

	if dryRun {
		cmd.Printf("engine: %s\n", cfg.Engine)
		cmd.Printf("serve command: %s %s\n", self, strings.Join(append(serveArgs, extra...), " "))
		cmd.Println("--- augmented prompt ---")
		cmd.Println(prompt)
		return nil
	}

	runner, err := research.Get(string(cfg.Engine))
	if err != nil {
		return err
	}
	if err := runner.Available(ctx); err != nil {
		return err
	}

	cmd.Printf("researching with %s (db: %s)…\n", cfg.Engine, store.RedactDSN(cfg.DatabaseURL))
	onEvent := func(ev research.ResearchEvent) {
		switch ev.Kind {
		case research.EventToolCall:
			cmd.Printf("  → tool: %s\n", ev.Tool)
		case research.EventError:
			fmt.Fprintf(os.Stderr, "  ! %s\n", ev.Text)
		case research.EventText:
			// Keep agent prose quiet by default; show at debug level.
			if cfg.LogLevel == "debug" {
				cmd.Printf("  %s\n", truncate(ev.Text, 200))
			}
		}
	}
	if err := runner.Run(ctx, req, onEvent); err != nil {
		return err
	}
	cmd.Println("done.")
	return nil
}

// pitchHints renders any registered pitch_kit snippets into a hints block, or
// returns "" (which BuildResearchPrompt turns into "(なし)"). Empty by default.
func pitchHints(ctx context.Context) (string, error) {
	var hints string
	err := withRepo(ctx, func(ctx context.Context, repo *store.Repo) error {
		kits, err := repo.ListPitchKits(ctx)
		if err != nil {
			return err
		}
		var b strings.Builder
		for _, k := range kits {
			label := k.Kind
			if k.Kind == "avoid" {
				label = "avoid(使わない表現)"
			}
			fmt.Fprintf(&b, "- [%s] %s\n", label, k.Body)
		}
		hints = strings.TrimRight(b.String(), "\n")
		return nil
	})
	return hints, err
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
