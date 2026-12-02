// serve_dispatch.go assembles the cron Dispatcher from the live serve runtime (D-15/
// 10-05): the real per-TaskKind handlers adapted onto the cron-local Handler seam, the
// composite Notifier, the quiet-hours predicate, and the late-bound *channels.Registry as
// the cron.ChannelDeliverer. It is split from serve.go (the boot/lifecycle) to keep each
// file focused and under the 600-LOC ceiling; the handlerAdapter bridge breaks the
// tools→cron→handlers import cycle at the composition root that imports both.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/moby/moby/client"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/channels"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/obs"
	"github.com/chetto1983/aura/internal/onboarding"
	"github.com/chetto1983/aura/internal/plugins"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
	"github.com/chetto1983/aura/internal/scoring"
	"github.com/chetto1983/aura/internal/skills"
	"github.com/chetto1983/aura/internal/steer"
)

// nanoCPUsPerCPU converts a whole-CPU count (cfg.Sandbox.CPULimit) to moby's NanoCPUs cgroup
// unit (1 CPU = 1e9 nano-CPUs, D-14).
const nanoCPUsPerCPU = 1_000_000_000

// var _ asserts at the composition root that *channels.Registry satisfies the
// cron-local ChannelDeliverer seam (via its 20-01 DeliverToIdentity method) — the
// assertion lives in cmd/aura, NOT in cron (cron must not import channels).
var _ cron.ChannelDeliverer = (*channels.Registry)(nil)

// *channels.Registry ALSO satisfies the cron-local ApprovalChannel seam (via DeliverApproval,
// Amendment #92 revised): the approval-reminder sweep pushes the actionable on-channel HITL
// prompt through it. Assertion lives here, not in cron (cron must not import channels).
var _ cron.ApprovalChannel = (*channels.Registry)(nil)

