package agui

import (
	"context"
	"errors"
	"iter"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/browsercontrol"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/mcp"
	runtimereadiness "github.com/chetto1983/aura/internal/readiness"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/whatsappbridge"
	"golang.org/x/sync/singleflight"
)

// maxRunBodyBytes caps the POST /agent/run request body (Tampering/DoS guard,
// T-12-12). The RunAgentInput payload is small (a thread id + a short message
// history); 1 MiB is generous headroom while bounding a hostile body before it
// reaches the SDK decoder.
const maxRunBodyBytes = 1 << 20

var errUnsupportedUserMessageContent = errors.New("agui: last user message content must be a non-empty string; multimodal input is not supported on this endpoint")

// ServerConfig carries the AG-UI server knobs the daemon resolves from config
// (AURA_AGUI_*). BufferCap is the cap of the per-connection SSE
// pump channel (drop-on-full, never block the Loop, T-12-09). A non-positive
// BufferCap falls back to the fanout default. SSEHeartbeatSec is the idle SSE-comment
// keepalive interval in seconds (fix-plan 1.3 Tier A, AURA_AGUI_SSE_HEARTBEAT_SEC);
// unlike BufferCap, <=0 DISABLES the heartbeat entirely rather than falling back to a
// default — see heartbeatIntervalFromConfig (server_sse.go).
// ReadinessProbes are the required-dependency checks /readyz runs (O-05/AP-14):
// /healthz stays a cheap LIVENESS check, /readyz reflects whether the required
// backends (Postgres + memory) are reachable. An empty list reports ready (the
// daemon was started without gated deps).
type ServerConfig struct {
	BufferCap       int
	SSEHeartbeatSec int
	HealthCheck     func(context.Context) error
	HealthDetails   func() map[string]any
	ReadinessProbes []ReadinessProbe
	ReadinessState  *runtimereadiness.Snapshot
	// SharePublicEnabled is the WEBSHARE-02/03 org kill-switch (AURA_SHARE_PUBLIC_ENABLED,
	// config.ShareConfig.PublicEnabled) re-checked INSIDE handleShareCreate (share_api.go,
	// plan 37F-10) — the R-08 gate that survives loopback dev, where RequireCapability
	// (auth.go:282) returns `next` unchanged because SecretConfigured is false. Default false
	// (fail-closed): a zero-value ServerConfig must never allow a public mint.
	SharePublicEnabled bool
	// PoliciesEnforced is the deployment profile's Strict(): under dev and local_trusted
	// gateway.Decide reads no tool policy and no standing grant. GrantsApplied is narrower
	// (gateway.GrantsApply): server_production refuses a gated call before any grant is read.
	// GET /api/me reports both, and the cockpit says what is saved but not applied.
	PoliciesEnforced bool
	GrantsApplied    bool
	// Detached-run knobs (fix-plan 1.3 Tier B, AURA_AGUI_RUN_*): RunDetach gates the
	// context.WithoutCancel producer path (default false = today's request-scoped
	// runs); the ints size the RunRegistry via NewRunRegistry (runregistry.go), where
	// non-positive values fall back to the design defaults (2048/180s/3600s/16) —
	// the bufferCap convention, not the heartbeat's <=0-disables.
	RunDetach          bool
	RunBufferEvents    int
	RunLingerSec       int
	RunMaxWallclockSec int
	RunMaxLive         int
}

