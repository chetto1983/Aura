package runner

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/prompt"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/messagedrafts"
)

// runner_deps.go carries the Runner's constructor surface — Deps, ResumeHook, and
// New() — split out of runner.go on the 52-05 refactor-on-touch touch (600-LOC
// ceiling: runner.go was at 596/600 before this plan even added its own line,
// per 52-04-SUMMARY.md's own headroom note). Nothing here changes behavior; it is
// a pure file move. The Runner TYPE itself stays in runner.go beside Turn/runTurn,
// since New()'s only job is to build one.

// defaultTitleTimeout bounds the best-effort auto-title LLM call (D-A5-01); it
// outlives the turn ctx (WithoutCancel) but is never unbounded.
const defaultTitleTimeout = 30 * time.Second

// defaultTeacherTimeout bounds the background teacher the same way, one value for every
// route (turn recall, amendment 2026-10-07). It is a candidate: how long the teacher takes
// unbounded has not been measured yet.
const defaultTeacherTimeout = 30 * time.Second

// backgroundWriteTimeout bounds a background worker's write of its result. The write is
// detached from the worker's LLM bound, so a provider timeout cannot cancel it.
const backgroundWriteTimeout = 5 * time.Second

// defaultStopTimeout bounds the Runner.Stop wg.Wait() drain so a hung title worker
// cannot wedge shutdown forever.
const defaultStopTimeout = 10 * time.Second

const defaultMemoryCaptureFlushTimeout = 20 * time.Second

