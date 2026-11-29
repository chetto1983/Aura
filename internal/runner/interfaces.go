// Package runner is the orchestration layer that ties the Phase-4 substrate
// together (PRD 1.5 resume + 1.8 lifecycle + 1.8.5 search): the Runner drives the
// agent turn-by-turn, persists each turn via conversations.Store, is the SOLE
// writer of aura.paused_states (it observes the Actions.AwaitingInput pause Event
// and inserts the rows), resolves resumes as a FRESH agent.Run over rehydrated
// history (SC-4: no silent LLM re-run, no duplicate ask_user tool_call), and owns
// the goleak-clean auto-title WaitGroup (D-A5-01).
//
// The Runner is NOT an agent.Agent and must NOT collide with
// internal/agent/workflow.LoopAgent (a control-flow Agent) — it is an orchestrator
// in the ADK-Go `Runner` sense (AM-03). It consumes CONSUMER-SIDE narrow interfaces
// declared here (D-A2-02, "accept interfaces, return structs"): only the methods it
// calls, satisfied implicitly by the concrete *conversations.Store / *askuser.Store
// / *identity.Store. Unit tests pass hand-written in-memory fakes (no DB → supports
// the 85% coverage floor); db_integration tests use the real Stores.
package runner

import (
	"context"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// ConversationStore is the narrow conversation surface the Runner consumes
// (D-A2-02). *conversations.Store satisfies it implicitly. LoadManagedHistory
// returns the L1/L2/L2.5-ladder-applied history of one path; LoadHistory is the raw
// byte-identical reconstruction (used by the auto-title worker so the title sees
// the full opening turns, not the compacted view).
type ConversationStore interface {
	Create(ctx context.Context, p conversations.CreateParams) (conversations.Conversation, error)
	Get(ctx context.Context, conversationID string) (conversations.Conversation, error)
	List(ctx context.Context, includeArchived bool) ([]conversations.Conversation, error)
	UpdateStatus(ctx context.Context, conversationID, status string) error
	Rename(ctx context.Context, conversationID, title string) error
	SetTitleIfNull(ctx context.Context, conversationID, title string) error
	CountTurns(ctx context.Context, conversationID string) (int, error)
	LatestTurnSeq(ctx context.Context, conversationID string) (int, error)
	MessageTaskAcceptedOnBranch(ctx context.Context, ownerID, conversationID, taskID string, leaf int) (bool, error)
	AppendTurn(ctx context.Context, p conversations.AppendTurnParams) error
	// AppendTurnSeq is AppendTurn returning the seq the store assigned, so the runner can
	// address the user row it dispatched (the turn's effort decision is written back to it).
	AppendTurnSeq(ctx context.Context, p conversations.AppendTurnParams) (int, error)
	AppendAssistantTurnWithCacheMetric(ctx context.Context, p conversations.AppendTurnParams, metric sqlc.InsertCacheMetricParams) error
	LoadHistory(ctx context.Context, conversationID string) ([]llm.Message, error)
	// LoadManagedHistory walks the path that ends at leafSeq (<= 0: the turn written last)
	// and feeds it into the ladder. A run passes its own head, so the model sees its branch
	// and no other.
	LoadManagedHistory(ctx context.Context, conversationID string, leafSeq int, cfg conversations.ContextConfig) ([]llm.Message, error)
	// Compact is the operator-requested L2.4 (`/compact`): it condenses everything before
	// the active round of the path ending at leafSeq (<= 0: the turn written last) into that
	// branch's durable summary, which the ladder then keeps in force on every later turn.
	// *conversations.Store satisfies it.
	Compact(ctx context.Context, conversationID string, leafSeq int, cfg conversations.ContextConfig) (conversations.CompactionResult, error)
	SearchConversationTurns(ctx context.Context, query string, limit int) ([]conversations.SearchResult, error)
	Delete(ctx context.Context, conversationID string) error
	// GetForIdentity + DeleteForIdentity are the Phase-36 owner-scoped surface (MUSR-01 /
	// D-06) the delete lifecycle (runner_delete.go) routes through: the owner gate resolves a
	// foreign/absent id to ErrConversationNotFound BEFORE any teardown, and the hard delete
	// returns rows-affected (0 = not owned → the surface maps 403/404). *conversations.Store
	// satisfies both (store_identity.go).
	GetForIdentity(ctx context.Context, conversationID, identityID string) (conversations.Conversation, error)
	DeleteForIdentity(ctx context.Context, conversationID, identityID string) (int64, error)
}

// PauseStore is the narrow paused_states surface the Runner consumes (D-A2-02).
// *askuser.Store satisfies it implicitly. The Runner writes Insert on a pause
// Event (T-04-19).
//
// T-04-19 WIDENING (Phase-29 D-13, Option A): the Runner is no longer the SOLE
// writer of aura.paused_states. The capability-gated operator-origin
// governance-write path (the cmd/aura skills-write provider, reachable only behind
// RequireCapability(governance.write)) is a SECOND legitimate writer: a cockpit
// skill install mints an operator-origin ask_user pause via askuser.Store.Insert
// (Kind=approval + ResumeContext={type:"skill_approval"}) so it surfaces in the same
// /api/approvals queue and resolves through the same source-agnostic
// Runner.SubmitAnswers -> ResumeHandler.Resume bridge. The widening is
// capability-scoped, not a blanket relaxation — no model/agent/unauthenticated
// caller can mint a pause (the agent stays name-gated to ask_user,
// llm_agent_pause.go).
type PauseStore interface {
	Insert(ctx context.Context, p askuser.InsertParams) error
	GetByToken(ctx context.Context, token string) (askuser.Pending, error)
	ListPending(ctx context.Context, conversationID string) ([]askuser.Pending, error)
	MarkResumed(ctx context.Context, token string, ans askuser.ResumeAnswer) error
	MarkResumedBatch(ctx context.Context, answers map[string]askuser.ResumeAnswer) error
	AutoResolveForConversation(ctx context.Context, conversationID string) error
}

// ApprovalExpiryStore is the due-row read used only by the daemon expiry path.
// Keeping it separate avoids forcing interactive/cache fakes to implement a method
// they never call; *askuser.Store satisfies both store interfaces in production.
type ApprovalExpiryStore interface {
	ListExpiredPendingApprovals(ctx context.Context, cutoff time.Time, limit int) ([]askuser.Pending, error)
}

// ResumeClaim binds one pause's claim (token + AM-02 answer) to the RoleTool answer
// turn it appends, so the ResumeCommitter can resolve and inject a pause in ONE
// cross-store tx (D-03). Turn.Seq is left 0 by the caller: the atomic Pool impl
// reserves the seq under the conversation row-lock inside its tx; the pool-less split
// fallback lets conversations.Store.AppendTurn allocate it.
//
// ExpectActionID is the D-12 fencing id (SWARM-06, 51-06a): empty means the caller
// supplies no fence, so a NULL-fenced (ordinary/legacy) pause resumes exactly as it did
// before migration 0106; non-empty must EQUAL the pause's stored pending_action_id or the
// claim matches zero rows (askuser.ErrPauseNotFound) — a stale decision cannot resume a
// pause that has since paused for a different action. PoolResumeCommitter honors it on
// BOTH CommitResume and CommitResumeBatch (the same struct backs both paths); the
// pool-less splitResumeCommitter fallback does NOT (it calls the unfenced
// MarkResumed/MarkResumedBatch, matching its own documented non-atomic/compatibility
// scope).
type ResumeClaim struct {
	Token          string
	Answer         askuser.ResumeAnswer
	Turn           conversations.AppendTurnParams
	ExpectActionID string
	// Only an operator decision changes the task. The expiry sweep closes the pause separately.
	scheduledTask *scheduledTaskDecision
	// The answer to the record of the call a tool_approval pause parked; nil for any other pause.
	// It is also an out-parameter: the committer stores the record it decided in
	// toolApproval.decided, which the Runner reads after the commit to record the grant.
	toolApproval *toolApprovalDecision
	// draftReview marks the claim of a message-draft review, whose resolve releases the steers
	// the draft held.
	draftReview bool
	// A durable worker owns its tool transcript; its answer must not be appended
	// as an orphan tool result to the originating parent conversation.
	OwningWorkerID string
}

// ResumeCommitter is the narrow cross-store HITL-durability seam the Runner consumes
// (D-03/D-05). It owns the resume path (claim a pause + append its answer turn), the
// pause-exposure path (append the assistant ask_user tool_call turn + insert its
// paused_states rows) and the parked-outcome path (move an accepted record that will not
// run + append its call's answer), each as ONE db.WithTx so a claim and its answer, an
// assistant turn and its pauses, or a record and its answer commit all-or-nothing. The pool-owning
// *PoolResumeCommitter (resume_committer.go) satisfies it in production; the pool-less
// splitResumeCommitter is the non-atomic compatibility fallback runner.New defaults to.
type ResumeCommitter interface {
	// CommitResume claims ONE pause (MarkResumed's rows==0 gate → askuser.ErrPauseNotFound
	// for an unknown/already-resumed token) then appends its RoleTool answer turn, in one
	// tx. A failed claim appends nothing; a failed append rolls the claim back (the pause
	// stays pending and is retryable — LOOP-03/F-029).
	CommitResume(ctx context.Context, claim ResumeClaim) error
	// CommitResumeBatch claims ALL pauses (sorted-token, deadlock-free) then appends every
	// answer turn, in one tx. Any rows==0 claim rolls the whole tx back → exactly one
	// answer per pause, no orphan RoleTool turns (LOOP-02/F-004).
	CommitResumeBatch(ctx context.Context, claims []ResumeClaim) error
	// CommitPause writes the assistant tool_call turn + all N paused_states rows in one tx,
	// so a pause becomes consumable only AFTER its wire-valid assistant history is durable
	// (LOOP-04/F-030). A park round's approvals are its records, written after the pauses
	// with the assistant turn's seq; a committer without the record store refuses them
	// before it writes anything.
	CommitPause(ctx context.Context, assistantTurn conversations.AppendTurnParams, pauses []askuser.InsertParams, approvals []toolapprovals.Input) error
	// CommitParkedOutcome moves a record whose pause is already resumed from one state to the
	// next and appends the parked call's tool turn, in one tx, the move first: an approved call
	// that ran gets its result with done, one that will not run its answer with its final state,
	// and a move another process made first (toolapprovals.ErrUnavailable) appends nothing.
	CommitParkedOutcome(ctx context.Context, recordID string, from, to toolapprovals.Status, turn conversations.AppendTurnParams) error
	// HasToolApprovals reports whether the committer holds the record store.
	HasToolApprovals() bool
}

// ToolApprovalStore is the record surface the Runner reads and moves outside a pause or
// resume transaction. *toolapprovals.Store satisfies it.
type ToolApprovalStore interface {
	Open(ctx context.Context, ownerID, conversationID string) ([]toolapprovals.Record, error)
	Decided(ctx context.Context, ownerID, conversationID string, assistantSeq int) ([]toolapprovals.Record, error)
	Transition(ctx context.Context, ownerID, id string, from, to toolapprovals.Status) error
	ResultCommitted(ctx context.Context, ownerID string, r toolapprovals.Record) (bool, error)
	StaleAccepted(ctx context.Context, ownerID string, decidedBefore time.Time) ([]toolapprovals.Record, error)
	Running(ctx context.Context, ownerID string) ([]toolapprovals.Record, error)
	SetScope(ctx context.Context, ownerID, id, scope string) error
}

// CacheMetricStore is the narrow aura.cache_metrics surface the Runner consumes
// (D-A2-02). *cachemetrics.Store satisfies it implicitly. The Runner writes ONE
// append-only metric row per completed assistant turn from the already-computed
// llm.Usage (D-02/D-02a). It is intentionally Insert-only — the window reads
// (ListSince/AggregateSince) are consumed by `aura cache-stats` in 06-04, not by the
// turn loop, so they are not part of the surface the Runner depends on.
type CacheMetricStore interface {
	Insert(ctx context.Context, p sqlc.InsertCacheMetricParams) error
}

// ToolInvocationStore is the narrow append-only tool ledger surface the Runner
// consumes. It records start/end facts emitted by the agent around dispatched
// tool execution.
type ToolInvocationStore interface {
	Insert(ctx context.Context, e toolinvocations.Event) error
}

// MemoryContextProvider returns the authenticated identity's long-term memory for
// injection. Context is the query-less whole-memory digest (always available); Search
// is the proactive per-message preload (ADK preload_memory-style): a relevance search
// over the CURRENT user text. The Runner owns fencing and context placement; both are
// fail-soft (an error/empty result is dropped, never blocks the turn).
type MemoryContextProvider interface {
	Context(ctx context.Context, identityID string) (string, error)
	Search(ctx context.Context, identityID, query string) (string, error)
}

// IdentityStore is the narrow identity surface the Runner consumes (D-A2-02).
// *identity.Store satisfies it implicitly. New conversations prefer a real user
// identity and retain `local` only as a legacy fallback for pre-Authula installs.
type IdentityStore interface {
	ListIdentities(ctx context.Context) ([]identity.Identity, error)
	GetIdentityByName(ctx context.Context, name string) (identity.Identity, error)
	GetIdentityByID(ctx context.Context, identityID string) (identity.Identity, error)
}
