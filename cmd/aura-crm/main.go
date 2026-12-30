// Command aura-crm is the team CRM: an MCP server on the tables the old CRM made
// (docs/superpowers/specs/2026-12-27-crm-go-design.md). `aura-crm check` starts nothing: it says
// whether the service would start with this environment on this database.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmserver"
	"github.com/chetto1983/aura/internal/mcpresource"
	"github.com/chetto1983/aura/internal/objectstore"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(logger)
	if len(os.Args) > 1 {
		if err := command(context.Background(), os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(context.Background(), logger); err != nil {
		logger.Error("fatal", "error", err)
		os.Exit(1)
	}
}

// checkTimeout bounds the check: an update waits for it.
const checkTimeout = time.Minute

func command(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 1 || args[0] != "check" {
		return fmt.Errorf("aura-crm takes no argument, or check; not %q", args)
	}
	cfg, err := configFromEnv()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	leaves, err := crmdb.Check(ctx, cfg.databaseURL)
	if err != nil {
		return err
	}
	return writeAnswer(out, leaves)
}

// writeAnswer is what deploy/aura-crm-cutover.sh keeps beside the copy: a line for each table that goes
// with rows somebody may have written, and a last one that says the answer is whole.
func writeAnswer(out io.Writer, leaves map[string]int64) error {
	var answer strings.Builder
	for _, table := range slices.Sorted(maps.Keys(leaves)) {
		fmt.Fprintf(&answer, "goes %s %d\n", table, leaves[table])
	}
	answer.WriteString("checked\n")
	_, err := io.WriteString(out, answer.String())
	return err
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := configFromEnv()
	if err != nil {
		return err
	}
	if !cfg.copied {
		if err := crmdb.CopiedFirst(ctx, cfg.databaseURL); err != nil {
			return err
		}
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