// Deps are the Runner's constructor inputs: the three consumer-side Stores (narrow
// interfaces, D-A2-02), the LLM client + tool registry the fresh per-round LlmAgent
// is built from (D-A1-05/Pattern-4), the llm.Config (model + L2 context window
// inputs), and the bounded worker timeouts.
type Deps struct {
	Conv            ConversationStore
	Pause           PauseStore
	ApprovalExpiry  ApprovalExpiryStore
	Identity        IdentityStore
	CacheMetrics    CacheMetricStore
	ToolInvocations ToolInvocationStore
	MemoryContext   MemoryContextProvider
	// MemoryCaptureQueue is the one process-lifetime direct-evidence writer built
	// and owned by the composition root. Nil keeps automatic capture disabled.
	MemoryCaptureQueue *MemoryCaptureQueue
	// MemoryCaptureFlushTimeout bounds the terminal durability barrier.
	MemoryCaptureFlushTimeout time.Duration
	// ConversationProjector receives post-commit eligible-turn offers. It is
	// fail-soft because PostgreSQL remains the conversation authority.
	ConversationProjector *ConversationProjector
	// ReasoningGraphSink receives one provider-authorized trace after its source turn commits.
	ReasoningGraphSink ReasoningGraphSink
	// ReasoningDeletion removes the complete derived graph during source deletion.
	ReasoningDeletion ReasoningDeletionStore
	// TurnDecisions persists how each dispatched user turn's effort was decided (migration
	// 0137). nil leaves the decision in the turn's log line only.
	TurnDecisions TurnDecisionStore
	// TurnRecall reads the identity's past turns for the effort decision and the tool
	// preload. nil reads every turn from seeds alone.
	TurnRecall TurnRecallStore
	// ResumeCommitter is the cross-store HITL-durability seam (D-03/D-05). The
	// composition root injects a pool-owning *PoolResumeCommitter so single/batch resume
	// and pause exposure each commit in ONE db.WithTx; nil => New defaults to the
	// pool-less splitResumeCommitter (unit tests, cache_audit) with no code change.
	ResumeCommitter ResumeCommitter
	// ToolApprovals is the record store of the calls a park round parked. A Runner given it
	// needs a ResumeCommitter that holds the same store (HasToolApprovals), and such a
	// committer needs it: New refuses either half alone.
	ToolApprovals ToolApprovalStore
	// Paths reads where a parked turn stands on its path; New refuses ToolApprovals without
	// it. The composition root passes the conversation store.
	Paths         PathReader
	MessageDrafts *messagedrafts.Store
	// MessageTasks settles the message task a scheduled draft's review answers. Nil leaves
	// a scheduled review unavailable.
	MessageTasks ScheduledMessageTasks
	Client       llm.Client
	// Runtime is the hot primary-route source shared by interactive turns and the
	// daemon's resident workers. nil preserves hand-built callers by wrapping Client/LLM.
	Runtime *llm.Runtime
	// IdentityLLM resolves each turn's credential from the identity that owns the
	// conversation, so an identity with no key is refused rather than billed to the
	// deployment key and one with no credit is refused before the network (CRED-05/
	// CRED-07, D-11). *IdentityLLMResolver satisfies it. nil is for deployments with no
	// key store — the CLI REPL and unit tests — and nothing else: once it is injected,
	// a turn can no longer reach the process-wide client.
	IdentityLLM identityLLMSnapshotter
	Registry    *tools.Registry
	// Timezone is the DEPLOYMENT fallback zone; an identity's own profile wins. Empty means
	// the process zone. See internal/agent/tools/clock.go for why UTC is not neutral.
	Timezone string
	// Profiles serves the operator profile from Postgres (migration 0097): the clock zone
	// and the deterministic block that rides messages[1]. Optional -- without it the
	// deployment zone applies and no profile block is rendered.
	Profiles ProfileProvider
	LLM      llm.Config
	// Breaker is the SHARED process-lifetime LLM circuit breaker (B-05). The
	// composition root may inject one; nil => New mints the default. It is threaded
	// into every per-turn agent so a provider outage trips cross-turn protection.
	Breaker    *llm.Breaker
	RunDir     string
	PreviewCap int
	HistoryCap int
	EvictAfter int // AURA_CONTEXT_TOOL_EVICT_AFTER_TURNS — L1 eviction age
	// CompactionEnabled turns on L2.4 LLM compaction in the context ladder
	// (AURA_CONTEXT_COMPACTION_ENABLED). CompactionModel overrides the summarizer model
	// (AURA_CONTEXT_COMPACTION_MODEL); empty selects the snapshotted main chat model.
	CompactionEnabled bool
	CompactionModel   string
	// MemoryPreloadEnabled turns on the proactive per-message memory preload
	// (AURA_MEMORY_PRELOAD_ENABLED): a memory_search over the current user text injected
	// alongside the always-on digest. Default off — it adds an MCP round-trip per turn.
	MemoryPreloadEnabled bool
	Workspace            string // shell workspace announced per turn (#52/D-41); "" → the process cwd
	TitleTimeout         time.Duration
	TeacherTimeout       time.Duration
	StopTimeout          time.Duration
	// ReasoningPersistMaxRunes caps the display-only CoT accumulated per turn and
	// persisted onto conversation_turns.reasoning (amendment #91 / fix-plan 1.12,
	// AURA_REASONING_PERSIST_MAX_RUNES — the composition root passes the resolved
	// knob). <=0 disables persistence entirely, which is also the hand-built-Deps
	// zero value, so tests opt in explicitly.
	ReasoningPersistMaxRunes int
	// AlwaysBlock renders the messages[1] always-on skill block per turn from current
	// loader state (D-07). The composition root wires it over skills.RenderAlwaysBlock
	// + the live loader; nil means no skills are wired (the block is empty). Rebuilt
	// every turn so a skill add/remove changes messages[1] without busting messages[0].
	//
	// It takes the turn's context because the block is per IDENTITY since amendment #214:
	// the composition root reads identityctx off it and renders that identity's own
	// always-on skills beside the deployment's. A context with no identity renders the
	// deployment's alone, which is the pre-#214 block byte for byte.
	AlwaysBlock func(context.Context) string
	ResumeHook  ResumeHook
	// ApprovalChallenges finds the gateway challenge behind a relayed gateway_approval pause,
	// so the saved pause carries the server's target and withheld call id, never the model's
	// (spec 2026-10-12). The composition root wires the gateway's ApprovalChallengeDetails;
	// nil finds nothing, and the pause keeps neither field.
	ApprovalChallenges ApprovalChallengeLookup
	// Embedder wires the local embedding-based reasoning-tier classifier into
	// each per-turn agent. nil => an adaptive turn is decided static low, and a dispatched
	// one is labelled by the background teacher. The composition root passes
	// the daemon's document query route (embeddings.Route, its key read per call from the settings).
	Embedder prompt.Embedder
	// HookManager is the optional agent extension surface. nil keeps the agent's
	// hook calls as no-ops; production may inject command hooks here.
	HookManager *agent.HookManager
	// VerificationStore is the process-wide verification evidence ledger (it holds the
	// pgxpool, so it is built ONCE at the composition root, never per turn). The runner
	// derives the per-turn read and write halves from it (runner_verification.go). nil —
	// which agent.NewEvidenceStore returns for a nil pool — disables the verify-on-stop
	// gate entirely rather than degrading to a panic.
	VerificationStore *agent.EvidenceStore
	// VerificationDetector resolves the per-identity project detector the gate's read half
	// and the hook's write half both consult. It is process-wide (it memoizes box probes),
	// so the composition root builds it ONCE beside VerificationStore. nil disables the
	// verify-on-stop gate: a detector that recognises nothing leaves the gate with nothing
	// to say, so paying for a ledger read at every voluntary termination would be waste.
	VerificationDetector ProjectDetectorSource
	// Gateway is the Phase-35 policy PEP (GATE-01) injected into every per-turn agent.
	// The runner is the INTERACTIVE composition root, so it marks its turn ctx with a
	// live responder (gateway.WithResponder) — under a strict profile a mutating
	// GateRecommended call routes to an approval pause here, never a headless deny. nil
	// is an Allow no-op (dev-parity).
	Gateway *gateway.Gateway
	// ShareRevoker is the D-15 consumer-declared seam (runner_delete.go step 4.5): the
	// composition root injects the live *share.Service, structurally satisfying the
	// interface with no internal/share import here. nil => share was never mounted in this
	// deployment, and step 4.5 is a silent skip (not a panic).
	ShareRevoker ShareRevoker
	// Steer is the shared process-wide mid-turn steer inbox (amendment #132,
	// AURA_AGUI_RUN_STEER, D-01/D-12). The composition root constructs ONE
	// *steer.PostgresStore and injects it here AND into agui.Server
	// (SetSteerInbox) so a push and a drain never disagree about which queue
	// they mean (T-52-31). Typed as agent.SteerInbox (Drain-only), not the
	// concrete store: the composition root does the nil-safe box-into-interface
	// conversion ONCE (cmd/aura/chat_boot.go's steerInboxOrNil, Phase 51 plan 02)
	// before assigning here, avoiding the classic Go nil-interface trap a
	// concrete-typed field would invite at every later read. nil means the flag
	// is off: buildAgent's r.steer stays nil and the per-turn agent's drain is a
	// total no-op, exactly like a nil gateway means Allow.
	Steer agent.SteerInbox
	// SteerHold is the same store as Steer, seen as what holds a steer behind an open parked turn
	// (D24) and releases it when the turn closes. nil with steering off; SteerHolderOrNil boxes it.
	SteerHold SteerHolder
	// BackgroundCalls is the process-wide registry a tool call still running after its
	// window moves to (prd.md §15). Only interactive turns get it: their conversation is
	// what the completion wakes. nil keeps every call in its turn.
	BackgroundCalls *tools.BackgroundCalls
}