// buildDispatch assembles the cron Dispatcher from the live runtime (D-15/10-05): the
// real per-TaskKind handlers adapted onto the cron-local Handler seam, the composite
// Notifier over the mounted MCP self-send registry, the scheduler's quiet-hours
// predicate, and the late-bound *channels.Registry wired as the cron.ChannelDeliverer
// so a scheduled notification can prefer the origin channel (Phase 20 R4/R7). The
// agent_job handler runs the parent registry minus swarm_spawn (childRegistry, owned
// by the handlers package) over the live LLM client.
func buildDispatch(chat *chatEnv, store *cron.Store, reg *channels.Registry, sweepers ...handlers.Sweeper) *cron.Dispatch {
	agentDeps := newCronAgentDeps(chat, store)
	var observabilityChecker handlers.ObservabilityChecker
	if chat.cfg.ObservabilityCheckEnabled {
		observabilityChecker = obs.NewSidecarChecker(
			&http.Client{Timeout: 5 * time.Second},
			"http://tempo:3200",
			"http://prometheus:9090",
			"http://grafana:3000",
		)
	}
	watch := chat.pimWatch()
	real := map[cron.TaskKind]handlers.Handler{
		cron.KindPIMWatch:  handlers.PIMWatchHandler{Watcher: watch.watcher, Locale: watch.locale},
		cron.KindPIMDigest: handlers.PIMDigestHandler{Digester: watch.digester, Locale: watch.locale},
		cron.KindReminder:  handlers.ReminderHandler{},
		cron.KindAgentJob:  handlers.AgentJobHandler{Deps: agentDeps},
		// A reviewed message is sent once at its time through the trusted tool it was reviewed
		// against, under the same gateway and zone as a scheduled job (spec 2026-11-05 Part 2).
		cron.KindMessage: handlers.MessageHandler{
			Drafts: messagedrafts.NewStore(chat.pool), Tools: agentDeps.Registry, Gateway: agentDeps.Gateway,
			RunDir: agentDeps.RunDir, PreviewCap: agentDeps.PreviewCap,
			Timezones: agentDeps.Timezones, Location: agentDeps.Location,
		},
		cron.KindBackupPostgres: handlers.BackupHandler{Variant: handlers.BackupPostgres},
		cron.KindBackupObjects:  handlers.NewObjectBackupHandler(buildObjectBackup(chat)),
		cron.KindSkillTTLSweep: handlers.SkillTTLSweepHandler{
			Sweeper: &snippetSweeperAdapter{
				w:             newSkillWriter(chat.cfg, chat.pool),
				identitiesDir: chat.cfg.SkillsIdentityDir,
			},
			TTL: time.Duration(chat.cfg.SkillSnippetTTLDays) * 24 * time.Hour,
		},
		// The D-27 grace-window purge sweep (VERIF-3/HI-01): the live *agui.Deprovisioner
		// satisfies handlers.IdentityPurger via PurgeExpired. A nil-pool build yields a
		// no-op Purger, so this registration is always safe.
		cron.KindIdentityPurge: handlers.NewIdentityPurgeHandler(buildDeprovisioner(chat)),
		// The D-08 idle-suspend reaper (plan 37-05): the live *usersandbox.SandboxRouter
		// satisfies handlers.SandboxReaper via SuspendIdle. chat.sandboxRouter is always non-nil
		// (buildSandboxRouter never returns nil), and SuspendIdle no-ops on a backend-less router,
		// so this registration is always safe — no typed-nil dance needed.
		cron.KindSandboxReap: handlers.NewSandboxReapHandler(chat.sandboxRouter),
		// The D-15/OQ3 share-link expiry GC sweep (37F-18 wiring): chat.shareSvc
		// (share_service_wiring.go) satisfies handlers.ShareExpirer via ExpireDue directly, no
		// adapter — always non-nil once serve boots, so this registration is always safe.
		cron.KindShareExpirySweep: handlers.NewShareExpiryHandler(chat.shareSvc),
		// The caller's sweepers (the owner-export archives), the asset delete sweep, the
		// watch's verdicts past their retention, the Telegram onboarding tokens a setup
		// abandoned before consuming and the idempotency replay payloads past their retention.
		cron.KindRetentionSweep: handlers.NewRetentionHandler(newRuntimeRetentionEngine(chat.cfg, chat.pool),
			append(sweepers, buildAssetDeleteSweep(chat), watch.sweep, buildTelegramTokenSweep(chat), buildReplayBodySweep(chat))...),
		// The scheduled caller for the vectors (serve_memory_backfill.go): it visits every
		// identity's memory database and embeds the facts that have none. buildMemoryEmbedBackfill
		// returns a bare nil when ArcadeDB or the embedding sidecar is unconfigured, which
		// registers the disabled no-op sweep rather than a failing one.
		cron.KindMemoryEmbedBackfill: handlers.NewMemoryEmbedBackfillHandler(buildMemoryEmbedBackfill(chat)),
		// The scheduled caller for MENTIONS edges (serve_memory_backfill.go): it visits every
		// identity's memory database and rebuilds that identity's edges. Unlike the embed
		// sweep, linking needs no embedding sidecar — buildMemoryMentionLink returns a bare nil
		// only when ArcadeDB itself or the tenant secret is unconfigured.
		cron.KindMemoryMentionLink:  handlers.NewMemoryMentionLinkHandler(buildMemoryMentionLink(chat)),
		cron.KindObservabilityCheck: handlers.NewObservabilityCheckHandler(observabilityChecker),
	}
	hmap := make(map[cron.TaskKind]cron.Handler, len(real))
	for kind, h := range real {
		hmap[kind] = handlerAdapter{inner: h}
	}

	notifier := newSchedulerNotifier(chat.cfg, chat.reg, chat.pool)
	quietScheduler := cron.NewScheduler(chat.pool, store, cron.SchedulerConfig{})
	return cron.NewDispatch(hmap, cron.DispatchDeps{
		Store:          store,
		Notifier:       notifier,
		AlertThreshold: scoring.Risky,
		// DuringQuietHours is a pure Now-based predicate over AURA_SCHEDULER_QUIET_HOURS
		// (D-23); it holds no tick state, so the live scheduler's method is the predicate.
		QuietHours:    quietScheduler.DuringQuietHours,
		QuietHoursEnd: quietScheduler.QuietHoursEnd,
		// The registry satisfies both exact-conversation and explicit Telegram delivery.
		ChannelDeliverer: reg,
		// On-channel HITL re-surface of a pending_approval task (Amendment #92 revised): the
		// sweep ensures a real scheduled_task_approval pause on the task's origin conversation
		// (reused from the model relay, else minted host-side via the Runner) and pushes the
		// actionable prompt to the origin channel. chat.pause + chat.run are always non-nil once
		// serve boots (assembleChatEnv), so the sweep is live here (kill-switch is the cadence env).
		ApprovalPauseEnsurer: approvalPauseEnsurer{pauses: chat.pause, minter: chat.run},
		ApprovalChannel:      reg,
		// A one-shot whose time passed unapproved is cancelled and reported, its pause closed
		// in the conversation it was asked in (spec 2026-11-05 Part 3).
		LapsedPauseCloser: lapsedPauseCloser{runner: chat.run},
		LapsedMessages:    lapsedMessages{drafts: messagedrafts.NewStore(chat.pool), tasks: store},
		LapsedOrigin:      chat.conv,
		// Write the outcome back where it was asked for. The push above finds an operator
		// who is elsewhere; this answers the one who is still looking at the conversation
		// they scheduled from. Both are wanted — measured 2026-08-26, a reminder scheduled
		// in the cockpit was delivered to Telegram while the cockpit conversation ended at
		// "scheduled ✅" and never learned the outcome.
		ConversationRecorder: conversationRecorder{store: chat.conv},
		// A task outlives the conversation it was scheduled from: when the operator deletes
		// that one, the task opens its own and answers there (measured 2026-10-14).
		TaskConversations: conversationRecorder{store: chat.conv, runner: chat.run},
		// The record is read on the next turn; the steer copy reaches the turn already
		// running there (measured 2026-11-28: a run_now job's turn polled and never saw it).
		Steer: schedulerSteerOrNil(chat.steer, chat.run),
	})
}