// Runner is the narrow agent-driver surface the server consumes (D-A2-02; *runner.Runner
// satisfies it implicitly). Turn drives one round over a thread and yields the agent
// Event stream; SubmitAnswers resolves protocol-native HITL resume entries (resolved→accept,
// cancelled→cancel) before the Turn. Declared consumer-side so the server depends only on
// the two methods it calls, not the whole Runner — and so unit tests pass scripted fakes.
type Runner interface {
	Turn(ctx context.Context, convID string, userMsg *string) iter.Seq2[*agent.Event, error]
	ValidateResumeAnswers(ctx context.Context, answers map[string]runner.ResponseInput) error
	SubmitAnswers(ctx context.Context, answers map[string]runner.ResponseInput) (int, error)
	// SubmitAnswer resolves ONE pause and returns the runner's ResolveDirective — the
	// continue-vs-outcome decision the approval center renders instead of re-deriving it
	// client-side (Phase A: one resolver, transports only render). SubmitAnswers stays for the
	// protocol-native Resume[] path, which resolves a whole map at once and needs no directive.
	SubmitAnswer(ctx context.Context, token string, resp runner.ResponseInput) (runner.ResolveDirective, error)
	NewConversation(ctx context.Context) (string, error)
	// TurnBranch is the D-09 / CHAT-05 re-run-from-a-point: it drives a fresh agent
	// round over the SELECTED branch path (leafSeq) with no fresh user message — the
	// branch's turns were already persisted by ForkBranch. *runner.Runner satisfies it.
	TurnBranch(ctx context.Context, convID string, leafSeq int) iter.Seq2[*agent.Event, error]
	// DeleteConversationLifecycle is the single owner-scoped conversation-delete entry point
	// (MUSR-05 / D-22): it cancels active work, expires pauses, evicts session tools,
	// terminates background jobs, THEN deletes persistence — returning rows-affected (0 = not
	// owned → 403/404) so the DELETE route never performs a raw store delete. *runner.Runner
	// satisfies it.
	DeleteConversationLifecycle(ctx context.Context, identityID, convID string) (int64, error)
	parkedTurnCloser
	// TryLockThread takes a conversation's run lock without blocking; a host answers 409 or
	// defers when it is held.
	TryLockThread(ctx context.Context, threadID string) (func(), bool)
}

// ApprovalStore is the narrow cross-thread HITL-read surface the approval center
// consumes (APRV-01 / D-04; *askuser.Store satisfies it implicitly). ListPendingAll
// aggregates every still-pending pause across ALL conversations in total order
// (priority DESC, created_at ASC, token ASC). Declared consumer-side so the server
// depends only on the one method the approvals read calls — the three-action resolve
// goes through the Runner (SubmitAnswers), not this store. A Server with no
// ApprovalStore wired answers the approvals routes 503 (the read is optional wiring;
// the daemon composition root sets it via SetApprovalStore).
type ApprovalStore interface {
	ListPendingAll(ctx context.Context, limit int) ([]askuser.Pending, error)
	// Phase 36 (MUSR-01 / D-06) owner-scoped surface: ListPendingAllForIdentity is the
	// principal-scoped approval queue; GetByTokenForIdentity is the ownership gate the
	// resolve handler consults (a hit ⇒ owned, proceed; a miss ⇒ 404). The unscoped
	// GetByToken that used to sit here for the 403-vs-404 split is gone with migration
	// 0089: no read can see another identity's pause, so the probe could only ever miss.
	ListPendingAllForIdentity(ctx context.Context, identityID string, limit int) ([]askuser.Pending, error)
	GetByTokenForIdentity(ctx context.Context, token, identityID string) (askuser.Pending, error)
	// ListClosedToolApprovalCallsForIdentity names the parked calls of one conversation that ended
	// without completing, which the thread snapshot replays with that end (spec 2026-10-12).
	ListClosedToolApprovalCallsForIdentity(ctx context.Context, conversationID, identityID string) ([]askuser.ClosedCall, error)
}

