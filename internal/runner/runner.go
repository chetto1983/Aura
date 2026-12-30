package runner

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chetto1983/aura/internal/activesources"
	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/prompt"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/google/uuid"
)

// localIdentityName is the pre-Authula seeded identity. It remains only as a
// fallback for legacy databases that have no user identity yet.
const localIdentityName = "local"

// ErrThreadBusy reports that a caller tried, through a non-blocking channel such as AG-UI, to start a
// run in a conversation that has one, or that is being deleted. The cockpit shows its words.
var ErrThreadBusy = errors.New("conversation busy")

type threadLockHeldKey struct{}

// WithThreadLockHeld marks a context whose caller already owns the per-thread
// runner lock. It lets HTTP gateways reject busy threads up front without making
// Runner.Turn take the same lock twice.
func WithThreadLockHeld(ctx context.Context) context.Context {
	return context.WithValue(ctx, threadLockHeldKey{}, true)
}

func threadLockHeld(ctx context.Context) bool {
	held, _ := ctx.Value(threadLockHeldKey{}).(bool)
	return held
}

// Deps and New() live in runner_deps.go (52-05 refactor-on-touch
// split, 600-LOC ceiling).

// Runner is the orchestration layer (D-A1-01): it drives the agent turn-by-turn,
// persists each turn, is the SOLE writer of paused_states, resolves resumes as a
// FRESH agent.Run over rehydrated history (SC-4), and owns the auto-title
// WaitGroup. It is NOT an agent.Agent and does not collide with
// workflow.LoopAgent (AM-03). The exported Conv field lets the composition root /
// CLI read conversations directly (list/search/lifecycle) without re-plumbing the
// narrow interface; pause/title orchestration stays in the Runner.
type Runner struct {
	Conv                  ConversationStore
	pause                 PauseStore
	approvalExpiry        ApprovalExpiryStore
	identity              IdentityStore
	cacheMetrics          CacheMetricStore
	toolInvocations       ToolInvocationStore
	memoryContext         MemoryContextProvider
	conversationProjector *ConversationProjector
	memoryCaptures        *MemoryCaptureQueue
	reasoningGraphSink    ReasoningGraphSink
	reasoningDeletion     ReasoningDeletionStore
	turnDecisions         TurnDecisionStore
	turnRecall            TurnRecallStore
	resumeCommitter       ResumeCommitter // cross-store HITL-durability seam (D-03/D-05); split fallback when unset
	messageDrafts         *messagedrafts.Store
	messageTasks          ScheduledMessageTasks

	runtime *llm.Runtime
	// identityLLM resolves the turn identity's OWN credential (CRED-05/CRED-07). nil =>
	// the process-wide deployment snapshot, which is correct only where there is no key
	// store to resolve against (the CLI REPL, unit tests) — see turnLLMSnapshot.
	identityLLM identityLLMSnapshotter
	registry    *tools.Registry
	location    *time.Location
	profiles    ProfileProvider
	overheadFields
	breaker    *llm.Breaker // SHARED process-lifetime LLM circuit breaker, injected into every per-turn agent (B-05)
	runDir     string
	previewCap int
	historyCap int
	evictAfter int
	// compactionEnabled + compactionModel drive the L2.4 summarizer the context ladder
	// receives via ContextConfig.Summarizer (compactionModel is pre-resolved to the main
	// chat model when the knob is empty).
	compactionEnabled         bool
	compactionModel           string
	memoryPreloadEnabled      bool // proactive per-message memory_search preload (AURA_MEMORY_PRELOAD_ENABLED)
	memoryCaptureFlushTimeout time.Duration
	workspace                 string // the shell workspace path the per-turn tail hint announces (#52/D-41)
	// reasoningPersistMaxRunes bounds the per-turn display-only CoT accumulator
	// (amendment #91); <=0 disables persistence (see Deps.ReasoningPersistMaxRunes).
	reasoningPersistMaxRunes int
	// gatewayOwnsToolStarts skips the ledger `start` write because the gateway already makes
	// it as its reservation. Derived from the injected gateway, never hand-set: see
	// gateway.OwnsToolStartRows for why a second writer of that row breaks GATE-03/04.
	gatewayOwnsToolStarts bool

	stopping       atomic.Bool // set by BeginShutdown
	titleTimeout   time.Duration
	titleFlights   sync.Map
	teacherTimeout time.Duration
	stopTimeout    time.Duration

	hookManager *agent.HookManager // optional per-turn LlmAgent hooks
	// verificationStore is the process-wide evidence ledger (pool-owning); nil disables
	// the verify-on-stop gate. See runner_verification.go for the per-turn halves.
	verificationStore *agent.EvidenceStore
	// verificationDetector resolves the per-identity project detector both halves read;
	// nil disables the gate for the same reason a nil store does — without detection
	// nothing is ever a project, so the gate could only ever say nothing.
	verificationDetector ProjectDetectorSource
	alwaysBlock          func(context.Context) string // renders the messages[1] always-block per turn for the turn's identity (D-07, #214); nil → empty
	classifier           *prompt.ReasoningClassifier  // SHARED reasoning-tier classifier (anchors built once); nil → static low
	gateway              *gateway.Gateway             // Phase-35 policy PEP injected into every per-turn agent; nil → Allow no-op
	shareRevoker         ShareRevoker                 // D-15 consumer-declared seam (runner_delete.go step 4.5); nil → step 4.5 is a silent skip
	// steer is the shared process-wide mid-turn steer inbox injected via
	// Deps.Steer (amendment #132, AURA_AGUI_RUN_STEER); nil = the flag is off
	// (D-12's explicit rollback). See runner_steer.go for the buildAgent
	// threading and the drain-time persistence it also carries. Typed as
	// agent.SteerInbox (Drain-only) rather than the concrete
	// *steer.PostgresStore (Phase 51 plan 02, D-06): deliverLeftoverSteer below
	// only ever calls Drain, and this is the SAME interface buildAgent's
	// LlmAgentConfig.Steer already needs, so no conversion helper is needed at
	// that call site any more (steerInboxOrNil now lives at the ONE place a
	// concrete *steer.PostgresStore is first boxed into this interface: the
	// composition root, cmd/aura/chat_boot.go).
	steer agent.SteerInbox
	// backgroundCalls receives the tool calls that outlive their window in this runner's
	// turns (Deps.BackgroundCalls); nil keeps every call in its turn.
	backgroundCalls *tools.BackgroundCalls
	// toolApprovals reads the records of the calls a park round parked (Deps.ToolApprovals);
	// nil leaves a cancel, a Stop and a delete with no parked turn to close. It is also the park
	// switch: a turn's agent parks a call that needs the operator only when the record store
	// is wired, because a parked call without its record could never be resolved (AD-M5).
	toolApprovals ToolApprovalStore
	// paths reads a parked turn's place on its path (Deps.Paths); steerHold stops the expiry of
	// the steers queued behind an open parked turn (Deps.SteerHold), nil when steering is off.
	paths     PathReader
	steerHold SteerHolder
	// jobs holds what ended background jobs left (Deps.Jobs); nil answers none.
	jobs JobInbox

	// threadLocks + sessions are the two per-conversation in-memory maps, BOTH keyed by
	// the composite (identity, session) sessionKey (D-23, runner_session.go): threadLocks
	// serializes concurrent turns on one conversation; sessions holds each live turn's
	// ctx-cancel so the delete lifecycle can abort exactly the owner's in-flight turn.
	threadLocks sync.Map       // sessionKey -> *sync.Mutex
	sessions    sync.Map       // sessionKey -> context.CancelFunc (in-flight turn)
	deleting    sync.Map       // sessionKey of a conversation whose teardown runs: TryLockThread refuses it
	wg          sync.WaitGroup // tracks the auto-title and teacher workers (D-A5-01); Stop joins it (goleak-clean)
	// stopMu guards (re)arming the SINGLE wg-drain waiter that closes stopDone. While a
	// worker runs, stopDone stays non-nil so repeated Stop reuses ONE waiter — a hung
	// worker leaves exactly one blocked waiter no matter how often Stop is called
	// (D-14/LOOP-11/F-045). On a clean drain the waiter resets stopDone to nil so a LATER
	// Stop re-arms a fresh waiter and actually joins a worker spawned after that drain
	// (WR-02: the pre-fix one-shot sync.Once closed stopDone permanently, so every later
	// Stop returned "drained" while a post-drain worker was still in flight).
	stopMu   sync.Mutex
	stopDone chan struct{}
}

