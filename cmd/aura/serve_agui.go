// serve_agui.go builds and wires the AG-UI gateway server object for `aura serve`
// (Slice 8b): the agui.NewServer config literal, its /readyz probe set, and the
// composition-root SetX wiring calls that need only the daemon's already-composed
// seams (no auth/onboarding state — bootServe wires the onboarding/bootstrap/
// password-reset providers in afterward, once the Authula provider exists). Split out
// of serve.go (refactor-on-touch, CLAUDE.md 600-LOC ceiling) when the idle SSE-comment
// heartbeat knob (fix-plan 1.3 Tier A) landed a new ServerConfig field there — a pure
// mechanical move, no behavior change.
package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/approvalgrants"
	"github.com/chetto1983/aura/internal/approvalpolicies"
	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/board"
	"github.com/chetto1983/aura/internal/chatgptplan"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identity"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/chetto1983/aura/internal/readiness"
	"github.com/chetto1983/aura/internal/sidecarurl"
	"github.com/chetto1983/aura/internal/swarm"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/web"
)

// swarmTranscriptAdapter closes swarm.ReadTranscript (a package-level function, not
// a method) over the daemon's resolved RunDir, satisfying agui's unexported
// swarmTranscriptReader seam (D-A2-02) without agui importing internal/swarm's
// concrete types — the SAME "tools-package interface seam" idiom swarmRunner
// (internal/agent/tools/swarm_spawn.go) already uses.
type swarmTranscriptAdapter struct{ runDir string }

func (a swarmTranscriptAdapter) ReadTranscript(ctx context.Context, conv, childID string, fromOffset int64) ([]byte, int64, error) {
	return swarm.ReadTranscript(ctx, a.runDir, conv, childID, fromOffset)
}

func (a swarmTranscriptAdapter) ListChildTranscripts(ctx context.Context, conv string) ([]string, error) {
	return swarm.ListChildTranscripts(ctx, a.runDir, conv)
}

