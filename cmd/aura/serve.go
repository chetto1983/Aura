// serve subcommand for `aura serve`: the first long-lived Aura daemon (D-15). It
// hosts the scheduler tick loop on the shared composition root (bootChatEnv, the
// error-returning boot also used by `aura chat`), wires the real per-TaskKind
// handlers + the composite Notifier + the live cron store into the cron Dispatcher
// seam (the wiring 10-05 deferred to the composition root), and runs until SIGINT/
// SIGTERM. Shutdown is graceful: cancelling the root ctx stops new ticks, the
// in-flight tick finishes + joins its workers (Scheduler.Start returns), then the
// MCP closers are reverse-closed and the pool released — goleak-clean (Pitfall 6:
// the shared boot has no os.Exit, so this shutdown path always runs).
//
// The serve daemon owns the LIVE store wiring three downstream seams need:
//   - the cron.Dispatch handler map (reminder/agent_job/backup_*) — handlers import
//     internal/agent/tools, and tools imports cron, so cron cannot import handlers;
//     the map is adapted here (the composition root imports both, 10-05 deviation #1);
//   - a *tools.Registry → cron.SelfSendResolver adapter for the MCP self-send Notifier;
//   - a cron.Store → tools.taskStore adapter injected into the live `task` tool so the
//     LLM-facing scheduler verb persists against the real DB (10-05 deviation #3).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/envutil"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/onboarding"
	"github.com/chetto1983/aura/internal/readiness"
	"github.com/chetto1983/aura/internal/steer"
)

// aguiShutdownTimeout bounds the HTTP-layer drain inside drainShutdown (the
// bounded-drain body, O-06/AP-17): a cancelled web turn persisting its records and
// sending its terminal frame, and any other request in flight. The outer drainWithGrace
// (AURA_SERVE_SHUTDOWN_GRACE_SEC) bounds the whole drain; this is the inner
// http.Server.Shutdown deadline, after which shutdownHTTPServer closes what is left.
const aguiShutdownTimeout = 10 * time.Second

// reconcileTickInterval is the cadence of the crash-orphan reconciler in the daemon
// (D-01d / GATE-04 recovery): often enough to close a crash-orphaned reservation within
// a bounded window, sparse enough that the start∧¬end anti-join is negligible load. It
// is a fixed default (no new env knob this phase); the boot one-shot fires immediately
// at start, so a daemon that just came up after a crash reconciles before the first tick.
const reconcileTickInterval = 10 * time.Minute

const serveUsage = "usage: aura serve [--no-telegram | --only=cli]"

// resolveMaxToolExecWindow returns the upper bound on a single run's tool-execution
// lifetime — max(AURA_LOOP_NODE_TIMEOUT_SEC, AURA_LOOP_MAX_WALLCLOCK_SEC), defaults 0 /
// 300s (mirroring agent.defaultBudgetWallclockSec). It feeds the reconciler's
// effectiveGrace so the grace strictly exceeds the run lifetime even if an operator
// raises either knob (the WARNING-4 collision-impossibility invariant). A simple
// getenv-with-default is deliberate here — the Budget owns the fail-fast parse.
func resolveMaxToolExecWindow() time.Duration {
	nodeTimeout := time.Duration(envutil.IntDefault("AURA_LOOP_NODE_TIMEOUT_SEC", 0)) * time.Second
	wallclock := time.Duration(envutil.IntDefault("AURA_LOOP_MAX_WALLCLOCK_SEC", 300)) * time.Second
	if nodeTimeout > wallclock {
		return nodeTimeout
	}
	return wallclock
}