// ResponseInput is the CLI/caller-facing resume payload (the MCP three-action model,
// D-A3-01 / AM-02). It maps to askuser.ResumeAnswer at the Store boundary.
type ResponseInput struct {
	Action  string // public: accept|decline|cancel; server-authored expiry also uses this carrier
	Content string
	// Edits are the texts the operator changed in the message they accept, by argument. Only the
	// accept of a parked message takes any, and what may change is on its record.
	Edits map[string]string
}

// Turn drives ONE LLM round over the conversation and is the sole loop-driver
// (D-A1-06). userMsg!=nil starts a round with a fresh user message; userMsg=nil is
// "continue after resume" — the resolved answers are already RoleTool turns in the
// persisted history (SubmitAnswer wrote them), so Turn just re-runs a fresh agent
// over the rehydrated history (SC-4: no silent re-run, the answer pair is already
// in the messages). On an Actions.AwaitingInput Event it writes N paused_states
// rows (SOLE writer, T-04-19) and stops the loop while >=1 stays unresolved.
//
// Resume = a FRESH agent.Run over rehydrated history (D-A1-05): a range-over-func
// iterator cannot be suspended, so durability is entirely in the Stores. The
// yield-after-false guard is honored (never yield again once the consumer returns
// false).
func (r *Runner) Turn(ctx context.Context, convID string, userMsg *string) iter.Seq2[*agent.Event, error] {
	return r.runTurn(ctx, convID, turnInput{visibleUserMsg: userMsg, modelUserMsg: userMsg, writtenAt: time.Now()})
}