// ResumeHook is called after a paused ask_user response is persisted and before
// the runner resumes the pending turn.
type ResumeHook func(ctx context.Context, pending askuser.Pending, resp ResponseInput) error

// ApprovalChallengeLookup returns the target a tool described for a withheld call and that
// call's tool_call_id, from the challenge the gateway issued under exactly this conversation,
// tool and argument fingerprint; ok is false when there is none.
type ApprovalChallengeLookup func(conversationID, tool, argsFingerprint string) (target, toolCallID string, ok bool)

// New builds a Runner over the supplied dependencies, applying the timeout
// defaults when a caller leaves them zero.
func New(d Deps) *Runner {
	titleTimeout := d.TitleTimeout
	if titleTimeout <= 0 {
		titleTimeout = defaultTitleTimeout
	}
	teacherTimeout := d.TeacherTimeout
	if teacherTimeout <= 0 {
		teacherTimeout = defaultTeacherTimeout
	}
	stopTimeout := d.StopTimeout
	if stopTimeout <= 0 {
		stopTimeout = defaultStopTimeout
	}
	memoryCaptureFlushTimeout := d.MemoryCaptureFlushTimeout
	if memoryCaptureFlushTimeout <= 0 {
		memoryCaptureFlushTimeout = defaultMemoryCaptureFlushTimeout
	}
	// The workspace announced to the model (#52/D-41) is where its shell starts:
	// shell_exec with an empty WorkspaceRoot runs in the Aura process's cwd, so the
	// hint mirrors exactly that (Claude-Code parity: the harness tells the model its
	// working directory). Best-effort — "" omits the hint, never fatal.
	workspace := d.Workspace
	if workspace == "" {
		if wd, err := os.Getwd(); err == nil {
			workspace = filepath.ToSlash(wd)
		}
	}
	runtime := d.Runtime
	if runtime == nil {
		runtime = llm.NewRuntime(d.Client, d.LLM)
	}
	// Build the static curated-seed reasoning classifier once so its anchors are
	// amortized across every turn.
	classifier := prompt.NewReasoningClassifier(d.Embedder)
	// Wire the SAME embedder into the tool_search ranker (08.2-03): free-text
	// tool_search ranks deferred tools by embedding cosine, so the embed sidecar is a
	// HARD dependency for tool_search (Req-6). The reasoning classifier keeps a SOFT
	// static-low fallback (risk #9) — the hard-dep is tool_search-only. A non-fatal
	// boot health-check logs an unreachable sidecar but never fails boot, so an
	// MCP-free `aura chat` is not coupled to embed availability (Open-Q #2).
	r := &Runner{
		Conv:                      d.Conv,
		pause:                     d.Pause,
		messageDrafts:             d.MessageDrafts,
		messageTasks:              d.MessageTasks,
		approvalExpiry:            d.ApprovalExpiry,
		identity:                  d.Identity,
		cacheMetrics:              d.CacheMetrics,
		toolInvocations:           d.ToolInvocations,
		memoryContext:             d.MemoryContext,
		memoryCaptures:            d.MemoryCaptureQueue,
		memoryCaptureFlushTimeout: memoryCaptureFlushTimeout,
		conversationProjector:     d.ConversationProjector,
		reasoningGraphSink:        d.ReasoningGraphSink,
		reasoningDeletion:         d.ReasoningDeletion,
		turnDecisions:             d.TurnDecisions,
		turnRecall:                d.TurnRecall,
		runtime:                   runtime,
		identityLLM:               d.IdentityLLM,
		registry:                  d.Registry,
		location:                  tools.LocationOrUTC(d.Timezone),
		profiles:                  d.Profiles,
		runDir:                    d.RunDir,
		previewCap:                d.PreviewCap,
		historyCap:                d.HistoryCap,
		evictAfter:                d.EvictAfter,
		compactionEnabled:         d.CompactionEnabled,
		compactionModel:           d.CompactionModel,
		memoryPreloadEnabled:      d.MemoryPreloadEnabled,
		workspace:                 workspace,
		reasoningPersistMaxRunes:  d.ReasoningPersistMaxRunes,
		gatewayOwnsToolStarts:     d.Gateway.OwnsToolStartRows(),
		titleTimeout:              titleTimeout,
		teacherTimeout:            teacherTimeout,
		stopTimeout:               stopTimeout,
		resumeHook:                d.ResumeHook,
		approvalChallenges:        d.ApprovalChallenges,
		hookManager:               d.HookManager,
		verificationStore:         d.VerificationStore,
		verificationDetector:      d.VerificationDetector,
		alwaysBlock:               d.AlwaysBlock,
		classifier:                classifier,
		breaker:                   d.Breaker,
		gateway:                   d.Gateway,
		shareRevoker:              d.ShareRevoker,
		resumeCommitter:           d.ResumeCommitter,
		toolApprovals:             d.ToolApprovals,
		paths:                     d.Paths,
		steer:                     d.Steer,
		steerHold:                 d.SteerHold,
		backgroundCalls:           d.BackgroundCalls,
		// stopDone starts nil: the first waitWorkers arms the wg-drain waiter, and each
		// clean drain resets it to nil so a later Stop re-arms (WR-02).
	}
	// Default to the pool-less split committer when the composition root injected none
	// (D-03): pool-owning callers pass a *PoolResumeCommitter for atomic cross-store
	// resume/pause; unit tests + cache_audit get the non-atomic fallback for free.
	if r.resumeCommitter == nil {
		r.resumeCommitter = newSplitResumeCommitter(d.Conv, d.Pause)
	}
	if d.ToolApprovals != nil && !r.resumeCommitter.HasToolApprovals() {
		panic("runner: Deps.ToolApprovals needs a ResumeCommitter wired with SetToolApprovals")
	}
	// A committer that writes records needs a Runner that reads them: a cancel without them
	// closes no parked turn, and the bulk resolve after it fails on migration 0160's trigger.
	if d.ToolApprovals == nil && r.resumeCommitter.HasToolApprovals() {
		panic("runner: a ResumeCommitter wired with SetToolApprovals needs Deps.ToolApprovals")
	}
	// Every predicate over an open parked turn reads its place on the path.
	if d.ToolApprovals != nil && d.Paths == nil {
		panic("runner: Deps.ToolApprovals needs Deps.Paths")
	}
	// One process-lifetime breaker shared by every per-turn agent (B-05). A provider
	// outage trips it once and short-circuits subsequent turns until cooldown — the
	// per-turn breaker reset on each rebuild and never opened across turns.
	if r.breaker == nil {
		r.breaker = llm.NewDefaultBreaker()
	}
	return r
}