// runServe is the `aura serve` entry point: boot, start the tick loop, block on a
// termination signal, then shut down gracefully. A boot failure exits non-zero with a
// human-readable line (sysexits posture, the web/task CLI convention); the daemon
// itself never panics on a transient fault.
func runServe(args []string) {
	for _, a := range args {
		if a != "--no-telegram" && a != "--only=cli" {
			fmt.Fprintln(os.Stderr, serveUsage)
			os.Exit(exitUsage)
		}
	}
	override, _ := serveTelegramOverride(args)

	// signal.NotifyContext cancels signalCtx on SIGINT/SIGTERM; the scheduler's Start
	// returns on that cancel after the in-flight tick drains (graceful, D-15). The
	// signal is ONLY the stop-trigger — it must NOT directly cancel the per-turn work
	// ctx, or an in-flight turn is hard-killed mid-stream instead of persisting its
	// records and reaching its terminal frame (audit O-06 / AP-17). workCtx is therefore
	// a SEPARATE, background-derived ctx that parents the channel handler turns; a web
	// turn runs on its request's context, which the agui server's BeginShutdown cancels
	// while its stream waits for it. On the signal the daemon stops accepting NEW work,
	// drains the in-flight turns under a bounded grace, THEN workCancel fires as the
	// final backstop.
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The web console's restart (POST /api/admin/restart) ends the daemon exactly as a
	// SIGTERM does, by cancelling this child of signalCtx; the process then exits cleanly
	// and the container's restart policy brings it back.
	lifecycleCtx, requestShutdown := context.WithCancel(signalCtx)
	defer requestShutdown()
	workCtx, workCancel := context.WithCancel(context.Background())
	defer workCancel()

	env, err := bootServe(workCtx, override, requestShutdown)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aura serve:", err)
		os.Exit(exitInfra)
	}
	defer env.close()
	ctx := workCtx

	v, _, _ := buildInfo()
	serveObs, err := startServeObservability(ctx, env.cfg, v, env.pool, net.Listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aura serve observability:", err)
		os.Exit(exitInfra)
	}
	defer serveObs.shutdownRuntime()

	// Bind before starting any serving goroutine. A collision is a synchronous boot
	// failure; the joined lifecycle below owns every later Serve return.
	listener, err := bindServeListener(env.httpSrv.Addr, net.Listen)
	if err != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = serveObs.abort(shutCtx)
		cancel()
		fmt.Fprintln(os.Stderr, "aura serve:", err)
		os.Exit(exitInfra)
	}
	env.readiness.MarkListenerBound()
	slog.Info("aura serve: agui http server listening", "addr", env.cfg.AGUIBind)
	slog.Info("aura serve: private metrics server listening", "addr", serveObs.address())
	// ORDER MATTERS. StartReconnect resolves each deferred server's owner from the grant
	// store and SKIPS a server nobody holds a grant for, so the self-issued grants have to
	// be in Postgres before it runs — a grant that lands afterwards is a mount that only
	// arrives on the next restart. EnsureNow is therefore synchronous here, after the
	// listener bound (the sidecars validate the bearer against this process's JWKS, so
	// the port must be accepting) and before the reconnect goroutine starts. It is
	// fail-soft: an unreachable authorization server must not take the daemon down.
	if err := env.firstPartyGrants.EnsureNow(ctx); err != nil {
		slog.Warn("aura serve: could not self-issue the first-party MCP grants", "err", err)
	}
	env.firstPartyGrants.Start(ctx)
	env.hostUpdates.Start(ctx)
	if env.liveMCP != nil {
		env.liveMCP.StartReconnect(ctx, env.cfg, env.pool)
	}
	// Detached video jobs rejoin their watcher before the channels start and before the HTTP
	// listener serves: Resume must precede any tool call that tracks the same owner's jobs.
	env.mediaRecovery.SweepNow(ctx)
	env.mediaRecovery.Start(ctx)

	// The channels Registry (Telegram) + the setup wizard server (:9081) mount as
	// fail-soft siblings of the AG-UI gateway: a failed channel or a taken setup
	// port is logged, never aborts the daemon (T-13-09-DaemonAbort).
	startChannelSubsystems(ctx, env.channels, env.setupSrv)

	// Periodic sidecar sweep (M-06 part 2): launched on the work ctx (NOT signal-
	// derived) so a SIGTERM does not kill an in-flight filesystem walk mid-sweep; the
	// drain joins it. A disabled interval launches no goroutine. Stopped in drainShutdown.
	env.sweeper.Start(ctx)
	env.approvalExpirySweeper.SweepNow(ctx)
	env.approvalExpirySweeper.Start(ctx)
	env.messageDraftRecovery.SweepNow(ctx)
	env.messageDraftRecovery.Start(ctx)
	env.steerQueueSweeper.SweepNow(ctx)
	env.steerQueueSweeper.Start(ctx)
	env.assetProcessingWorker.Start(ctx)
	env.delegationWorker.Start(ctx)
	// Crash-orphan reconciler (D-01d): launched on the work ctx like the sweeper so a
	// SIGTERM does not abort an in-flight anti-join mid-sweep; the drain joins it. A boot
	// one-shot fires immediately, then it ticks; a disabled/nil store launches no goroutine.
	env.reconciler.Start(ctx)
	env.deleteReconciler.Start(ctx)
	// Background-shell TTL reaper (MUSR-04): bounds runaway background jobs on the same
	// work ctx as the sweeper; the drain's BackgroundShells.Shutdown joins it. A disabled
	// TTL / nil registry launches no goroutine.
	env.toolHandles.BackgroundShells.StartReaper(ctx)

	slog.Info("aura serve: scheduler daemon started", "tick", "running")
	// Start blocks until lifecycleCtx is cancelled (SIGINT/SIGTERM or the in-app restart)
	// or it returns an error; on a clean shutdown it returns nil after the in-flight tick
	// joins its workers. workCtx is STILL LIVE here, so an in-flight turn keeps running
	// while the bounded drain below gives it a grace window to finalize (O-06/AP-17).
	lifecycleErr := runServeComponentsWithMetrics(lifecycleCtx, env.readiness, listener, env.httpSrv, env.scheduler, serveObs.metrics, func() {
		metricsCtx, metricsCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := serveObs.stopMetrics(metricsCtx); err != nil {
			slog.Warn("aura serve: private metrics shutdown", "err", err)
		}
		metricsCancel()
		shutdownBackgroundWork(env)

		// Bounded in-flight turn drain (O-06/AP-17): the signal stopped NEW work, but a
		// turn already mid-stream must persist its records and reach its terminal frame
		// rather than being hard-killed: env.close() closes the pool once runServe
		// returns. drainShutdown stops the poller + HTTP listener (no new turns), cancels
		// the web turns, and joins every in-flight turn under the grace window; only AFTER
		// the grace does workCancel fire as the final backstop. drainWithGrace never blocks
		// past the grace on an overrunning turn — the backstop unwedges it. workCtx
		// parents the channel turns, so it stays valid for the whole drain (it is NOT
		// signal-derived).
		grace := time.Duration(env.cfg.ServeShutdownGraceSec) * time.Second
		res := drainWithGrace(func() { drainShutdown(workCtx, env) }, grace)
		if res == drainResultTimedOut {
			slog.Warn("aura serve: in-flight turn drain exceeded grace, forcing shutdown", "grace", grace)
		}
		// Final backstop: cancel the work ctx so any straggler past the grace unwinds, and
		// env.close() (deferred at the top) releases the pool the channels held.
		workCancel()
	})

	if lifecycleErr != nil {
		serveObs.shutdownRuntime()
		fmt.Fprintln(os.Stderr, "aura serve:", lifecycleErr)
		os.Exit(exitInfra)
	}
	slog.Info("aura serve: graceful shutdown complete")
}