// TurnBranch is the D-09 / CHAT-05 re-run-from-a-point primitive: it drives a fresh
// agent round over the path that ends at leafSeq, with no fresh user message
// (continue-after-resume semantics, userMsg=nil) — the new branch's turns were already
// persisted by ForkBranch. The messages[0] head is byte-identical across branches
// (LoadManagedHistory preserves the protected head; only body turns differ per branch —
// the CAP-04 cache invariant). leafSeq <= 0 falls back to the turn written last.
func (r *Runner) TurnBranch(ctx context.Context, convID string, leafSeq int) iter.Seq2[*agent.Event, error] {
	return r.runTurn(ctx, convID, turnInput{branchLeaf: leafSeq})
}

// runTurn dispatches a turn under the per-conversation lock (or directly when the lock
// is already held). Both lock paths funnel through the SAME
// leftover-steer auto-delivery wrap (runner_steer.go, 52-05) so a leftover steer
// auto-delivers exactly once, under whichever lock hold produced this turn — never a
// second Lock().
func (r *Runner) runTurn(ctx context.Context, convID string, input turnInput) iter.Seq2[*agent.Event, error] {
	return func(yield func(*agent.Event, error) bool) {
		lockedCtx := ctx
		if !threadLockHeld(ctx) {
			mu := r.lockForThread(ctx, convID)
			mu.Lock()
			defer mu.Unlock()
			lockedCtx = WithThreadLockHeld(ctx)
		}
		for ev, err := range r.deliverLeftoverSteer(lockedCtx, convID, r.turnLocked(lockedCtx, convID, input)) {
			if !yield(ev, err) {
				return
			}
		}
	}
}

// The per-conversation run lock (TryLockThread / lockForThread) and the live-turn cancel
// registry (trackSession / cancelSession) live in runner_session.go — both keyed by the
// composite (identity, session) sessionKey (D-23).