// schedulerSteer adapts the steer queue onto cron.ReportSteerer, binding the scheduler source
// so cron imports no steer package, and pushes only while the owner's turn runs in the
// conversation: a row left for a later turn would reach it a second time beside the record
// already in its history, or start an unrequested follow-on turn.
type schedulerSteer struct {
	pusher interface {
		Push(conv, source, text string) error
	}
	live interface {
		TurnLive(identityID, convID string) bool
	}
}

func (s schedulerSteer) SteerReport(identityID, conversationID, text string) error {
	if !s.live.TurnLive(identityID, conversationID) {
		return nil
	}
	return s.pusher.Push(conversationID, steer.SourceScheduler, text)
}

// schedulerSteerOrNil keeps a missing store or runner a nil interface: a nil pointer boxed into
// cron.ReportSteerer would read as configured and be dereferenced on the first report.
func schedulerSteerOrNil(store *steer.PostgresStore, run *runner.Runner) cron.ReportSteerer {
	if store == nil || run == nil {
		return nil
	}
	return schedulerSteer{pusher: store, live: run}
}

// conversationRecorder adapts the conversation store onto cron's two conversation seams,
// the same consumer-declared-interface idiom as approvalPauseEnsurer, so cron imports no
// conversation package: ConversationRecorder writes a run's outcome where it was asked
// for, TaskConversations lets a task whose conversation was deleted open its own. Seq 0
// lets AppendTurn allocate the next sequence under the conversation's row lock, which is
// what an out-of-band append needs — the scheduler is not inside the turn loop that would
// otherwise be numbering these.
type conversationRecorder struct {
	store  *conversations.Store
	runner *runner.Runner
}