// Server is the minimal AG-UI HTTP gateway (Slice 8b): POST /agent/run streams a
// translated agent turn as SSE, GET /threads/{id}/messages returns the persisted
// history as a MESSAGES_SNAPSHOT JSON body. It is the thinnest glue over EXISTING
// seams — the narrow Runner + ConversationStore, the translator, and the SDK SSE
// writer. The bind is hardcoded loopback by the daemon (auth deferred this phase,
// amendment #35); the loopback bind IS the compensating control (T-12-08).
type Server struct {
	run             Runner
	conv            ConversationStore
	toolInvocations ToolInvocationReader
	operations      idempotency.Registry
	// idempotencySecretKey hides a password or a client secret in its operation's fingerprint (A9).
	idempotencySecretKey []byte
	approvals            ApprovalStore
	toolApprovalCalls    ToolApprovalCalls
	// approvalGrants serves the durable "always approve" grants (amendment #127). nil ⇒ the
	// grant routes answer 503, exactly like the pending read without an ApprovalStore.
	approvalGrants approvalGrantStore
	// approvalPolicies serves the per-identity ask/deny policies (prd.md §5, 2026-10-09).
	// nil ⇒ the policy routes answer 503.
	approvalPolicies approvalPolicyStore
	// policyTools lists the tools a policy can name (approval_policies_tools.go); nil ⇒ 503.
	policyTools policyToolLister
	// board serves the work board (board_api.go); nil ⇒ its routes answer 503.
	board boardStore
	// activity serves the Activity panel (activity_api.go); nil ⇒ its route answers 503.
	activity activityReader
	// mailFollows serves the panel's mail follow-ups (mail_follows_api.go); nil ⇒ 503.
	mailFollows mailFollows
	memoryTidy  memoryTidyService
	quietHours  quietHoursService
	proposals   proposalsService
	// push turns the person's devices on and off (push_api.go); nil ⇒ its routes answer 503.
	push pushService
	// background holds what a request leaves running: a device's welcome (push_api.go) and the wait
	// to continue an answered conversation (approval_continue.go). answered is each conversation's
	// last answer, an *answered by threadKey.
	background        sync.WaitGroup
	answered          sync.Map
	documents         documentsStore
	documentsTrash    documentsTrash
	documentPreviews  documentPreviewer
	documentIngestion documentIngestionReader
	assets            AssetService
	ownerExports      ExportDestination
	// share is the WEBSHARE-02/03 share-lifecycle API (plan 37F-10) the share route
	// handlers call; nil until SetShareService wires it (D-A2-02 narrow seam).
	share            ShareService
	files            FileBrowser
	fileAssets       FileAssetLookup
	fileObjects      FileObjectOpener
	fileWrites       FileObjectWriter
	fileOps          FileOperations
	images           ImageFetcher
	data             DataFetcher
	graph            GraphView
	governance       GovernanceProviders
	toolStanding     ToolStanding
	messageCanceller ScheduledMessageCanceller
	approvalExpirer  ApprovalPauseExpirer
	governanceWrite  GovernanceWriteProviders
	mcpAuth          MCPAuthorizationProvider
	settings         settingsStore
	embeddingRoutes  EmbeddingRoutes // nil until SetEmbeddingRoutes (settings_embedding_route.go)
	llmRoutes        llmRouteStore
	llmRouteReloader llmRouteReloader
	// modelCatalog overrides the outbound GET /models probe (settings_llm_models.go).
	// Nil in production: the handler builds its own client.
	modelCatalog    modelCatalogFetcher
	mediaCatalog    MediaCatalogLister
	modalityCatalog ModalityCatalogLister
	decideSidecar   bool // a local decision sidecar was installed (SetDecideLocalSidecar)
	// studio serves the cockpit Studio's generation and history routes (studio_api.go); nil
	// until SetStudio, and those routes then answer 503. studioLibrary serves the pickers'
	// library route the same way, on its own because it needs no media provider.
	studio        StudioBackend
	studioLibrary StudioLibrary
	settingsMu    sync.Mutex
	audit         auditReader
	idAdmin       identityAdmin
	// credit bundles the CRED-03/CRED-06/CRED-09 credit-cap read/write dependencies
	// (credit_api.go) in one field rather than four, wired by SetCreditAPI; nil until
	// wired, matching audit's own 503-until-wired precedent.
	credit *creditPorts
	// keyMinter mints the deployment's OpenRouter keys; nil until SetOpenRouterKeys
	// (openrouter_reconcile.go).
	keyMinter *IdentityKeyMinter
	// idRemover/idRemovalGroup back the RBAC-05 identity-removal route
	// (deprovision_route.go), wired by SetIdentityRemover; idRemovalGroup coalesces
	// two concurrent removals of the SAME identity into one saga run (singleflight,
	// already used elsewhere in this repo: internal/mcp/oauth_tokensource.go,
	// internal/skills/catalog_search.go).
	idRemover       identityRemover
	idRemovalGroup  singleflight.Group
	identityChanged func()
	remoteAccess    RemoteAccessService
	// spendOverview bundles plan 02-09's account-wide reconciliation ports
	// (spend_overview_api.go), wired by SetSpendOverview; nil until wired, matching the
	// credit/audit 503-until-wired precedent.
	spendOverview    *spendOverviewPorts
	telegramProbe    TelegramBotProbe
	chatGPTPlan      ChatGPTPlanService
	chatGPTBrowser   ChatGPTBrowserLogin
	telegram         *telegramChannelPorts  // nil until SetTelegramActivator
	telegramLinks    TelegramAccountLinks   // nil until SetTelegramAccountLinks
	restartTrigger   func()                 // nil until SetRestartTrigger (restart_api.go)
	sidecars         func() []SidecarStatus // nil until SetSidecars (sidecars_api.go)
	modules          ModuleSwitch           // nil until SetModules (modules_api.go)
	onboarding       OnboardingService
	onboardingStatus OnboardingStatusSource
	// profiles is the operator profile read/write model (profile_api.go). The onboarding
	// seed writes it once; this is how it gets edited afterwards.
	profiles        ProfileEditor
	bootstrap       BootstrapService
	passwordReset   *PasswordResetService
	accountState    accountStateReader
	passwordChanger PasswordChanger
	idgen           IDGenerator
	// WhatsApp tenant gateway client. The proxy injects the authenticated principal as
	// X-Tenant-ID; an unconfigured client leaves the routes at 503.
	whatsappBridge whatsappbridge.Client
	// hostUpdateDir is the directory shared with the appliance's host updater
	// (system_update_api.go); hostUpdateNow is its clock.
	hostUpdateDir string
	hostUpdateNow func() time.Time
	// providerApps is the admin-set OAuth client per managed mail provider (mail_provider_apps_api.go).
	providerApps providerAppStore
	// goferApps hands each saved provider app to Gofer; nil without AURA_GOFER_ADMIN_SECRET.
	goferApps goferProviderApps
	// runs is the detached-run session registry (fix-plan 1.3 Tier B). Nil = flag
	// off (AURA_AGUI_RUN_DETACH unset/false) = today's request-scoped run path and
	// hidden resume/cancel routes; wired via SetRunRegistry only when the flag is on.
	runs *RunRegistry
	// steer is the shared process-wide mid-turn steer inbox (amendment #132,
	// AURA_AGUI_RUN_STEER). Nil = flag off (D-12's explicit rollback) = the
	// steer route hides itself (404), exactly like a nil runs registry hides
	// resume/cancel; wired via SetSteerInbox only when the flag is on. The SAME
	// *steer.PostgresStore instance is also injected into runner.Deps.Steer and
	// telegram.Deps.Steer — one backend, multiple consumers (T-52-31).
	//
	// steerPusher (not the concrete *steer.PostgresStore) so this package can be
	// unit-tested with a lightweight fake Push, never a live Postgres connection —
	// mirrors the SAME tool-package-interface-seam idiom SteerInbox
	// (internal/agent/llm_agent_steer.go) and ChannelDeliverer (internal/cron/deliver.go)
	// already use; *steer.PostgresStore satisfies it by construction (Phase 51 plan 02,
	// D-06).
	steer steerPusher

	cfg           ServerConfig
	readinessRuns readinessProbeCoordinator
	// probeTimeout bounds a single live MCP probe (GOV-01). Zero falls back to
	// defaultProbeTimeout (3s); tests shrink it to exercise the deadline-honoring path
	// quickly. Kept off the constructor so production uses the 3s default.
	probeTimeout time.Duration

	// heartbeatInterval is the resolved idle SSE-comment ticker period (fix-plan 1.3
	// Tier A), set at construction from cfg.SSEHeartbeatSec via heartbeatIntervalFromConfig
	// (server_sse.go). Zero disables the heartbeat (streamSSE allocates no ticker). Tests
	// override it directly for millisecond-granularity intervals — cfg.SSEHeartbeatSec is
	// seconds-only, mirroring the probeTimeout override seam above.
	heartbeatInterval time.Duration

	// stopping is cancelled by BeginShutdown (server_shutdown.go): an observer stream
	// ends on it, and a turn's stream cancels its turn. Set by NewServer.
	stopping    context.Context
	stopStreams context.CancelFunc

	// tts/stt are the 37C web-voice clients injected via SetVoice (D-13) as narrow
	// seams (voice_api.go) so the handlers unit-test with no network. A nil client ⇒
	// that capability is absent: its POST answers 503 and GET /api/voice/capabilities
	// reports it false (D-11). ttsMaxChars is the soft rune cap POST /api/tts truncates
	// to (AURA_TTS_MAX_CHARS, default 4096, 37C-02).
	tts         ttsSynthesizer
	stt         sttTranscriber
	ttsMaxChars int

	// reasoningCaps is the active model's advertised reasoning-effort set (37E / WEBMODEL-01,
	// D-13), wired via SetReasoningCapabilitySource at the composition root. Stage-2 of
	// handleRun's effort governance AND handleReasoningCapabilities both read it from its
	// in-memory TTL cache — never a per-turn fetch. Nil ⇒ Stage-2 is skipped (a syntactically
	// valid fixed level passes) and the endpoint returns the safe floor {auto,off} (never 503).
	// reasoningBackend is the non-secret UI label ("openrouter"|"llamacpp"|"") the endpoint
	// reports; it is injected alongside the source (llm.ReasoningTarget is known only at boot).
	reasoningCaps    llm.ReasoningCapabilitySource
	reasoningBackend string
	reasoningMu      sync.RWMutex

	// contextWindow is the active model's total context window (tokens), sourced from
	// llm.Config.ContextWindow (AURA_MODEL_CONTEXT_WINDOW) and wired via SetContextWindow at
	// the composition root. GET /api/me reports it so the cockpit's context figures
	// use the LIVE window instead of falling back to its DeepSeek-V4 1M default
	// (footerMetrics.DEFAULT_CONTEXT_WINDOW). Zero until wired — the DTO then carries 0 and the
	// frontend keeps its own fallback.
	contextWindow   int
	contextWindowMu sync.RWMutex
	llmRuntime      *llm.Runtime

	// mcpViews holds the `ui://` documents mounted MCP servers served at boot, and
	// mcpSandboxOrigin is the DIFFERENT origin the cockpit must frame them from
	// (AURA_MCP_SANDBOX_ORIGIN). Both are wired by SetMCPViews; until then the view
	// route answers 503 — see mcp_views_api.go for why an unset or same-as-host
	// origin is a refusal rather than a degraded render.
	mcpViews         *mcp.ViewCatalog
	mcpSandboxOrigin string
	signInBrowser    SignInBrowser
	signInImages     SignInImages
	// mcpViewCaller runs the tools/call a rendered view asks for. Nil until wired;
	// the call route then answers 503, so a host that renders views but wired no
	// caller refuses the request instead of half-answering it.
	mcpViewCaller MCPViewToolCaller
	// crm runs the CRM surface's calls on the team CRM (crm_api.go). Nil until SetCRM; the CRM
	// routes then answer 503.
	crm CRMRecords
	// crmUpsert imports into the CRM through the CRM's REST upsert (crm_import_api.go).
	crmUpsert CRMUpserts
	// crmOptions reads and changes a choice field's options, the stages among them (crm_settings_api.go).
	crmOptions CRMOptionSettings
	// crmFields reads and changes an entity's custom fields (crm_settings_api.go).
	crmFields CRMFieldSettings
	// crmMedia opens the files a CRM rich text references (crm_media_api.go).
	crmMedia *crmMedia
	// addressBook reads the person's own contacts to import (crm_address_book_api.go).
	addressBook AddressBookSearch

	// swarmTranscripts is the SWARM-10 read surface (server_swarm_transcript.go)
	// over dumpTranscript's (internal/swarm) on-disk JSONL output. Nil until
	// SetSwarmTranscripts wires it (the daemon composition root, over
	// chat.cfg.RunDir); until then the transcript route hides itself (404),
	// mirroring SetGraphView's best-effort posture.
	swarmTranscripts swarmTranscriptReader
	jobs             jobControls
	jobZone          func(ctx context.Context, identityID string) *time.Location
	swarmWorkerIdle  time.Duration

	// browserRelay opens the in-box live-view relay (browser_live.go); nil answers 503.
	browserRelay   BrowserRelay
	browserViewers browserViewers
	// browserControl records which viewer drives each session (browser_control.go); nil
	// keeps the live view as it was and refuses nothing on the agent's side.
	browserControl *browsercontrol.Registry
	// browserPicture reads the chat card's picture (browser_picture.go); nil answers 503.
	browserPicture BrowserPicture
}