func (r *Runner) turnLocked(ctx context.Context, convID string, input turnInput) iter.Seq2[*agent.Event, error] {
	return func(yield func(*agent.Event, error) bool) {
		scopedCtx, err := r.scopeContextToConversation(ctx, convID)
		if err != nil {
			yield(nil, err)
			return
		}
		ctx = scopedCtx
		// One resolution for the whole turn, taken AFTER scopeContextToConversation has
		// put the conversation owner on ctx — that owner is the identity being billed.
		// Everything downstream reads it back off ctx via llmSnapshot.
		turnRuntime, err := r.turnLLMSnapshot(ctx)
		if err != nil {
			yield(nil, err)
			return
		}
		ctx = withLLMRuntimeSnapshot(ctx, turnRuntime)
		requestID, err := uuid.NewV7()
		if err != nil {
			yield(nil, fmt.Errorf("mint request id: %w", err))
			return
		}
		ctx = tools.WithRequestID(ctx, requestID.String())
		if input.visibleUserMsg != nil {
			// Before the recovery below, whose lost sends this message was written without knowing of.
			r.gateway.PersonWrote(convID, input.writtenAt)
		}
		var parked parkedTurnPlan
		ctx, parked, err = r.prepareParkedTurn(ctx, convID, input)
		if err != nil {
			yield(nil, err)
			return
		}
		if parked.outcome == parkedTurnNotReady {
			return
		}

		// Persist the new user turn (if any) BEFORE rehydrating so the agent sees it. The
		// turn the run loads its path from is that user turn, the fork it re-runs, or, for
		// a resume, the turn written last (0).
		userTurnSeq := 0
		head := input.branchLeaf
		if input.visibleUserMsg != nil {
			seq, err := r.appendUserTurn(ctx, convID, input)
			if err != nil {
				yield(nil, err)
				return
			}
			userTurnSeq = seq
			head = seq
		}
		recordTurnHead(ctx, head)
		if input.visibleUserMsg != nil {
			if answer, ok := fastReplyFor(*input.visibleUserMsg); ok {
				r.persistAutoTitle(ctx, convID, conversations.FallbackTitle(*input.visibleUserMsg))
				ev := fastReplyEvent(convID, requestID, answer)
				tr := &turnTracker{convID: convID, llmRuntime: turnRuntime}
				if err := r.persistEvent(ctx, tr, ev); err != nil {
					yield(nil, err)
					return
				}
				if !yield(fastReplyChunkEvent(ev), nil) {
					return
				}
				yield(ev, nil)
				return
			}
		}

		tr := &turnTracker{convID: convID, llmRuntime: turnRuntime, userTurnSeq: userTurnSeq, persistedCalls: parked.persistedCalls()}
		if input.visibleUserMsg == nil && r.messageDrafts != nil {
			if head <= 0 {
				head, err = r.Conv.LatestTurnSeq(ctx, convID)
				if err != nil {
					yield(nil, err)
					return
				}
			}
			ctx = r.protectReviewedMessageTasks(ctx, convID, head, tr)
		}
		memory := r.loadMemoryContext(ctx, input.visibleUserMsg)
		if memory != nil && parked.outcome == parkedTurnReady {
			memory.BeforeParkedTurn = true
		}
		cfg := r.contextConfig(ctx, memory)
		cfg.OpenToolCalls = parked.openCalls()
		// How far this conversation reached the memory graph. It bounds what an L2.5
		// drop may tell the model is still readable there — see
		// internal/conversations/context_offload.go.
		cfg.ProjectedThroughSeq = r.conversationProjector.ProjectedThroughSeq(
			ctx, identityctx.IdentityID(ctx), convID)
		var unloaded activesources.Readable
		cfg.Unloaded = &unloaded
		history, err := r.loadTurnHistory(ctx, convID, cfg, head)
		if err != nil {
			yield(nil, err)
			return
		}
		ctx = activesources.WithReadable(ctx, convID, unloaded)
		agentHistory := currentRoundModelHistory(history, input.visibleUserMsg, input.modelUserMsg)

		turn := readTurnContext(history, input, cfg, assets.TurnAttachments(ctx))
		tr.contextKey, tr.userText = turn.key, turn.text
		la, ic, cancelAgent, err := r.buildAgent(
			ctx, convID, requestID, agentHistory, withoutMemory(history, memory), r.turnReading(ctx, tr, turn), parked.approvedCalls(),
		)
		if err != nil {
			r.persistAutoTitle(ctx, convID, conversations.FallbackTitle(input.titleSource()))
			yield(nil, err)
			return
		}
		defer cancelAgent()
		r.maybeAutoTitle(ctx, convID, input.titleSource())
		// Register the live turn's ctx-cancel under the (identity, session) key so a
		// concurrent conversation-delete can abort THIS owner's in-flight turn (MUSR-05
		// step 1 / D-23). ctx is owner-scoped here (scopeContextToConversation set it), so
		// the key matches the one the delete lifecycle derives from the resolved owner id.
		untrackSession := r.trackSession(ctx, convID, cancelAgent)
		defer untrackSession()

		// Drive one fresh agent round, persisting each emitted turn and observing the
		// pause Event(s). tracker accumulates what to persist + whether we paused; on a
		// pause it also accumulates the round's ask_user calls so flushPause can write
		// them as ONE assistant turn (CR-02). The flush is deferred to round end
		// because the agent emits one pause Event per call but rewrites its history to
		// a single multi-tool_call assistant message.
		// flushPause writes the single combined assistant ask_user tool_call turn (CR-02)
		// — the message the injected RoleTool answers attach to on resume. It MUST run
		// even when the consumer stops iterating ON the pause Event: the AG-UI translator
		// returns on the interrupt outcome, so `yield` below returns false and the loop
		// early-returns. A plain post-loop call is then SKIPPED, leaving resume history
		// with orphaned tool answers (a tool result with no matching assistant tool_call)
		// → the model can't tell the pause was answered and re-asks ask_user every resume
		// → an infinite pause loop (live-found via Telegram). Deferring guarantees the turn
		// is persisted on every return path; WithoutCancel so a /cancel of the turn ctx
		// cannot abort the durable write the resume (and the cancel path) depend on.
		flushed := false
		flushOnce := func() error {
			if flushed {
				return nil
			}
			flushed = true
			return r.flushPause(context.WithoutCancel(ctx), tr)
		}
		// roundErr carries WHY the round stopped to the deferred recorder below. The
		// error is yielded to the consumer, which for an HTTP run is a stream that may
		// already be gone; the conversation keeps no copy unless it is written here.
		var roundErr error
		defer func() {
			if err := flushOnce(); err != nil {
				slog.Error("runner: flush pause assistant turn failed; resume history may be malformed",
					"conv", redact.Line(convID), "err", redact.Line(err.Error()))
			}
			if input.end != nil {
				*input.end = turnEnd{answered: tr.answered, paused: tr.paused}
				if r.ShuttingDown() || !errors.Is(ctx.Err(), context.Canceled) {
					return
				}
			}
			if err := r.recordInterruptedRound(ctx, tr, roundErr); err != nil {
				slog.Error("runner: could not record an interrupted round; the question stays unanswered with nothing to say so",
					"conv", redact.Line(convID), "err", redact.Line(err.Error()))
			}
		}()
		for ev, runErr := range la.Run(ic) {
			if runErr != nil {
				roundErr = runErr
				yield(nil, runErr)
				return
			}
			if perr := r.persistEvent(ctx, tr, ev); perr != nil {
				roundErr = perr
				yield(nil, perr)
				return
			}
			if !yield(ev, nil) {
				return // consumer stopped — iter.Seq2 contract forbids a further yield
			}
		}

		// Natural completion (the consumer drained the pause too — the CLI path): flush
		// here so a persist error surfaces on the iter.Seq2 error slot. The deferred flush
		// (above) covers the early-return path where yielding is forbidden; flushed dedups.
		if err := flushOnce(); err != nil {
			yield(nil, err)
			return
		}

	}
}

