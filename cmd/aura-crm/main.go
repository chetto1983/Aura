// Command aura-crm is the team CRM: an MCP server on the tables Relaticle made
// (docs/superpowers/specs/2026-12-27-crm-go-design.md).
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmserver"
	"github.com/chetto1983/aura/internal/mcpresource"
	"github.com/chetto1983/aura/internal/objectstore"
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
	pool, err := crmdb.Ready(ctx, cfg.databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	files, err := openFiles(ctx, cfg.files, logger)
	if err != nil {
		return err
	}
	store := crm.New(pool, crm.Options{BaseURL: cfg.baseURL, Timezone: cfg.timezone, Files: files})
	handler := crmserver.New(store, cfg.resource, mcpresource.NewVerifier(cfg.resource, nil).Verify)

	// From here on a stop lets the calls in progress finish; before, it ends the process at once.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer startCleaning(ctx, logger, store, files)()
	logger.Info("listening", "addr", cfg.listen, "timezone", cfg.timezone)
	return mcpresource.Serve(ctx, cfg.listen, handler, logger)
}

// openFiles is the CRM's bucket, nil where it is not configured. It is not asked anything: the CRM starts, and
// works, while the bucket is away.
func openFiles(ctx context.Context, cfg filesConfig, logger *slog.Logger) (*crm.Files, error) {
	if len(cfg.missing) > 0 {
		logger.Warn("the CRM keeps no files, some of its variables are not set", "missing", cfg.missing)
		return nil, nil
	}
	bucket, err := objectstore.NewS3(ctx, cfg.store)
	if err != nil {
		return nil, err
	}
	return crm.NewFiles(bucket, cfg.bucket, cfg.signer), nil
}