// NewServer builds the gateway over the supplied driver + store + config. The
// IDGenerator is the default uuid-v4 minter; tests inject a deterministic one via
// the exported field for stable frame ids. The cross-thread approval read store is
// wired separately via SetApprovalStore (optional, kept off the constructor so the
// existing NewServer callers/tests stay unchanged — D-A2-02 narrow seams).
func NewServer(run Runner, conv ConversationStore, cfg ServerConfig) *Server {
	stopping, stopStreams := context.WithCancel(context.Background())
	return &Server{
		run:               run,
		conv:              conv,
		idgen:             NewIDGenerator(),
		cfg:               cfg,
		heartbeatInterval: heartbeatIntervalFromConfig(cfg.SSEHeartbeatSec),
		stopping:          stopping,
		stopStreams:       stopStreams,
	}
}

func (s *Server) activeContextWindow() int {
	if s.llmRuntime != nil {
		return s.llmRuntime.Snapshot().Config.ContextWindow
	}
	s.contextWindowMu.RLock()
	defer s.contextWindowMu.RUnlock()
	return s.contextWindow
}

// parseEffortSymbol maps a Composer UI effort SYMBOL to the internal llm.ReasoningEffort,
// returning (effort, isFixed, ok). It is the WEBMODEL-03 no-bypass gate (T-37E-06-ENUM): the
// client sends ONLY one of the seven symbols, never a ReasoningConfig. "" and "auto" are valid
// with no override (isFixed=false → today's adaptive path, D-04); off/low/mid/high/extra/max are
// fixed levels — the UI symbols mid/extra/max translate to the internal medium/xhigh/max HERE —
// and anything else is ok=false so handleRun returns 400 (enum-injection rejected).
func parseEffortSymbol(symbol string) (effort llm.ReasoningEffort, isFixed, ok bool) {
	switch symbol {
	case "", "auto":
		return "", false, true
	case "off":
		return llm.ReasoningEffortNone, true, true
	case "low":
		return llm.ReasoningEffortLow, true, true
	case "mid":
		return llm.ReasoningEffortMedium, true, true
	case "high":
		return llm.ReasoningEffortHigh, true, true
	case "extra":
		return llm.ReasoningEffortXHigh, true, true
	case "max":
		return llm.ReasoningEffortMax, true, true
	default:
		return "", false, false
	}
}

// The routes (Mux) and /healthz live in server_routes.go, POST /agent/run in server_run.go with
// its detached twin (server_run_detach.go), and the per-connection SSE pump in server_sse.go.