// wireAGUIServer builds the agui.Server over the daemon's already-composed seams
// (Runner, ConversationStore, object store, share/document/governance/voice/reasoning
// providers) and returns it wired, together with the detached-run RunRegistry (nil
// unless AURA_AGUI_RUN_DETACH=true) so runServe can own its shutdown. bootServe wires
// the remaining auth-dependent providers (onboarding/bootstrap/password-reset)
// afterward, once the Authula provider exists — those stay in bootServe rather than
// here so this function needs no auth state (D-A2-02 narrow seam).
func wireAGUIServer(ctx context.Context, chat *chatEnv, store *cron.Store, scheduler *cron.Scheduler, readinessState *readiness.Snapshot, ownerExports agui.ExportDestination, shareAPI agui.ShareService, objectStore objectstore.Store) (*agui.Server, *agui.RunRegistry) {
	// The AG-UI gateway (Slice 8b) reuses the already-composed Runner + conversations
	// store; it mounts on the same daemon and shares the graceful ctx-cancel drain
	// (Assumption A3). The bind may now be non-loopback (WEB-02/D-06 lifted the
	// hardcoded-loopback restriction); config.GuardWebBind (called later in bootServe
	// before httpSrv is built) refuses a non-loopback AURA_AGUI_BIND unless Authula
	// auth or AURA_WEB_TRUST_PROXY is set, so the auth boundary — not a hardcoded
	// bind — is the compensating control.
	serverCfg := aguiServerConfig(chat.cfg, scheduler, readinessState, serveReadinessProbes(chat))
	aguiServer := agui.NewServer(chat.run, chat.conv, serverCfg)
	aguiServer.SetToolInvocationReader(chat.toolInvocations)
	// Fix-plan 1.3 Tier B (amendment #90 point 1): the detached-run registry exists
	// ONLY behind the flag — a nil registry keeps the pre-Tier-B request-scoped
	// /agent/run byte-identical and the resume/cancel routes hidden (404). Returned
	// to runServe so drainShutdown Close()s it (cancel-walk every detached run +
	// reaper join) BEFORE the HTTP drain.
	var runRegistry *agui.RunRegistry
	if chat.cfg.AGUIRun.Detach {
		runRegistry = agui.NewRunRegistry(serverCfg)
		aguiServer.SetRunRegistry(runRegistry)
	}
	// Amendment #132 D-01/D-12: the SAME steer inbox chat.run's Runner drains
	// (chat_boot.go's Deps.Steer) is injected here too, so a cockpit POST and
	// the agent's drain always mean the same queue (T-52-31). nil (the
	// AURA_AGUI_RUN_STEER=false rollback) leaves the route hidden (404).
	if chat.steer != nil {
		aguiServer.SetSteerInbox(chat.steer)
	}
	aguiServer.SetOperationRegistry(chat.operations)
	// SWARM-10 (Phase 51 plan 07): the operator-facing read over a backgrounded
	// worker's live transcript. Always wired (RunDir is a required boot config, not
	// optional like the graph/voice providers) — there is no "disabled" posture for
	// this route the way there is for an unconfigured sidecar.
	aguiServer.SetSwarmTranscripts(swarmTranscriptAdapter{runDir: chat.cfg.RunDir})
	aguiServer.SetWorkerControlJobs(documents.NewPostgresIngestionJobStore(chat.pool))
	aguiServer.SetSwarmWorkerIdle(time.Duration(chat.cfg.SwarmChildIdleSec) * time.Second)
	aguiServer.SetAssetService(chat.assets)
	aguiServer.SetOwnerExportDestination(ownerExports)
	aguiServer.SetShareService(shareAPI)
	aguiServer.SetBrowserRelay(sandboxBrowserRelay{router: chat.sandboxRouter})
	// The same registry the browser recipe's mounts read, so the operator's hand in the
	// live view is what the agent's calls see.
	aguiServer.SetBrowserControl(chat.toolHandles.Browser)
	if chat.chatGPTPlan != nil {
		chat.chatGPTBrowser = chatgptplan.NewBrowserLogin(ctx, chat.chatGPTPlan, sandboxChatGPTBrowser{router: chat.sandboxRouter})
		aguiServer.SetChatGPTBrowserLogin(chat.chatGPTBrowser)
	}
	// Wire the file manager's two seams (the listing and the byte stream behind a download).
	// Without them /api/filemanager/* answers 503 and the cockpit's file browser is dead. It
	// replaces the catalog listing, which only ever had rows for uploaded documents — so a
	// document reconciled from the bucket was invisible to the UI no matter that it was
	// fully indexed and answerable.
	fileObjects := buildFileObjectAccess(chat.cfg, chat.pool, objectStore)
	fileBrowser := chat.fileBrowser
	aguiServer.SetFileBrowser(fileBrowser)
	// A nil lookup is wired deliberately rather than guarded against: the setter accepts it
	// and the listing degrades to key-derived names.
	if lookup := buildFileAssetLookup(chat.pool); lookup != nil {
		aguiServer.SetFileAssetLookup(lookup)
	}
	aguiServer.SetFileOpener(fileObjects)
	aguiServer.SetDocumentPreviewer(documents.NewKeptPreviews(
		documents.NewCraftPreviews(craftPreviewSandbox{chat.sandboxRouter}), fileObjects))
	if index, err := newRuntimeDocumentIndex(chat.cfg, false); err == nil {
		aguiServer.SetDocumentIngestionReader(index)
	} else {
		slog.Warn("documents ingestion status unavailable", "err", err)
	}
	aguiServer.SetFileWriter(fileObjects)
	aguiServer.SetFileOperations(fileBrowser)
	if fileBrowser.Trash != nil {
		aguiServer.SetDocumentsTrash(fileBrowser)
	}
	// Wire the cross-thread HITL approval read (APRV-01 / D-04). Without this the
	// GET /api/approvals poll answers 503 and the whole approval center is dead in
	// production — SetApprovalStore was only ever called in tests, so the live daemon
	// shipped with s.approvals == nil. chat.pause is the same askuser.Store the Runner
	// resumes through, so the badge/list read the identical pending set.
	aguiServer.SetApprovalStore(chat.pause)
	aguiServer.SetToolApprovalCalls(toolapprovals.NewStore(chat.pool))
	// The standing "always approve" grants the approval prompt creates (amendment #127).
	// Same pool, same owner-scoped posture as the pending read.
	aguiServer.SetApprovalGrantStore(approvalgrants.New(chat.pool))
	// The per-identity ask/deny policies that narrow what the agent may do (prd.md §5).
	aguiServer.SetApprovalPolicyStore(approvalpolicies.New(chat.pool))
	// The policy form picks from the agent's own tools, MCP mounts included, so it reads the
	// live registry rather than a list of names that could drift from it.
	aguiServer.SetPolicyTools(chat.reg)
	// The gateway that decides the agent's calls also tells a connector's page what it would answer.
	aguiServer.SetToolStanding(chat.gateway)
	// The work board the cockpit and the agent's `board` tool share (prd.md §16).
	aguiServer.SetBoardStore(board.New(chat.pool))
	if tidy := newMemoryTidy(chat); tidy != nil {
		aguiServer.SetMemoryTidy(tidy)
	}
	// The followed mail conversations, with the choices Telegram's buttons offer.
	if follows := mailFollowAnswers(chat); follows != nil {
		aguiServer.SetMailFollows(follows)
	}
	// What Aura would start from today, under the main chat's last message.
	if page := newProposalsPage(chat); page != nil {
		aguiServer.SetProposals(page)
	}
	// What Aura will run next and did on its own, for the Activity panel.
	if reader, ok := newActivityReader(chat); ok {
		aguiServer.SetActivityReader(reader)
	}
	// The person's "Non disturbare", the row the dispatcher reads at every notice.
	if quiet, ok := quietHours(chat); ok {
		aguiServer.SetQuietHours(quiet)
	}
	// The Documenti view: the library with the fields the operator keeps on each document.
	if fields := newRuntimeDocumentFields(chat.cfg, "documents API"); fields != nil {
		aguiServer.SetDocumentFieldsStore(fields.WithDelivered(assets.NewStore(chat.pool).AgentObjectKeys))
	}
	// Wire the DISP-05/D-09 image-proxy fetcher: a fresh web.Client reusing the SAME
	// SSRF-hardened transport web_search/web_fetch use (hostname blocklist → DNS-pin →
	// classify → image content-type allowlist + size cap). Without this the
	// GET /api/image-proxy route answers 503 and the cockpit's web_result thumbnails/
	// favicons never load. It mounts behind the RequireAuth whole-origin gate (the
	// parent mux below), so it is never an open relay.
	// One client serves both byte proxies: same hardened transport, same DNS-pin cache,
	// two content allowlists. /api/fetch is the general case (json/xml/csv/text) and is
	// cockpit-only — a sealed artifact cannot reach it, see handleDataProxy.
	webClient := web.NewClient(chat.cfg)
	aguiServer.SetImageProxy(webClient)
	aguiServer.SetDataProxy(webClient)
	// Wire the cockpit "Connect" WhatsApp device-linking bridge URL (AURA_WHATSAPP_BRIDGE_URL,
	// default the sibling WhatsApp sidecar). The three /api/connect/whatsapp/* routes
	// forward to its management REST; an empty value leaves them at 503 (graceful — a stack
	// without the sidecar boots fine). The routes mount behind RequireCapability(governance.
	// write) in serve_webui.go, so the proxy is never an open relay.
	aguiServer.SetWhatsAppBridge(chat.cfg.WhatsAppBridgeURL, chat.cfg.WhatsAppBridgeToken)
	// Wire the MCP Apps view surface: the documents mounted servers served at boot,
	// the SECOND origin they must be framed from (AURA_MCP_SANDBOX_ORIGIN), and the
	// read-only callback a rendered view's tools/call reaches. An unset origin leaves
	// the routes at 503 and the cockpit renders the tool's text instead — a host that
	// cannot isolate a view must not render one, and mcp_views_api.go refuses rather
	// than degrading. Best-effort, never boot-fatal.
	aguiServer.SetMCPViews(chat.toolHandles.MCPViews, chat.cfg.MCPSandboxOrigin, chat.toolHandles.ViewCallers)
	aguiServer.SetCRM(mcptools.NewCRMCaller(func() *mcptools.MountedServer { return chat.liveMCP.Host(mcpmanager.CRMServerName) }))
	// The same base the CRM's MCP route is mounted on: Relaticle signs its file links for it.
	aguiServer.SetCRMMedia(sidecarurl.CRM())
	aguiServer.SetAddressBook(mcptools.NewAddressBook(func() *mcptools.MountedServer { return chat.liveMCP.Host(mcpmanager.MailServerName) }))
	if views := chat.toolHandles.MCPViews.URIs(); len(views) > 0 {
		slog.Info("mcp views available", "views", views, "sandbox_origin", chat.cfg.MCPSandboxOrigin)
	}
	// Wire per-identity MCP authorization: the cockpit's Connect button for a remote
	// server that needs a human's consent rather than an operator-pasted token. Nil
	// (no pool, or no AURA_AUTHULA_SECRET to derive the grant key from) leaves the five
	// routes at 503 and MUST NOT abort boot — a deployment without them still serves
	// every other board.
	// One live mounter for the process: the OAuth-complete hook and the governance write
	// path both change what is mounted, and two mounters would fight over the same registry.
	live := newLiveMCPMount(ctx, chat)
	chat.liveMCP = live
	for _, name := range chat.bootMountFailures {
		live.scheduleLateMount(ctx, name)
	}
	authService, err := newMCPAuthService(chat.cfg, chat.pool, slog.Default())
	if err != nil {
		slog.Warn("mcp authorization unavailable", "error", err)
	}
	if authService != nil {
		chat.mcpAuthSvc = authService
		wireSignInRuntime(ctx, chat, aguiServer, authService)
		// Mount the server as soon as the human authorizes it. Boot could not: it has no
		// browser and no identity, so an OAuth server is always dropped there. Without
		// this the consent screen completed, the grant was stored, and the agent still had
		// none of that server's tools until a restart nothing had asked for.
		authService.OnAuthorized(live.Mount)
		aguiServer.SetMCPAuthorizations(authService)
		// The CRM's REST calls beside its MCP route (import, stages, fields), on the same grant.
		crmURL, admins := sidecarurl.CRM(), crmAdmins(chat.identity)
		aguiServer.SetCRMImport(mcptools.NewCRMUpserter(crmURL, mcpmanager.CRMServerName, authService, admins))
		aguiServer.SetCRMOptions(mcptools.NewCRMOptions(crmURL, mcpmanager.CRMServerName, authService, admins))
		aguiServer.SetCRMFields(mcptools.NewCRMFields(crmURL, mcpmanager.CRMServerName, authService, admins))
	}
	// Wire the read-only graph explorer over ArcadeDB (buildArcadeGraphView). It is
	// SCHEMA-ONLY: one identity's type catalogue, never a drawable canvas — see
	// agui.ArcadeGraphView. Best-effort — an unconfigured memory server or a missing
	// tenant secret leaves the two /api/graph/* routes at 503 and MUST NOT abort serve
	// boot. Nothing to close: the view builds a stateless HTTP client per request.
	if view := buildArcadeGraphView(chat.cfg); view != nil {
		aguiServer.SetGraphView(view)
	}
	// Wire the Phase-28 read-only governance boards (GOV-01/02/03): the MCP registry +
	// per-row live probe, the skills lifecycle + audit ledger, the scheduler tasks + run
	// history. Built best-effort over the existing seams (the managed MCP config, the
	// skills loader/stage-reader/audit store, the cron Store) — a provider that cannot be
	// constructed is left nil so its board answers 503, MUST NOT abort boot (the
	// SetGraphView best-effort precedent). The reads inherit RequireAuth from the parent
	// mux; no capability gate (read-only).
	// ONE per-identity loader cache, shared by the board and by the skills write provider.
	// Sharing it is the whole of amendment #216's invariant: the console reads and writes the
	// same person's directories, and a completed write expires the snapshot the board is about
	// to read instead of leaving it a TTL behind.
	skillLoaders := newIdentityLoaders(chat.cfg, newSharedSkillReader(chat.cfg, chat.pool))
	aguiServer.SetGovernanceProviders(buildGovernanceProviders(chat.cfg, chat.pool, store, live, skillLoaders))
	wireSettingsProviders(aguiServer, chat)
	wireProviderApps(ctx, aguiServer, chat)
	wireRemoteAccess(ctx, aguiServer, chat)
	// Wire the 37C web-voice providers (WEBVOICE-01/02/03, D-12/D-13): a DEDICATED mp3
	// web TTSClient (Format="mp3", distinct from Telegram's opus client) + an STTClient,
	// each on its local sidecar or, once its cloud model is set, on OpenRouter, injected via
	// SetVoice. With neither configured the three voice routes degrade (POSTs 503,
	// GET /api/voice/capabilities reports {false,false}); the Telegram opus path
	// (multimodalConfig) is untouched.
	wireVoiceProviders(aguiServer, chat.cfg, chat.credentials.ServicesKey)
	// The local speech sidecars run only while the voice clients above, or the saved settings
	// aura-media-index reads, route to them, and a module's containers only while it is on.
	speech := sidecarsWanted(chat.cfg, chat.settingsBaseline, sqlc.New(chat.pool).ListSettings)
	sidecars := wireLocalSidecars(ctx, aguiServer, withModulesWanted(speech), managedSidecars())
	wireModules(ctx, aguiServer, chat, live, sidecars)
	aguiServer.SetModalityCatalog(newModalityCatalogRoute())
	aguiServer.SetDecideLocalSidecar(bootDecide().BaseURL != "")
	// Wire the 37E reasoning-capability source (WEBMODEL-01/D-13): the active model's advertised
	// effort set, selected by llm.ReasoningTarget and warmed once at boot (never blocking). It
	// backs the composer reasoning-capabilities endpoint AND Stage-2 of the /agent/run effort
	// governance from one TTL cache; an unrecognized backend leaves it nil so both degrade to the
	// safe floor {auto,off}.
	wireReasoningCapabilities(aguiServer, chat.cfg.LLM)
	// Wire the Phase-36 (MUSR-01 / D-26/D-28) admin/user-distinction stores: the per-user
	// audit read (over the identity-keyed mcp_audit/skill_audit/tool_invocations ledgers)
	// and the capability-management + roster seam (the SAME *identity.Store the auth
	// boundary + CLI use). Without these, GET /api/me + the /api/admin/* routes answer 503.
	aguiServer.SetAuditStore(agui.NewPgAuditStore(chat.pool))
	aguiServer.SetIdentityAdmin(chat.identity)
	aguiServer.SetContextWindow(chat.cfg.LLM.ContextWindow)
	// Wire Phase 2 plan 07's credit-cap read/write (CRED-03/CRED-06) and
	// identity removal (RBAC-05). Both stay 503 until wired, matching the
	// SetAuditStore/SetIdentityAdmin precedent immediately above.
	//
	// SetIdentityRemover reuses the SAME *agui.Deprovisioner the CLI and the cron
	// grace-window sweep already run (buildDeprovisioner, serve_provisioning.go) —
	// one saga instance, not a second copy of its wiring — and buildDeprovisioner
	// never returns nil, so no #2924-class typed-nil guard is needed here.
	aguiServer.SetIdentityRemover(buildDeprovisioner(chat))
	// creditResolver is the runner's own resolver, so a cap change it invalidates reaches the
	// next turn. It may be nil (no AURA_AUTHULA_SECRET, or a broken one); routed through
	// agui.NewCreditInvalidator so the nil check happens on the CONCRETE pointer, never
	// producing a non-nil interface wrapping a nil one (#2924).
	creditResolver := identityLLMResolver(chat)
	// The OpenRouter ports are wired whenever the stores build, whatever the chat route: image
	// and video generation bill on each identity's own key even when the chat runs on a local
	// server. Each call reads the management key and answers "management key not set" until an
	// admin sets it. Stores that cannot be built (a malformed AURA_AUTHULA_SECRET) leave the
	// routes UNWIRED (503) — resolveOpenRouterKeyConfig already logged why.
	if orCfg, ok := resolveOpenRouterKeyConfig(chat); ok {
		aguiServer.SetCreditAPI(
			agui.NewPgSpendReader(chat.pool),
			orCfg.store,
			openRouterKeyPatchAdapter{orCfg},
			agui.NewCreditInvalidator(creditResolver),
		)
	}
	// Wire Phase 2 plan 09's account-wide reconciliation surface (RBAC-11/CRED-06):
	// GET /api/admin/spend/overview reads the SAME management credential the credit
	// routes above use (ListKeys/GetCredits/KPIWindows all require it, independent of
	// which backend serves completions). It is wired whenever the stores build and
	// answers 503 "management key not set" until an admin sets one
	// (failSpendReconciliation).
	if orCfg, ok := resolveOpenRouterKeyConfig(chat); ok {
		aguiServer.SetSpendOverview(openRouterSpendAdapter{orCfg}, orCfg.store, nil)
		aguiServer.SetOpenRouterKeys(agui.NewIdentityKeyMinter(openRouterMintingAdapter{orCfg}, orCfg.store, chat.identity, liveRouteBills(chat)))
	}
	// Wire the Phase-29 MCP WRITE provider (MCPW-01/02/03): install/env-edit/trust/enable/
	// disable/remove, each atomic with its mcp_audit row (WriteConfigWithAudit) and re-probed
	// for the live tool count. Built best-effort over the shared pool + the managed-config
	// path; a nil pool or unresolvable path leaves the provider nil so the six write routes
	// answer 503, MUST NOT abort boot (the SetGovernanceProviders precedent). The mounts
	// (RequireCapability(governance.write)) live in serve_webui.go.
	// The Phase-29 SKILLS WRITE provider (SKW-01/02/03): install (stage→validate→pending +
	// install (Claude-Code parity: fetch→validate→ACTIVATE directly, no approval pause),
	// restore(409-collision-guard)/archive, create/update/delete. Built best-effort over the
	// SAME newSkillWriter wiring the CLI + model path use. A nil pool / missing skills dir leaves
	// it nil so the routes answer 503 — never aborts boot. Both write providers are wired in ONE
	// SetGovernanceWriteProviders call so the bundle stays the single seam (no second setter).
	mcpWrite := buildMCPWriteProvider(chat.pool, live, execPreparer(chat.cfg))
	bindMCPServerTool(chat.toolHandles.MCPServer, mcpWrite, live, chat.pool)
	bindMailFollowTool(chat.toolHandles.MailFollow, chat)
	skillsWrite := buildSkillsWriteProvider(chat.cfg, chat.pool, skillLoaders, chat.sandboxRouter)
	// The plugin board's backend is the chat's too: one implementation behind both surfaces.
	var invalidateSkills func()
	if skillLoaders != nil {
		invalidateSkills = skillLoaders.invalidateAll
	}
	var pluginBoard agui.PluginsProvider
	if backend := buildPluginBackend(chat.cfg, chat.pool, live, execPreparer(chat.cfg), chat.sandboxRouter, invalidateSkills); backend != nil {
		pluginBoard = backend
		// Bound before the server serves, so before any turn reads it.
		if chat.toolHandles.Pack != nil {
			chat.toolHandles.Pack.Backend = backend
		}
	}
	if mcpWrite != nil || skillsWrite != nil || pluginBoard != nil {
		aguiServer.SetGovernanceWriteProviders(agui.GovernanceWriteProviders{MCP: mcpWrite, Skills: skillsWrite, Plugins: pluginBoard})
	}
	return aguiServer, runRegistry
}