// ConversationExists counts a conversation soft-deleted from the cockpit as gone too: the
// operator no longer sees it, so an answer written there reaches nobody.
func (r conversationRecorder) ConversationExists(ctx context.Context, conversationID, identityID string) (bool, error) {
	conv, err := r.store.GetForIdentity(ctx, conversationID, identityID)
	if errors.Is(err, conversations.ErrConversationNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return conv.Status != conversations.StatusDeleted, nil
}

// CreateTaskConversation opens the conversation the way a chat does: owned by the task's
// identity and on that identity's model.
func (r conversationRecorder) CreateTaskConversation(ctx context.Context, identityID, title string) (string, error) {
	owned := identityctx.WithIdentityID(ctx, identityID)
	id, err := r.runner.NewConversation(owned)
	if err != nil {
		return "", err
	}
	return id, r.store.SetTitleIfNull(owned, id, title)
}

// RestoreTaskConversation brings a channel thread back under its own id, the way the channel's
// next message would.
func (r conversationRecorder) RestoreTaskConversation(ctx context.Context, conversationID, identityID string) error {
	return r.runner.EnsureConversation(identityctx.WithIdentityID(ctx, identityID), conversationID)
}

func (r conversationRecorder) AppendAssistantTurn(ctx context.Context, conversationID, text string) error {
	if r.store == nil {
		return nil
	}
	return r.store.AppendTurn(ctx, conversations.AppendTurnParams{
		ConversationID: conversationID,
		Role:           "assistant",
		Content:        text,
	})
}

func (r conversationRecorder) AppendReportTurn(ctx context.Context, conversationID, author, report, note string) error {
	return r.AppendAssistantTurn(ctx, conversationID, scheduledReportRecord(author, report, note))
}

// scheduledReportRecord is an agent_job's record: its author line, then the report in the
// envelope agent.MarkSteer gives its steer copy (steer.SourceScheduler), then Aura's own note
// outside it. The nonce is minted once and stored, so every reload replays the same bytes.
func scheduledReportRecord(author, report, note string) string {
	return author + "\n" + agent.FrameUntrustedPromptContent(steer.SourceScheduler, report) + note
}

func newCronAgentDeps(chat *chatEnv, store *cron.Store) handlers.AgentDeps {
	// resolver is compared as its concrete *runner.IdentityLLMResolver type BEFORE
	// it reaches the interface-typed AgentDeps.Resolver field: assigning a nil one
	// of those directly would box it into a non-nil interface value (the same
	// #2924-class trap 02-04's key-decisions already documented for a nil-pool
	// store), which would make resolveLLM's `h.Deps.Resolver != nil` check wrongly
	// treat a disabled resolver (no AURA_AUTHULA_SECRET) as configured.
	resolver := identityLLMResolver(chat)
	deps := handlers.AgentDeps{
		// Client/LLM are deliberately NOT set here (T-02-08b/D-11): that boot-time
		// capture is the deployment-key fallback CRED-07 forbids. Resolver resolves
		// the scheduled job's OWNING identity (AgentJobHandler.resolveLLM, keyed on
		// identityctx.IdentityID(ctx) — bound from the task row before Run is
		// called, per cron's scheduledOperationContext); Runtime is the
		// process-wide secondary for a system task with no owning identity or
		// when no Resolver is wired.
		Runtime:    chat.llmRuntime,
		Registry:   chat.reg,
		PreviewCap: chat.cfg.ToolPreviewCap,
		RunDir:     chat.cfg.RunDir,
		// Real artifact jobs measure 150-360s live; the 120s handler fallback starved
		// them mid-LLM-call (#53/D-42). Env-tunable: AURA_AGENT_JOB_MAX_DURATION_SEC.
		MaxDuration: time.Duration(chat.cfg.AgentJobMaxDurationSec) * time.Second,
		// The same policy PEP the interactive runner uses (GATE-01): a headless agent_job
		// has no responder, so its consent answers for what it lists and anything else is refused.
		Gateway: chat.gateway,
		// A run calls only what its task's consent lists, and records what it was refused.
		Consents: cronConsents{store},
		// The job's clock: the identity's zone, then the deployment's, as an interactive turn.
		Timezones: onboarding.NewProfileStore(chat.pool),
		Location:  tools.LocationOrUTC(chat.cfg.Timezone),
	}
	if resolver != nil {
		deps.Resolver = resolver
	}
	return deps
}

// handlerAdapter bridges a handlers.Handler (the internal/cron/handlers impls, which
// import internal/agent/tools) onto the cron-local cron.Handler seam. The two
// interfaces are structurally identical but live in different packages to break the
// tools→cron→handlers import cycle (10-05 deviation #1); this adapter does the trivial
// Job/HandlerMeta field copy at the composition root that imports both.
type handlerAdapter struct {
	inner handlers.Handler
}

var _ cron.Handler = handlerAdapter{}

// Meta projects the handlers.HandlerMeta onto cron.HandlerMeta (same fields).
func (a handlerAdapter) Meta() cron.HandlerMeta {
	m := a.inner.Meta()
	return cron.HandlerMeta{
		Kind:                  cron.TaskKind(m.Kind),
		MaxDuration:           m.MaxDuration,
		ReschedulesOnRecovery: m.ReschedulesOnRecovery,
	}
}

// Run projects the cron.Job onto handlers.Job and delegates to the real handler. Every kind's
// run is marked with its run id here, the one place every dispatched job passes, so the ledger
// rows a scheduled run writes into its origin conversation, a message's send included, never
// count as a chat trial's evidence.
func (a handlerAdapter) Run(ctx context.Context, job cron.Job) (string, error) {
	return a.inner.Run(tools.WithScheduledRun(ctx, job.RunID), handlers.Job{
		TaskID:               job.TaskID,
		Payload:              job.Payload,
		StepBudget:           job.StepBudget,
		RunID:                job.RunID,
		MissedSince:          job.MissedSince,
		OriginConversationID: job.OriginConversationID,
		Tell:                 job.Tell,
	})
}

// buildSandboxRouter constructs the per-identity box router at composition, sourced entirely from
// cfg.Sandbox (37-01). It is built on EVERY profile and NEVER returns nil: the box is the agent's
// only filesystem and only shell now, so a profile no longer selects between contain and
// host-direct, and every box runs on runc (gVisor retired 2026-10-11, prd.md §12). A Docker
// client that cannot be composed still yields a
// non-nil, backend-less router so every Route DENIES; returning nil here would be a host-fallback
// door reopened at the composition root.
//
// The box gets the always-on egress floor (SBX-04): newSandboxBackend wires usersandbox.WithEgress
// from cfg.Sandbox.EgressImage, so every box carries the DROP-RFC1918/metadata/bridge tenancy
// sidecar. Because the config default is NON-EMPTY (aura-egress:latest, SC#4) the floor is
// on-by-default, and box creation is fail-CLOSED when that image is unavailable (ensureImage
// pull-fail -> Resolve error -> Route err -> the tool DENIES).
func buildSandboxRouter(cfg *config.Config, pool *pgxpool.Pool) *usersandbox.SandboxRouter {
	if cfg == nil {
		// No config means no box spec. A denying router is the only honest answer; nil would be
		// read as "no containment needed".
		slog.Error("aura: sandbox router built without config — EVERY tool call will be denied")
		return usersandbox.NewSandboxRouter(nil, config.SandboxConfig{})
	}
	if err := config.RemovedEgressAllowlist(); err != nil {
		// aura serve refused this at boot; `aura docs mcp` and `aura mcp add` skip the boot gates
		// and reach this router, so it denies rather than run boxes thought to be narrowed.
		slog.Error("aura: sandbox router refused — EVERY tool call will be denied", "err", err)
		return usersandbox.NewSandboxRouter(nil, cfg.Sandbox)
	}
	// client.New does NO network I/O — it parses DOCKER_HOST, builds an *http.Client and returns
	// (moby/moby/client@v0.5.0 client.go:191-259; API-version negotiation happens on the first
	// request). So this error means a malformed DOCKER_HOST or unreadable TLS material, never
	// "the daemon is down".
	cli, err := client.New(client.FromEnv)
	if err != nil {
		slog.Error("aura: docker client could not be composed — EVERY tool call will be denied", "err", err)
		return usersandbox.NewSandboxRouter(nil, cfg.Sandbox)
	}
	pingSandboxDaemon(cli)
	return usersandbox.NewSandboxRouter(newSandboxBackend(cli, cfg, pool), cfg.Sandbox)
}

// pingSandboxDaemon names a dead daemon ONCE, at boot, where an operator is already reading logs.
// Without it the first evidence is a moby dial error buried in the `detail` key of a
// sandbox_unavailable tool result — per tool call, in the model's context, nowhere near the
// operator. The router is returned either way: a dead daemon denies, it does not degrade.
func pingSandboxDaemon(cli *client.Client) {
	ctx, cancel := context.WithTimeout(context.Background(), sandboxPingTimeout)
	defer cancel()
	if _, err := cli.Ping(ctx, client.PingOptions{}); err != nil {
		slog.Error("aura: docker daemon unreachable — EVERY tool call will be denied until it is restored",
			"docker_host", cli.DaemonHost(), "err", err)
	}
}

// sandboxPingTimeout bounds the boot-time reachability check: long enough for a loaded local
// daemon, short enough that an unreachable socket cannot stall serve boot.
const sandboxPingTimeout = 5 * time.Second

// newSandboxBackend builds the production DockerBackend from cfg: the box image + cgroup caps, the
// per-identity materialize sources (the skills root, so a routed shell_exec finds a
// snippet the box materialized at /skills/<name>/... — D-10, plan 37-07), AND the always-on egress
// sidecar (SBX-04, D-07) via WithEgress sourced from cfg.Sandbox.EgressImage. It is split from
// buildSandboxRouter so the WithEgress wiring is regression-testable without a Docker daemon (the DockerBackend never
// dials at construction, so a nil client is safe): a docker-free cmd/aura test asserts EgressImage()
// echoes cfg.Sandbox.EgressImage. WithEgress("") is a guarded no-op, but the config default is
// non-empty so under a strict profile the floor is always wired.
func newSandboxBackend(cli *client.Client, cfg *config.Config, pool *pgxpool.Pool) *usersandbox.DockerBackend {
	return usersandbox.NewDockerBackend(cli, cfg.Sandbox.Image, limitsFrom(cfg.Sandbox),
		usersandbox.WithMaterializeSources(sandboxMaterializeSources(cfg, newSharedSkillReader(cfg, pool))),
		// Installed plugins land at /plugins/<name> in every shell box, rewritten only when
		// their commit changes: a plugin server runs with its tree as its working directory.
		usersandbox.WithPluginTrees(pluginTreeResolver(plugins.Store{Root: cfg.PluginsDir})),
		// The run dir, not /tmp: this deployment mounts /tmp as a 64 MiB tmpfs (compose.yaml),
		// where spooling the materialize tars would keep them in memory — the very cost the
		// spool removes — and cap the whole box at 64 MiB of skills.
		//
		// The <run dir>/tmp SUBDIR rather than its root, because that subdir already has a
		// janitor: conversations.ScanOrphans sweeps everything under it older than 24h, at boot
		// and on AURA_RUN_DIR_SWEEP_INTERVAL_SEC. MaterializeIn defers its own cleanup, so a
		// leak needs the process to die between spooling and the defer (SIGKILL, OOM) — rare,
		// but the run dir is a durable volume and one leaked tar per resume has nothing else
		// pointing at the cause.
		usersandbox.WithSpoolDir(filepath.Join(cfg.RunDir, "tmp")),
		usersandbox.WithBrowserFiles(browserStateKeyFiles(cfg.AuthulaSecret)),
		usersandbox.WithBrowserLimits(usersandbox.Resources{
			NanoCPUs:    int64(cfg.Sandbox.BrowserCPULimit) * 1_000_000_000,
			MemoryBytes: cfg.Sandbox.BrowserMemoryLimit, PidsLimit: cfg.Sandbox.BrowserPidsLimit,
		}, cfg.Sandbox.BrowserMaxActive),
		usersandbox.WithEgress(cfg.Sandbox.EgressImage))
}

// sandboxMaterializeSources resolves the host dirs docker-cp'd INTO the box at resolve
// (D-10): the skill export trees, landing at /skills — the SnippetSandboxPath root the routed
// shell_exec runs snippets from.
//
// There are THREE kinds of them since amendment #214, and their order is the whole point.
// The skills SHARED with this identity come first, their own export second, the deployment's
// last, so that on a name collision the operator's skill is the one the box ends up running
// and a person's own beats anything handed to them — the same precedence
// skills.Roots.LoaderRoots gives the model's context, because a box that runs a different
// `deploy` than the one the model was briefed on is worse than either alone. Sources sharing
// a Dest merge in order, and MaterializeIn clears each dest once before any of them lands.
//
// The identity parameter is no longer ignored, and that comment had to go with the reason
// for it: the export dir is per identity now, so B's box holds B's skills and the house's,
// never A's — and, since criterion 5, exactly those of A's that A has actually shared.
func sandboxMaterializeSources(cfg *config.Config, shared *skills.SharedReader) usersandbox.SourceResolver {
	layout := skillLayout(cfg)
	return func(ctx context.Context, identityID string) ([]usersandbox.MaterializeSource, error) {
		roots, err := layout.For(identityID)
		if err != nil {
			// Fail to the house library rather than to nothing: a box with no /skills is a box
			// where every stored snippet has silently stopped existing, and the model is told
			// to run a path that is not there.
			slog.Warn("sandbox materialize: identity cannot name an export root, using the deployment export",
				"identity_id", identityID, "err", err)
			roots = skills.Roots{Export: layout.Export}
		}
		out := sharedSkillSources(ctx, shared, identityID)
		// An unscoped caller resolves both to the same directory; listing it twice would
		// clear and re-copy one tree for nothing.
		dirs := []string{roots.Export}
		if layout.Export != roots.Export {
			dirs = append(dirs, layout.Export)
		}
		for _, dir := range dirs {
			if strings.TrimSpace(dir) == "" {
				continue
			}
			out = append(out, usersandbox.MaterializeSource{HostDir: dir, Dest: skills.InSandboxSkillsRoot})
		}
		return out, nil
	}
}

// sharedSkillSources maps the grants standing right now onto one source per shared skill.
//
// ONE SOURCE PER SKILL, rooted at that skill's own directory and landing at /skills/<name>.
// The obvious shape — the owner's export tree at /skills — is the mistake amendment #215
// records in its general form: an export tree holds EVERY skill its owner has, and tarDir
// walks whatever it is given, so handing B the tree because A shared one skill from it puts
// all of A's skills in B's box. The unit of a grant is a skill, so the unit of the source is
// the skill's directory, and there is then nothing beside it to carry.
//
// A lookup that fails degrades to no shared skills, loudly, rather than failing the resolve:
// a box is how its owner reaches every one of their own tools, and taking it away because
// somebody else's share could not be confirmed is a larger outage than the missing share. The
// direction is also the safe one — the mirror then removes what it cannot re-justify.
//
// The same rule now covers the source itself and not only the lookup: each shared source is
// marked SkipOnFault, so a shared tree the tar pass refuses (a symlink, a device node) costs
// the grantee that one skill instead of the whole box.
func sharedSkillSources(ctx context.Context, shared *skills.SharedReader, identityID string) []usersandbox.MaterializeSource {
	entries, err := shared.For(ctx, identityID)
	if err != nil {
		slog.Error("sandbox materialize: could not resolve what is shared with this identity — filling the box from their own library only",
			"identity_id", identityID, "err", err)
		return nil
	}
	out := make([]usersandbox.MaterializeSource, 0, len(entries))
	for _, e := range entries {
		out = append(out, usersandbox.MaterializeSource{
			HostDir: e.Dir,
			Dest:    skills.InSandboxSkillsRoot + "/" + e.Name,
			// A malformed skill in SOMEBODY ELSE'S tree is skipped, not fatal. The reader's
			// own sources and the deployment's below still fail closed: a fault in your own
			// library is yours to see, and a fault in a library you were merely lent must not
			// cost you the box you reach all of your own tools through (amendment #217,
			// D-217-4 applied to the tar pass).
			SkipOnFault: true,
		})
	}
	return out
}

// limitsFrom maps the AURA_SANDBOX_* cgroup knobs (config) into usersandbox.Resources: the
// CPU-count cap becomes NanoCPUs, memory + pids pass through (D-14). It is the DockerBackend's
// construction-time fallback cap set; a routed Route always supplies a full spec via specFor.
func limitsFrom(sc config.SandboxConfig) usersandbox.Resources {
	return usersandbox.Resources{
		NanoCPUs:    int64(sc.CPULimit) * nanoCPUsPerCPU,
		MemoryBytes: sc.MemoryLimit,
		PidsLimit:   sc.PidsLimit,
	}
}
