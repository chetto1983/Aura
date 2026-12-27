// Command aura-crm is the team CRM: an MCP server on the tables Relaticle made
// (docs/superpowers/specs/2026-12-27-crm-go-design.md).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmserver"
	"github.com/chetto1983/aura/internal/mcpresource"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(logger)
	if err := run(context.Background(), logger); err != nil {
		logger.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := configFromEnv()
	if err != nil {
		return err
	}
	if err := crmdb.Migrate(ctx, cfg.databaseURL); err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, cfg.databaseURL)
	if err != nil {
		return fmt.Errorf("open the CRM database: %w", err)
	}
	defer pool.Close()
	if err := crmdb.CheckColumns(ctx, pool); err != nil {
		return err
	}
	store := crm.New(pool, crm.Options{BaseURL: cfg.baseURL, Timezone: cfg.timezone})
	handler := crmserver.New(store, cfg.resource, mcpresource.NewVerifier(cfg.resource, nil).Verify)

	// From here on a stop lets the calls in progress finish; before, it ends the process at once.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger.Info("listening", "addr", cfg.listen, "timezone", cfg.timezone)
	return mcpresource.Serve(ctx, cfg.listen, handler, logger)
}
