package main

import (
	"context"
	"log/slog"

	"github.com/chetto1983/aura/internal/cron"
)

// seedSystemTasks seeds, at every `aura serve` start, the system sweeps the scheduler runs. Each
// seed is idempotent and fail-soft: a failure is logged and the daemon starts without that task.
// Split out of bootServe (serve.go), which had reached the 600-line ceiling.
func seedSystemTasks(ctx context.Context, chat *chatEnv, store *cron.Store) {
	// Seed the daily snippet TTL sweep (D-16) idempotently — only when no
	// skill_ttl_sweep task already exists. The 0010-widened kind CHECK admits the row.
	if err := seedSkillTTLSweep(ctx, store); err != nil {
		slog.Warn("aura serve: seed skill TTL sweep", "err", err)
	}
	// Seed the D-27 grace-window identity purge sweep (VERIF-3/HI-01) idempotently — only
	// when no identity_purge task already exists. The 0033-widened kind CHECK admits the row.
	if err := seedIdentityPurgeSweep(ctx, store); err != nil {
		slog.Warn("aura serve: seed identity purge sweep", "err", err)
	}
	// Seed the D-08 idle-suspend sandbox reap sweep (plan 37-05) idempotently — only when no
	// sandbox_reap task already exists. The 0034-widened kind CHECK admits the row; the cadence
	// tracks AURA_SANDBOX_IDLE_TTL_SEC. Safe even when the router is nil (disabled no-op reaper).
	if err := seedSandboxReapSweep(ctx, store, chat.cfg.Sandbox.IdleTTLSec); err != nil {
		slog.Warn("aura serve: seed sandbox reap sweep", "err", err)
	}
	// Seed the D-15/OQ3 share-link expiry sweep (0040's kind CHECK already admits it).
	if err := seedShareExpirySweep(ctx, store); err != nil {
		slog.Warn("aura serve: seed share expiry sweep", "err", err)
	}
	if err := seedRetentionSweep(ctx, store); err != nil {
		slog.Warn("aura serve: seed retention sweep", "err", err)
	}
	// Seed the memory embedding backfill (0091's kind CHECK admits it), and run it now: a
	// route change is a restart, and memory reads stay lexical until the pass has run.
	if err := seedMemoryEmbedBackfillSweep(ctx, store); err != nil {
		slog.Warn("aura serve: seed memory embed backfill sweep", "err", err)
	}
	if err := kickMemoryEmbedBackfill(ctx, store); err != nil {
		slog.Warn("aura serve: kick memory embed backfill", "err", err)
	}
	// Seed the MENTIONS-edge rebuild (0114's kind CHECK admits it). A MENTIONS edge is only
	// decidable against the whole corpus (the hub cap), so no single fact-write can evaluate
	// one — without this sweep, facts written after the last run stay unreachable from their
	// neighbours.
	if err := seedMemoryMentionLinkSweep(ctx, store); err != nil {
		slog.Warn("aura serve: seed memory mention link sweep", "err", err)
	}
	// Only Compose deployments that explicitly enable the observability profile seed
	// this task. The handler probes private service-DNS endpoints directly; it never
	// shells out to Docker or requires the Docker socket.
	if chat.cfg.ObservabilityCheckEnabled {
		if err := seedObservabilityCheckSweep(ctx, store); err != nil {
			slog.Warn("aura serve: seed observability scrape check", "err", err)
		}
	}
	// The nightly dump. It had no clock: the handler shipped, the dispatcher knew it, and
	// no seed ever created the row — so a live appliance ran for weeks with an empty
	// AURA_BACKUP_DIR (see seedPostgresBackup).
	if err := seedPostgresBackup(ctx, store); err != nil {
		slog.Warn("aura serve: seed postgres backup", "err", err)
	}
	// The objects' nightly copy (0142): the 2026-10-14 reinstall restored both databases and
	// none of the files.
	if err := seedObjectBackup(ctx, store); err != nil {
		slog.Warn("aura serve: seed object backup", "err", err)
	}
}
