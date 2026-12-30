package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/crm"
)

// A file that no text links is kept for pendingLife; the cleaning that takes it runs firstCleaning after the
// start, and then at every cleaningInterval.
const (
	pendingLife      = 24 * time.Hour
	firstCleaning    = time.Minute
	cleaningInterval = time.Hour
)

// startCleaning runs the cleaning of the files until ctx ends, and returns what stops it and waits for a run
// under way. An installation that keeps no files has none.
func startCleaning(ctx context.Context, logger *slog.Logger, store *crm.Store, files *crm.Files) (stop func()) {
	if files == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	var running sync.WaitGroup
	running.Go(func() {
		cleanEvery(ctx, logger, func(ctx context.Context) (int, error) {
			return store.CleanPendingFiles(ctx, files, pendingLife)
		})
	})
	return func() {
		cancel()
		running.Wait()
	}
}

func cleanEvery(ctx context.Context, logger *slog.Logger, clean func(context.Context) (int, error)) {
	next := time.NewTimer(firstCleaning)
	defer next.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-next.C:
		}
		removed, err := clean(ctx)
		if removed > 0 {
			logger.Info("removed the files that no text linked", "files", removed)
		}
		if err != nil && ctx.Err() == nil {
			logger.Warn("the cleaning of the files did not end, it runs again later", "error", err)
		}
		next.Reset(cleaningInterval)
	}
}