func (r *Runner) scopeContextToConversation(ctx context.Context, convID string) (context.Context, error) {
	conv, err := r.Conv.Get(ctx, convID)
	if err != nil {
		return nil, fmt.Errorf("scope conversation identity: %w", err)
	}
	if conv.Kind == conversations.KindMain {
		ctx = gateway.WithoutSessionScope(ctx)
	}
	if current := identityctx.IdentityID(ctx); current != "" {
		if current != conv.IdentityID {
			return nil, fmt.Errorf("conversation identity mismatch: context %s does not own conversation %s", current, convID)
		}
		return ctx, nil
	}
	return identityctx.WithIdentityID(ctx, conv.IdentityID), nil
}

// appendUserTurn persists the user message as the next turn, together with whatever was
// attached to it (migration 0116), and returns the seq the store gave it: the turn's effort
// decision is written back to exactly that row. The ids ride the context because the
// ingress (the web chat, Telegram) is where they are known and validated; a turn that
// attached nothing carries none and the column stays NULL.
//
// The turn goes under the branch WithBranchLeaf names, past a record written since its last turn was
// read, or after the turn written last. A follow-on turn takes neither the
// leaf nor the attachments, and so continues the turn written last.
func (r *Runner) appendUserTurn(ctx context.Context, convID string, input turnInput) (int, error) {
	p := conversations.AppendTurnParams{ConversationID: convID, Role: llm.RoleUser, Content: *input.visibleUserMsg}
	if !input.followOn {
		p.AttachmentIDs = assets.TurnAttachments(ctx)
		if leaf := branchLeaf(ctx); leaf > 0 {
			p.ParentSeq, p.AfterRecords = &leaf, true
		}
	}
	seq, err := r.Conv.AppendTurnSeq(ctx, p)
	if err != nil {
		return 0, err
	}
	r.offerConversationProjection(ctx, convID)
	return seq, nil
}