// bootServe builds the daemon over the shared composition root (D-15). It reuses
// bootChatEnv (pool + MCP mounts + registry + Runner) and adds the cron Store + the
// Dispatcher wired with the live handlers, Notifier, and quiet-hours predicate. A boot
// failure returns the error so runServe can exit cleanly without a leaked pool/MCP.
// requestShutdown ends the daemon as SIGTERM does; the web console's restart calls it.
func bootServe(ctx context.Context, channelOverride func(name string) (enabled, ok bool), requestShutdown func()) (*serveEnv, error) {
	chat, err := bootServeChatEnv(ctx)
	if err != nil {
		return nil, err
	}
	// Web and Telegram turns are billed to the identity that owns them, never to the services
	// key; `aura chat` keeps the process-wide client because it never comes through here.
	chat.run.SetIdentityLLM(identityLLMResolver(chat))
	// D-03/D-05: the sandbox-image boot preflight runs immediately after the chat composition
	// root exists (chat.sandboxRouter is set there) and before any HTTP listener opens — a
	// preflight failure must chat.close() and return the error, the same failure shape "build
	// auth deps" already uses below. `aura chat` boots through bootChatEnv, a different entry
	// point that never calls this, so the refusal is serve-scoped by construction.
	if err := sandboxImagePreflight(ctx, chat); err != nil {
		chat.close()
		return nil, err
	}
	if err := objectStoreReplicationPreflight(ctx, chat.cfg); err != nil {
		chat.close()
		return nil, err
	}
	if err := embedArtifactPreflight(ctx, chat.cfg); err != nil {
		chat.close()
		return nil, err
	}
	sweepLegacyBrowserHomes(ctx, chat)
	sweepSignInBrowsers(ctx, chat)
	startBrowserBoxes(ctx, chat)
	logMultiUserAvailability(chat.cfg)
	memoryProvisioner := buildArcadeMemoryProvisioner(chat.cfg)
	if err := reconcileArcadeMemoryTenants(ctx, chat.identity, memoryProvisioner); err != nil {
		chat.close()
		return nil, err
	}
	readinessState := readiness.NewSnapshot(readiness.Config{
		MigrationCompatible: true,
		SchedulerEnabled:    true,
	})

	// VERIF-7 / D-18: wire the background-shell poll/kill admin-capability seam to the live
	// identity store now that it exists. buildBaseRegistryWithHandles retained the ShellPoll/
	// ShellKill pointers with a nil .Caps (owner-only fail-closed on the pool-free manifest
	// paths); at serve boot chat.identity (*identity.Store) is available, so setting .Caps
	// makes the admin cross-session recovery exemption reachable (adminShellCapability =
	// governance.write, which the seeded local admin holds via 0026) while a foreign non-admin
	// poll/kill stays denied. chat.identity satisfies the tools capabilityChecker seam via
	// HasCapability; the nil-pointer guard keeps a store-less path owner-only.
	if chat.toolHandles.ShellPoll != nil {
		chat.toolHandles.ShellPoll.Caps = chat.identity
	}
	if chat.toolHandles.ShellKill != nil {
		chat.toolHandles.ShellKill.Caps = chat.identity
	}

	store := cron.New(chat.pool)
	objectStore, err := buildObjectStore(ctx, chat.cfg)
	if err != nil {
		chat.close()
		return nil, fmt.Errorf("build object store: %w", err)
	}
	chat.assets = buildAssetService(chat.cfg, chat.pool, objectStore, liveImageReader(chat))
	ownerExports := agui.NewObjectStoreExportDestination(objectStore, chat.cfg.ObjectStoreBucket)
	// Wire send_file's ingest seam to the live asset service now that chat.assets exists
	// (VERIF-7 post-construction, mirroring the .Caps set above): an authenticated
	// channel-driven delivery ingests into an owned Garage asset (WEBART-01). The nil guard
	// keeps the static/manifest/CLI paths path-only (D-02).
	if chat.toolHandles.SendFile != nil {
		chat.toolHandles.SendFile.Assets = sendFileAssetAdapter{svc: chat.assets}
	}
	media := newMediaDeps(chat)
	wireMediaTools(chat, media)
	backgroundCompletions := newServeCompletionDispatcher(ctx, chat)
	mediaWatcher := newMediaWatcher(ctx, media, backgroundCompletions.NotifyMedia)
	wireVideoTool(chat, media, mediaWatcher)
	// share_service_wiring.go: wires WEBSHARE-02/03 into HTTP, the D-15 delete cascade, and
	// the share_expiry_sweep cron handler below — all three were previously unwired.
	shareSvc, shareAPI := buildShareService(chat, objectStore)
	chat.shareSvc = shareSvc
	chat.run.SetShareRevoker(shareSvc)
	// Build the channels Registry FIRST (Phase 20 boot reorder): buildDispatch wires
	// the late-bound *channels.Registry pointer as the cron.ChannelDeliverer, so the
	// Registry must exist before dispatch is assembled. bootChannelsAndSetup needs only
	// chat + override (both available here) — the per-channel Deliverer capability is
	// resolved at delivery, not at build, so the late-bound pointer is sufficient.
	reg, telegramSwap, setupSrv := bootChannelsAndSetup(ctx, chat, channelOverride)
	// Bind the channels Registry onto the elicitation consent surface now that it
	// exists (plan 45.1-07). The MCP mounts in buildRegistryWithMCP already hold
	// this holder; elicitation arrives during a live turn, long after this point.
	if chat.elicitation != nil {
		chat.elicitation.Set(reg)
	}
	bindPIMWatch(chat)
	dispatch := buildDispatch(chat, store, reg, ownerExports)
	scheduler := cron.NewScheduler(chat.pool, store, cron.SchedulerConfig{
		Dispatch:  dispatch,
		Readiness: readinessState,
		// Consult each kind's ReschedulesOnRecovery at boot catch-up (M-g): a handler
		// that does not reschedule on recovery (the periodic sweeps — skill_ttl_sweep,
		// retention, purge) is never auto-re-fired for a missed window — only its
		// cadence resumes. Reminder/agent_job/backup DO re-fire once (fix-plan 1.2).
		ReschedulesOnRecovery: dispatch.ReschedulesOnRecovery,
	})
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
	logEmbeddingSpace(slog.Default(), "memory", chat.memoryEmbedder, spaceBootTimeout)
	logEmbeddingSpace(slog.Default(), "documents", chat.documentEmbedder, spaceBootTimeout)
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
	// The AG-UI gateway (Slice 8b) construction + its independent SetX wiring lives in
	// wireAGUIServer (serve_agui.go, refactor-on-touch split when the SSE-heartbeat knob
	// landed a new ServerConfig field — CLAUDE.md 600-LOC ceiling). The auth-dependent
	// wiring (onboarding/bootstrap/password-reset) stays below, once auth/authulaProvider
	// exist.
	aguiServer, runRegistry := wireAGUIServer(ctx, chat, store, scheduler, readinessState, ownerExports, shareAPI, objectStore)
	wireMediaCatalog(aguiServer, media)
	wireStudio(aguiServer, chat, media, mediaWatcher)
	// A token saved from Settings or the setup wizard swaps the running Telegram channel
	// in place, and inside the container the web console can restart the daemon.
	aguiServer.SetTelegramActivator(telegramSwap.Activate, telegramSwap.Runs)
	wireRestartTrigger(aguiServer, requestShutdown)
	// Mint whatever keys the deployment is missing: an admin bootstrapped before the management
	// key existed, a route switched while the daemon was down. Off the boot path, because the
	// provider is a network call and a failure only leaves the Credit panel's no-key state.
	go func() {
		if res, err := aguiServer.EnsureOpenRouterKeys(ctx); err != nil {
			slog.Warn("openrouter reconcile at boot", "err", err, "identities_minted", len(res.IdentitiesMinted))
		}
	}()
	// The embedded operator SPA (internal/webui) mounts additively at "/" on the
	// SAME loopback server: newServeHandler is a parent mux that keeps the AG-UI
	// routes authoritative and falls everything else through to the static shell
	// (FND-02). A webui embed failure is fatal at boot — a committed dist makes it
	// unreachable, but a half-wired host must not start.
	//
	// WEB-03: the parent mux is wrapped in the Authula web-auth boundary. buildAuthDeps
	// constructs the Authula provider and wires its session validator into RequireAuth.
	// GuardWebBind below keeps non-loopback binds behind Authula auth or an explicit
	// trust-proxy deployment.
	auth, authulaProvider, err := buildAuthDeps(ctx, chat)
	if err != nil {
		chat.close()
		return nil, fmt.Errorf("build auth deps: %w", err)
	}
	onboardingAuthulaProvider := authulaProvider
	if onboardingAuthulaProvider == nil && authulaProvisioningConfigured(chat.cfg) {
		var authulaErr error
		onboardingAuthulaProvider, _, authulaErr = buildAuthulaProvider(ctx, chat, auth.LocalIdentityID)
		if authulaErr != nil {
			slog.Warn("aura serve: onboarding provisioning authula unavailable", "err", authulaErr)
		}
	}
	// The de-provisioning saga is built before this provider exists (the cron dispatch, then
	// the AG-UI server, then buildAuthDeps), so its two Authula legs arrive here — on the one
	// memoized instance the cockpit's removal route and the grace-window sweep share. Without
	// them a removed identity outlived its Authula account: measured on the live stack
	// 2026-09-12, six such accounts, while every other plane had been torn down.
	if onboardingAuthulaProvider != nil {
		if core := onboardingAuthulaProvider.CoreServices(); core != nil {
			teardown := authulaTeardownAdapter{core: core}
			buildDeprovisioner(chat).SetAuthulaTeardown(teardown, teardown)
		}
	}
	// Wire the Phase-28 onboarding wizard + provisioning saga (ONBD-01/02). Built
	// best-effort over the daemon's existing seams (the identity Store for the capability
	// picker + the aura-leg write, the Authula provider's CoreServices for Leg B, the
	// recovery adapter, the Telegram Store for Leg C mint/status/compensation, and the
	// memory-backed profile store the Amendment #95 seed form writes through). A missing
	// provisioning piece, including bot username, fails before writes and MUST NOT abort boot.
	// The mounts live in serve_webui.go: RequireCapability(identity.create) on start +
	// provision ONLY; status, the seed-form submit (POST /api/onboarding/profile) and
	// telegram-status are self-scoped and carry RequireAuth alone.
	aguiServer.SetOnboardingService(buildOnboardingService(ctx, chat, onboardingAuthulaProvider, memoryProvisioner))
	aguiServer.SetOnboardingStatusSource(newOnboardingStatusAdapter(chat))
	aguiServer.SetProfileEditor(onboarding.NewProfileStore(chat.pool))
	aguiServer.SetScheduledMessageCanceller(messagedrafts.NewStore(chat.pool))
	aguiServer.SetApprovalPauseExpirer(chat.run)
	aguiServer.SetHostUpdate(chat.cfg.UpdateStateDir)
	// Aura's own MCP sidecars are OAuth resource servers isolated by token subject
	// (Amendment #147), and nothing but a browser could mint them a token — so they never
	// mounted. The keeper self-issues that grant for the identities that own one, and
	// creating an identity now provisions BOTH its ArcadeDB tenant and its sidecar grants.
	firstPartyGrants := buildFirstPartyGrantKeeper(chat.cfg, chat.pool, chat.identity, authulaProvider)
	if chat.liveMCP != nil {
		chat.liveMCP.SetGrantKeeper(firstPartyGrants)
	}
	// The first operator gets the SAME resource legs the provisioning saga gives every
	// later identity, over the SAME adapters (serve_bootstrap_resources.go). Until
	// 2026-08-31 it got memory and its sidecar grants and nothing else, so it owned no
	// Garage bucket — and with no bucket the ingest sidecar never runs, never applies
	// services/ingest's DDL, and the document library cannot work on a fresh install.
	// The remount closes the other half: boot resolves each deferred OAuth server's owner
	// from the grant store, and on a fresh install there is no human identity yet, so the
	// sidecars Aura ships stay unmounted until a restart. This identity is the first one
	// there is, so it is also the first moment that pass can succeed.
	bootstrapObjProv, bootstrapFSProv, _ := buildProvisioningPorts(chat)
	wireBootstrapService(aguiServer, chat.pool, authulaProvider, memoryProvisioner, firstPartyGrants, bootstrapResources{
		objectStore: bootstrapObjProv,
		filesystem:  bootstrapFSProv,
		sandbox:     newSandboxStarter(chat.sandboxRouter),
		remountMCP: func(remountCtx context.Context) {
			if chat.liveMCP != nil {
				chat.liveMCP.StartReconnect(remountCtx, chat.cfg, chat.pool)
			}
		},
	})
	// Without the secret there is no idempotency key either, and the PIM routes that carry a
	// mailbox password answer 503 instead of fingerprinting it with a plain hash.
	var resetTokenPepper, idempotencySecretKey []byte
	if authulaProvider != nil {
		resetTokenPepper, err = agui.DeriveResetTokenPepper(chat.cfg.AuthulaSecret)
		if err == nil {
			idempotencySecretKey, err = agui.DeriveIdempotencySecretKey(chat.cfg.AuthulaSecret)
		}
		if err != nil {
			closeAuthulaProviders(authulaProvider, onboardingAuthulaProvider)
			chat.close()
			return nil, fmt.Errorf("derive keys from the Authula secret: %w", err)
		}
	}
	wirePasswordResetService(aguiServer, chat.pool, reg, authulaProvider, resetTokenPepper)
	wireAccountSecurity(aguiServer, auth, authulaProvider, chat.pool)
	aguiServer.SetIdempotencySecretKey(idempotencySecretKey)
	serveHandler, err := newServeHandler(aguiServer.Mux(), auth, authulaProvider, chat.cfg.AppsDir)
	if err != nil {
		closeAuthulaProviders(authulaProvider, onboardingAuthulaProvider)
		chat.close()
		return nil, fmt.Errorf("build serve handler: %w", err)
	}
	// WEB-02 fail-fast: refuse to start a non-loopback bind that has no web-auth
	// credential. The returned error flows to runServe, which prints "aura serve: <err>"
	// and exits exitInfra (no second exit path). Loopback boots unchanged.
	if err := config.GuardWebBind(chat.cfg.AGUIBind, auth.SecretConfigured, chat.cfg.WebTrustProxy); err != nil {
		closeAuthulaProviders(authulaProvider, onboardingAuthulaProvider)
		chat.close()
		return nil, err
	}
	httpSrv := newServeHTTPServer(chat.cfg.AGUIBind, serveHandler, aguiServer.BeginShutdown)

	// Periodic sidecar sweep (M-06 part 2): the boot ScanOrphans is one-shot, so a
	// long-running daemon would let aged/orphaned sidecars accumulate between reboots.
	// This worker re-runs the SAME boot sweep (orphan dirs + tmp TTL + audit size WARN)
	// on AURA_RUN_DIR_SWEEP_INTERVAL_SEC; <=0 disables it (the boot sweep still runs).
	sweeper := conversations.NewRunDirSweeper(chat.pool, conversations.ScanParams{
		RunDir:             chat.cfg.RunDir,
		WarnThresholdBytes: int64(chat.cfg.RunDirWarnThresholdBytes),
	}, time.Duration(chat.cfg.RunDirSweepIntervalSec)*time.Second)
	approvalExpirySweeper := newApprovalExpirySweeper(
		chat.run,
		chat.identity,
		time.Duration(chat.cfg.AskUser.PauseTTLSec)*time.Second,
	)
	// steerQueueSweeper reuses chat.conv, the SAME *conversations.Store the runner's
	// own resume committer writes turns through — no second conversation-write path
	// (steer.Sweeper's own doc). chat.pool nil (no Postgres configured) degrades to a
	// steer.Sweeper whose ExpireDue is a guarded no-op, matching newRuntimeDelegationWorker.
	steerQueueSweeper := newSteerQueueSweeper(
		steer.NewSweeper(chat.pool, chat.conv),
		time.Duration(chat.cfg.SteerQueueTTLSec)*time.Second,
		time.Duration(chat.cfg.DelegationResultTTLSec)*time.Second,
	)
	assetProcessingWorker := newRuntimeAssetProcessingWorker(
		chat.cfg, chat.pool, chat.assets, chat.cfg.AssetProcessingConcurrent,
	)
	// The delegation claim loop's delivery concern (plan 51-10, SWARM-03/09)
	// carries three legs: the SC#1 conversation record, the SAME steer inbox
	// instance the AG-UI steer route and the Telegram dispatch already push
	// operator steers into (chat.steer, D-04/D-05 — a worker report and an
	// operator steer land in one queue), and the absent-operator channel nudge
	// through reg (*channels.Registry, already built above). A nil chat.steer
	// or nil chat.pool degrades every leg to a no-op rather than dereferencing —
	// see newDelegationDelivery.
	delegationDelivery := newDelegationDelivery(chat, store, reg)
	// A runtime wake, like a coordinator's continuation, then runs as a detached run an open
	// cockpit discovers and attaches to.
	if runRegistry != nil && chat.steer != nil {
		delegationDelivery.PendingResults = steerNudgeAdapter{store: chat.steer}
		delegationDelivery.Resume = aguiServer.ResumePendingSteer
		backgroundCompletions.hostWakes(aguiServer)
	}
	delegationWorker := newRuntimeDelegationWorker(chat, delegationDelivery, runRegistry)

	// Crash-orphan reconciler (D-01d): closes a start∧¬end reservation left by a crash
	// between reserve and Execute by APPENDING a terminal indeterminate `end` fact — it
	// NEVER re-invokes a mutating orphan (the side effect may already have fired). It runs
	// over the SAME ledger store the gateway reserves through, with the resolved
	// maxToolExecWindow so effectiveGrace strictly exceeds any single run's tool-execution
	// lifetime (the WARNING-4 collision-impossibility invariant). Under dev/local_trusted
	// no reservations are written, so it is a harmless no-op; it stays lifecycle-clean
	// either way (Start at boot, Stop in drainShutdown).
	reconciler := gateway.NewReconciler(chat.toolInvocations, reconcileTickInterval, resolveMaxToolExecWindow())

	// The channels Registry + the setup-wizard server (:9081) were built above (the
	// Phase 20 boot reorder) so the Registry could be wired into buildDispatch as the
	// cron.ChannelDeliverer; runServe StartAll/StopAll them (Phase 13, UX-02/03).
	return &serveEnv{
		chatEnv:                   chat,
		store:                     store,
		scheduler:                 scheduler,
		httpSrv:                   httpSrv,
		beginWebShutdown:          aguiServer.BeginShutdown,
		readiness:                 readinessState,
		backgroundCompletions:     backgroundCompletions,
		mediaWatcher:              mediaWatcher,
		mediaRecovery:             newMediaJobRecovery(mediaWatcher, chat.identity),
		channels:                  reg,
		setupSrv:                  setupSrv,
		sweeper:                   sweeper,
		approvalExpirySweeper:     approvalExpirySweeper,
		messageDraftRecovery:      newMessageDraftRecoverySweeper(messagedrafts.NewStore(chat.pool), chat.identity),
		steerQueueSweeper:         steerQueueSweeper,
		assetProcessingWorker:     assetProcessingWorker,
		delegationWorker:          delegationWorker,
		reconciler:                reconciler,
		authulaProvider:           authulaProvider,
		onboardingAuthulaProvider: onboardingAuthulaProvider,
		firstPartyGrants:          firstPartyGrants,
		hostUpdates:               buildHostUpdateWriter(chat.cfg.UpdateStateDir, chat.pool, chat.identity),
		runRegistry:               runRegistry,
	}, nil
}