// aguiServerConfig is the agui.ServerConfig the daemon's config resolves to. The readiness
// probes come in built, because serveReadinessProbes needs the whole chatEnv.
func aguiServerConfig(cfg *config.Config, scheduler *cron.Scheduler, readinessState *readiness.Snapshot, probes []agui.ReadinessProbe) agui.ServerConfig {
	return agui.ServerConfig{
		BufferCap:       cfg.AGUIBufferCap,
		SSEHeartbeatSec: cfg.AGUISSEHeartbeatSec,
		// Detached-run knobs (fix-plan 1.3 Tier B, amendment #90), resolved like
		// SSEHeartbeatSec; the registry construction in wireAGUIServer is what activates them.
		RunDetach:          cfg.AGUIRun.Detach,
		RunBufferEvents:    cfg.AGUIRun.BufferEvents,
		RunLingerSec:       cfg.AGUIRun.LingerSec,
		RunMaxWallclockSec: cfg.AGUIRun.MaxWallclockSec,
		RunMaxLive:         cfg.AGUIRun.MaxLive,
		ReadinessState:     readinessState,
		PoliciesEnforced:   cfg.Profile.Strict(),
		GrantsApplied:      gateway.GrantsApply(cfg.Profile),
		HealthDetails: func() map[string]any {
			// WEB-04/D-07: the read-only health panel reads bind + build from this
			// EXISTING /healthz body — no new backend endpoint. Both are non-secret
			// (a bind address and build provenance, not a DSN/credential).
			buildVersion, buildCommit, buildDate := buildInfo()
			details := map[string]any{
				"bind_address":  cfg.AGUIBind,
				"build_version": buildVersion,
			}
			if buildCommit != "" {
				details["build_commit"] = buildCommit
			}
			if buildDate != "" {
				details["build_date"] = buildDate
			}
			last := scheduler.LastTick()
			if last.IsZero() {
				details["scheduler_last_tick"] = ""
			} else {
				details["scheduler_last_tick"] = last.Format(time.RFC3339)
			}
			return details
		},
		// /readyz reflects the daemon's REQUIRED backends (O-05/AP-14): Postgres (the
		// open pool) and memory. When any required dep is unreachable /readyz answers
		// 503 so an orchestrator stops routing to this instance; /healthz stays cheap
		// process liveness.
		ReadinessProbes: probes,
	}
}

// serveReadinessProbes builds the /readyz probe set over the daemon's required
// backends (O-05/AP-14): Postgres (the open pool's Ping), memory (a functional
// search through the mounted MCP), and the per-identity sandbox (a real box
// resolve — it is where every tool now runs). The shared global deadline in the
// agui handler bounds them. A dependency handle that is absent (nil pool) is
// omitted rather than reported as a false failure.
func serveReadinessProbes(chat *chatEnv) []agui.ReadinessProbe {
	probes := make([]agui.ReadinessProbe, 0, 3)
	if chat.pool != nil {
		probes = append(probes, agui.ReadinessProbe{
			Name:  "postgres",
			Code:  readiness.CodePostgresUnavailable,
			Check: func(ctx context.Context) error { return chat.pool.Ping(ctx) },
		})
	}
	var identities memoryIdentityLister
	if chat.pool != nil {
		identities = identity.New(chat.pool)
	}
	if probe, required := memoryReadinessProbe(chat, identities); required {
		probes = append(probes, probe)
	}
	if probe, required := sandboxReadinessProbe(chat); required {
		probes = append(probes, probe)
	}
	return probes
}