// buildAgent constructs a FRESH LlmAgent seeded with the rehydrated history
// (D-A1-05 / Pattern-4) and its InvocationContext (a per-turn Budget from the
// AURA_LOOP_* env). The history is passed via LlmAgentConfig.UserTurns; the agent
// prepends its own byte-stable system message (AM-01: LoadHistory is the Store's,
// not the agent's). When the loaded history already carries a leading system turn
// (a persisted seq=1), it is dropped here so the agent's own system message is not
// duplicated. reading binds the dispatched user turn to memory and to its decision
// sink (runner_turn_recall.go); the zero value is a run without a dispatched turn. approved are the
// accepted calls of the parked turn the run continues, which it executes before its first model call.
// sourceRows are the rows the turn's source list is rebuilt from (agent.LlmAgentConfig.SourceHistory).
func (r *Runner) buildAgent(ctx context.Context, convID string, requestID uuid.UUID, history, sourceRows []llm.Message,
	reading agent.TurnReading, approved []tools.ApprovedCall,
) (*agent.LlmAgent, agent.InvocationContext, context.CancelFunc, error) {
	runtime := r.llmSnapshot(ctx)
	bud, err := agent.NewBudget(agent.BudgetOptionsFromConfig(runtime.Config))
	if err != nil {
		return nil, agent.InvocationContext{}, nil, fmt.Errorf("budget config (check AURA_LOOP_* env): %w", err)
	}
	boundedCtx, cancel := bud.WithDeadline(ctx)
	// The runner is the INTERACTIVE composition root: mark the turn ctx with a live
	// responder so a strict-profile mutating approval routes to an in-session pause here
	// (D-03), never to the headless deny-with-guidance branch cron/swarm take.
	boundedCtx = gateway.WithResponder(boundedCtx)
	seed := stripLeadingSystem(history)
	// Read the FIXED per-turn reasoning-effort override the run handler put on ctx
	// (37E). Absent => zero effort => the agent's adaptive path runs unchanged (D-04);
	// a fixed level bypasses the classifier and forces req.Reasoning (D-08).
	reasoningEffort, _ := reasoningOverride(ctx)
	la := agent.NewLlmAgent(agent.LlmAgentConfig{
		Client:     runtime.Client,
		LLM:        runtime.Config,
		Registry:   r.registry,
		PreviewCap: r.previewCap,
		RunDir:     r.runDir,
		SessionID:  convID, // session_id == conversation_id (D-26)
		Workspace:  r.workspace,
		Location:   r.turnLocation(ctx),
		UserTurns:  seed,
		Classifier: r.classifier, // shared, anchors built once
		Breaker:    r.breaker,    // shared process-lifetime breaker (B-05)
		// Both halves of the verification ledger are per turn because both are scoped to
		// (identity, session); the pool-owning store behind them is per process.
		HookManager:       r.verificationHooks(ctx, convID),
		Ledger:            r.verificationLedger(ctx),
		Gateway:           r.gateway,       // Phase-35 PEP; LedgerConversationID defaults to convID (UUID)
		ReasoningOverride: reasoningEffort, // 37E fixed effort; "" => auto (adaptive path)
		Steer:             r.steer,
		BackgroundCalls:   r.backgroundCalls,
		TurnReading:       reading,
		ParkApprovals:     r.toolApprovals != nil,
		ApprovedCalls:     approved,
		ApprovedCallEnded: r.endBackgroundCall,
		SourceHistory:     sourceRows,
	})
	ic := agent.InvocationContext{
		Ctx:       boundedCtx,
		Agent:     la,
		RequestID: requestID,
		Branch:    "root",
		Budget:    bud,
	}
	return la, ic, cancel, nil
}
