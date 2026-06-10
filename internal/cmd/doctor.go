package cmd

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/shion1305/fde-knowledge-engine/internal/research"
	"github.com/shion1305/fde-knowledge-engine/internal/store"
	"github.com/spf13/cobra"
)

func newDoctorCmd() *cobra.Command {
	var skipLive bool
	c := &cobra.Command{
		Use:   "doctor",
		Short: "Verify engine availability and the ephemeral serve wiring end-to-end",
		Long: "doctor checks that the configured engine is installed and, unless --skip-live,\n" +
			"runs it against a throwaway Postgres schema with a minimal prompt that calls\n" +
			"upsert_company once — proving the ephemeral MCP wiring writes a row without\n" +
			"touching the real schema.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDoctor(cmd, skipLive)
		},
	}
	c.Flags().BoolVar(&skipLive, "skip-live", false, "skip the live engine round-trip (only check availability)")
	return c
}

func runDoctor(cmd *cobra.Command, skipLive bool) error {
	ctx := cmd.Context()

	// 1. Engine availability.
	runner, err := research.Get(string(cfg.Engine))
	if err != nil {
		return err
	}
	if err := runner.Available(ctx); err != nil {
		cmd.Printf("✗ engine %q not available: %v\n", cfg.Engine, err)
		return err
	}
	cmd.Printf("✓ engine %q is available\n", cfg.Engine)

	// 2. Default sender_profile presence (warn only; render fails without it, §9.12).
	_ = withRepo(ctx, func(ctx context.Context, repo *store.Repo) error {
		if _, err := repo.GetSenderProfile(ctx, ""); err != nil {
			cmd.Println("⚠ no default sender_profile set; render-email needs `sender-profile set --default`")
		} else {
			cmd.Println("✓ default sender_profile is set")
		}
		return nil
	})

	if skipLive {
		return nil
	}

	// 3. Live ephemeral round-trip against a throwaway schema in the same DB. We
	// create a uniquely-named schema, point the probe's serve at it via
	// search_path, and drop it afterwards — so the probe never touches real data.
	self, err := os.Executable()
	if err != nil {
		return err
	}
	schema := fmt.Sprintf("doctor_%d", time.Now().UnixNano())
	probeURL, err := withSearchPath(cfg.DatabaseURL, schema)
	if err != nil {
		return err
	}

	admin, err := store.Open(ctx, cfg.DatabaseURL, store.Options{AutoMigrate: false})
	if err != nil {
		return err
	}
	defer admin.Close()
	if _, err := admin.SQL.ExecContext(ctx, "CREATE SCHEMA "+quoteIdent(schema)); err != nil {
		return fmt.Errorf("create probe schema: %w", err)
	}
	defer func() {
		// Best-effort cleanup; a fresh context in case ctx was cancelled.
		dropCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.SQL.ExecContext(dropCtx, "DROP SCHEMA IF EXISTS "+quoteIdent(schema)+" CASCADE")
	}()

	prompt := `You are connected to an MCP server named "fde-knowledge-engine". Call upsert_company ` +
		`exactly once with name="fde-knowledge-engine doctor probe", prefecture="東京都", ` +
		`identity_confidence=0.95, industry_group="other". Then stop. Do NOT do web research ` +
		`and do NOT call any other tool.`

	req := research.RunRequest{
		Prompt:         prompt,
		ServerCommand:  self,
		ServerArgs:     []string{"serve", "--agent-mode"},
		ExtraServeArgs: []string{"--database-url", probeURL, "--log-level", "warn"},
	}

	cmd.Printf("… running live wiring probe with %s (throwaway schema %s)\n", cfg.Engine, schema)
	toolsSeen := map[string]bool{}
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if err := runner.Run(runCtx, req, func(ev research.ResearchEvent) {
		if ev.Kind == research.EventToolCall {
			toolsSeen[ev.Tool] = true
		}
	}); err != nil {
		return fmt.Errorf("live probe failed: %w", err)
	}
	if !toolsSeen["upsert_company"] {
		return fmt.Errorf("live probe: agent did not call upsert_company")
	}

	// 4. Verify the row actually landed in the throwaway schema.
	probe, err := store.Open(ctx, probeURL, store.Options{AutoMigrate: false})
	if err != nil {
		return err
	}
	defer probe.Close()
	var n int
	if err := probe.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM company`).Scan(&n); err != nil {
		return fmt.Errorf("verify row: %w", err)
	}
	if n < 1 {
		return fmt.Errorf("live probe: no company row was written")
	}
	cmd.Printf("✓ live wiring OK: agent connected, called upsert_company, %d row(s) written via ephemeral serve\n", n)
	return nil
}

// withSearchPath returns the DSN with the connection's search_path set to schema
// (via libpq options), so an otherwise-unqualified migrate+write lands there.
func withSearchPath(dsn, schema string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	q := u.Query()
	q.Set("options", "-csearch_path="+schema)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// quoteIdent double-quotes a SQL identifier (the schema name is generated from a
// timestamp, but quote defensively against injection regardless).
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
