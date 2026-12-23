package runner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/obs"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var resumeCommitBoundary = obs.NewGlobalBoundary("github.com/chetto1983/aura/internal/runner", obs.BoundaryConfig{
	Operation: "resume_commit", Count: obs.RunnerResumeCallsID, Duration: obs.RunnerResumeDurationID,
})

// PoolResumeCommitter is the production ResumeCommitter: it owns the shared *pgxpool.Pool
// and the CONCRETE askuser/conversations Stores, so each method runs ONE
// db.WithCallerIdentityTx that composes their 34-05 tx-accepting methods (D-03). The
// identity comes from the context — aura.paused_states and aura.conversation_turns are both
// fail-closed since migration 0089, and the tx-accepting halves set nothing themselves. Because aura.paused_states and
// aura.conversation_turns live in the SAME generated sqlc package, a single sqlc.New(tx)
// exposes every query needed to claim a pause AND append its answer turn atomically
// (D-02) — no ledger, no second durability mechanism. It cannot be unit-faked (db.WithTx
// calls pool.Begin on a concrete pool), so its atomicity is proven by the db_integration
// tier. This tx carries NO cleanupSidecarOnTxError composition: AppendTurnTx ENFORCES the
// A3 invariant (resume/pause turns < turnCapBytes) by rejecting a would-be spill with
// conversations.ErrContentSpillUnsupported before any sidecar is written, so an over-cap
// answer rolls the whole tx back cleanly instead of orphaning a file (WR-01).
// CommitParkedOutcome alone spills: it runs in the conversations store's own append tx.
type PoolResumeCommitter struct {
	pool      *pgxpool.Pool
	conv      *conversations.Store
	pause     *askuser.Store
	approvals *toolapprovals.Store
}

// errToolApprovalsNotWired refuses a park round's records on a committer without the record
// store, before anything is written: a parked call without its record could never run.
var errToolApprovalsNotWired = errors.New("tool approval records need the committer's tool approval store")

var errRecordsWithoutPauses = errors.New("tool approval records need the pauses that hold their cards")

// errNoOpenRecord refuses a decision on a tool_approval pause no park round wrote (D10).
var errNoOpenRecord = fmt.Errorf("%w: the parked call has no open record", ErrResumeDecisionNotAllowed)

// NewPoolResumeCommitter builds the atomic committer over the shared pool + concrete
// stores. The composition root (cmd/aura/chat_boot.go) injects it into runner.Deps.
func NewPoolResumeCommitter(pool *pgxpool.Pool, conv *conversations.Store, pause *askuser.Store) *PoolResumeCommitter {
	return &PoolResumeCommitter{pool: pool, conv: conv, pause: pause}
}

// SetToolApprovals gives the committer the record store a park round writes into. Callers
// that never park leave it unset, and their committer refuses records.
func (p *PoolResumeCommitter) SetToolApprovals(s *toolapprovals.Store) { p.approvals = s }

// HasToolApprovals reports whether SetToolApprovals wired the record store.
func (p *PoolResumeCommitter) HasToolApprovals() bool { return p.approvals != nil }

// CommitResume claims the pause then appends its answer turn in one tx. A failed claim
// (rows==0 → ErrPauseNotFound) returns before any append; a failed append rolls the
// claim back, leaving resumed_at IS NULL so the user can retry (D-06/LOOP-03).
//
// The claim runs through MarkResumedFencedTx (not the unfenced MarkResumedTx) so
// claim.ExpectActionID (D-12, SWARM-06/51-06a) is honored: an empty fence resumes a
// NULL-fenced pause exactly as before migration 0106, a non-empty one must match the
// pause's stored pending_action_id or the claim reports ErrPauseNotFound.
//
// A claim on a parked call decides its record first (decideToolApprovalTx).
func (p *PoolResumeCommitter) CommitResume(ctx context.Context, claim ResumeClaim) (err error) {
	ctx, end := resumeCommitBoundary.Start(ctx)
	defer end.PanicSafe(&err)
	if err := p.refuseUnwiredClaims(claim); err != nil {
		return err
	}
	return db.WithCallerIdentityTx(ctx, p.pool, func(q *sqlc.Queries) error {
		open, err := p.decideToolApprovalTx(ctx, q, claim)
		if err != nil {
			return err
		}
		if err := p.pause.MarkResumedFencedTx(ctx, q, claim.Token, claim.Answer, claim.ExpectActionID); err != nil {
			return err
		}
		if !open {
			return errNoOpenRecord
		}
		return p.finishResumeTx(ctx, q, claim)
	})
}

// CommitResumeBatch claims ALL pauses (MarkResumedBatchTx claims in sorted-token order →
// deadlock-free under concurrent overlapping batches) then appends every answer turn, in
// one tx. Any rows==0 claim rolls the whole tx back → exactly one answer per pause, no
// orphan RoleTool turns (D-04/LOOP-02). Appends run in sorted-token order too so the
// reserved seqs are deterministic.
//
// Each claim's ExpectActionID (D-12) rides into MarkResumedBatchTx via
// askuser.FencedResumeAnswer, so the batch honors the same fencing guarantee as the
// single-claim CommitResume above.
func (p *PoolResumeCommitter) CommitResumeBatch(ctx context.Context, claims []ResumeClaim) (err error) {
	ctx, end := resumeCommitBoundary.Start(ctx)
	defer end.PanicSafe(&err)
	if len(claims) == 0 {
		return nil
	}
	if err := p.refuseUnwiredClaims(claims...); err != nil {
		return err
	}
	answers := make(map[string]askuser.FencedResumeAnswer, len(claims))
	for _, c := range claims {
		answers[c.Token] = askuser.FencedResumeAnswer{Answer: c.Answer, ExpectActionID: c.ExpectActionID}
	}
	ordered := append([]ResumeClaim(nil), claims...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Token < ordered[j].Token })
	return db.WithCallerIdentityTx(ctx, p.pool, func(q *sqlc.Queries) error {
		allOpen := true
		for _, c := range ordered {
			open, err := p.decideToolApprovalTx(ctx, q, c)
			if err != nil {
				return err
			}
			allOpen = allOpen && open
		}
		if err := p.pause.MarkResumedBatchTx(ctx, q, answers); err != nil {
			return err
		}
		if !allOpen {
			return errNoOpenRecord
		}
		for _, c := range ordered {
			if err := p.finishResumeTx(ctx, q, c); err != nil {
				return err
			}
		}
		return nil
	})
}

func (p *PoolResumeCommitter) finishResumeTx(ctx context.Context, q *sqlc.Queries, claim ResumeClaim) error {
	if !claim.appendsAnswer() {
		return nil
	}
	_, err := p.appendAnswerTx(ctx, q, claim.Turn)
	return err
}

// refuseUnwiredClaims refuses a claim on a parked call before anything is written when the
// committer has no record store: resuming its pause would leave the record pending.
func (p *PoolResumeCommitter) refuseUnwiredClaims(claims ...ResumeClaim) error {
	if p.approvals == nil && slices.ContainsFunc(claims, func(c ResumeClaim) bool { return c.toolApproval != nil }) {
		return errToolApprovalsNotWired
	}
	return nil
}

// decideToolApprovalTx answers the record of the claim's parked call, before its pause is
// claimed: migration 0160's trigger refuses to resume a tool_approval pause whose record is
// still pending. open is false when no pending record took the answer. Either a resolve that won
// already decided it, and then it also resumed the pause, so the claim that follows reports
// ErrPauseNotFound; or the pause has no record at all, a context no park wrote (D10), and the
// claim succeeds only to show the pause is open before errNoOpenRecord rolls it back.
//
// An accept with edits also rewrites the record and the card here. Edits that are refused are an
// error, which rolls the decision back with them.
func (p *PoolResumeCommitter) decideToolApprovalTx(ctx context.Context, q *sqlc.Queries, claim ResumeClaim) (open bool, err error) {
	d := claim.toolApproval
	if d == nil {
		return true, nil
	}
	decision := toolapprovals.Decision{PauseToken: claim.Token, To: d.to, Scope: d.storedScope()}
	if d.operator {
		decision.OperatorID = identityctx.IdentityID(ctx)
	}
	rec, err := p.approvals.DecideTx(ctx, q, decision)
	if errors.Is(err, toolapprovals.ErrUnavailable) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	d.decided, err = p.applyEditsTx(ctx, q, rec, d)
	return err == nil, err
}

// CommitPause writes the assistant tool_call turn + all N paused_states rows + the park
// round's records in one tx (D-05/LOOP-04): the assistant turn goes in FIRST so a pause is
// never visible without its wire-valid preceding history, and each record carries that
// turn's seq. A tx failure leaves none of them.
func (p *PoolResumeCommitter) CommitPause(ctx context.Context, assistantTurn conversations.AppendTurnParams, pauses []askuser.InsertParams, approvals []toolapprovals.Input) error {
	if err := refuseParkRecords(pauses, approvals, p.approvals != nil); err != nil {
		return err
	}
	if len(pauses) == 0 {
		return nil
	}
	return db.WithCallerIdentityTx(ctx, p.pool, func(q *sqlc.Queries) error {
		seq, err := p.appendAnswerTx(ctx, q, assistantTurn)
		if err != nil {
			return err
		}
		for _, ins := range pauses {
			if err := p.pause.InsertTx(ctx, q, ins); err != nil {
				return err
			}
		}
		for _, in := range approvals {
			in.AssistantSeq = seq
			if err := p.approvals.InsertTx(ctx, q, in); err != nil {
				return err
			}
		}
		return nil
	})
}

// refuseParkRecords refuses a park round's records before anything is written: a record's card
// lives on its pause, and only a committer with the record store can write it.
func refuseParkRecords(pauses []askuser.InsertParams, approvals []toolapprovals.Input, hasStore bool) error {
	switch {
	case len(approvals) == 0:
		return nil
	case len(pauses) == 0:
		return errRecordsWithoutPauses
	case !hasStore:
		return errToolApprovalsNotWired
	}
	return nil
}

// CommitParkedOutcome moves the record and appends the call's answer in one tx, the record
// first: when another process moved it already, toolapprovals.ErrUnavailable comes back and no
// answer is written, so a call never holds two. The answer may be an executed call's whole
// result, so it spills as any turn does.
func (p *PoolResumeCommitter) CommitParkedOutcome(ctx context.Context, recordID string, from, to toolapprovals.Status, result toolapprovals.CallResult, turn conversations.AppendTurnParams) error {
	if p.approvals == nil {
		return errToolApprovalsNotWired
	}
	return p.conv.AppendTurnAfter(ctx, turn, func(ctx context.Context, q *sqlc.Queries) error {
		return p.approvals.FinishTx(ctx, q, recordID, from, to, result)
	})
}

// appendAnswerTx reserves the next turn seq under the conversation row-lock and appends
// the turn via the 34-05 AppendTurnTx, all on the caller's tx, and returns that seq.
// AppendTurnTx requires Seq>0 and never allocates one, so the seq must be reserved here.
func (p *PoolResumeCommitter) appendAnswerTx(ctx context.Context, q *sqlc.Queries, turn conversations.AppendTurnParams) (int, error) {
	seq, err := allocateResumeTurnSeq(ctx, q, turn.ConversationID)
	if err != nil {
		return 0, err
	}
	turn.Seq = seq
	return seq, p.conv.AppendTurnTx(ctx, q, turn)
}

// allocateResumeTurnSeq reserves the next per-conversation turn seq INSIDE the caller's
// tx by row-locking the parent conversation then reading MAX(seq)+1. It re-uses the SAME
// two sqlc queries conversations.Store.allocateTurnSeq wraps, called directly off the
// shared sqlc.Queries surface (D-02): that allocator is unexported and this plan is
// scoped out of the conversations package, so re-using the query layer — not a
// cross-package export minted only for the runner — is the minimal seam. The row-lock is
// held to tx end, so repeated allocations within one tx return sequential seqs.
func allocateResumeTurnSeq(ctx context.Context, q *sqlc.Queries, conversationID string) (int, error) {
	id, err := uuid.Parse(conversationID)
	if err != nil {
		return 0, fmt.Errorf("allocate resume turn seq: invalid conversation_id %q: %w", conversationID, err)
	}
	pgID := pgtype.UUID{Bytes: id, Valid: true}
	if _, err := q.LockConversationForTurnAppend(ctx, pgID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("allocate resume turn seq %s: %w", conversationID, conversations.ErrConversationNotFound)
		}
		return 0, fmt.Errorf("lock conversation %s for resume turn append: %w", conversationID, err)
	}
	seq, err := q.NextConversationTurnSeq(ctx, pgID)
	if err != nil {
		return 0, fmt.Errorf("next resume turn seq %s: %w", conversationID, err)
	}
	return int(seq), nil
}

// splitResumeCommitter is the pool-less compatibility fallback (NON-atomic). It composes
// only the narrow Conv/Pause interfaces so pool-less contexts (cache_audit, unit tests)
// keep compiling and running with no injected pool. It preserves the pre-34-06 order —
// claim-then-append for a resume, claim-all-then-append-all for a batch (fixing the
// inject-first bug), insert-then-append for a pause — but WITHOUT a cross-store tx, so a
// mid-sequence failure is not rolled back. runner.New defaults to it when
// Deps.ResumeCommitter is nil.
//
// It does NOT honor ResumeClaim.ExpectActionID (D-12): it calls the narrow PauseStore
// interface's unfenced MarkResumed/MarkResumedBatch, which can resolve a NULL-fenced
// (ordinary) pause but never a fenced one. Matches its own documented scope — a
// non-atomic compatibility path, never the production resume path
// (cmd/aura/chat_boot.go injects PoolResumeCommitter).
type splitResumeCommitter struct {
	conv  ConversationStore
	pause PauseStore
}

func newSplitResumeCommitter(conv ConversationStore, pause PauseStore) *splitResumeCommitter {
	return &splitResumeCommitter{conv: conv, pause: pause}
}

// refuse names the claims the split committer cannot honor: a parked call's record needs the
// resume transaction.
func (*splitResumeCommitter) refuse(claim ResumeClaim) error {
	if claim.toolApproval != nil {
		return errToolApprovalsNotWired
	}
	return nil
}

func (s *splitResumeCommitter) CommitResume(ctx context.Context, claim ResumeClaim) error {
	if err := s.refuse(claim); err != nil {
		return err
	}
	if err := s.pause.MarkResumed(ctx, claim.Token, claim.Answer); err != nil {
		return err
	}
	if claim.OwningWorkerID != "" {
		return nil
	}
	return s.conv.AppendTurn(ctx, claim.Turn)
}

func (s *splitResumeCommitter) CommitResumeBatch(ctx context.Context, claims []ResumeClaim) error {
	if len(claims) == 0 {
		return nil
	}
	answers := make(map[string]askuser.ResumeAnswer, len(claims))
	for _, c := range claims {
		if err := s.refuse(c); err != nil {
			return err
		}
		answers[c.Token] = c.Answer
	}
	if err := s.pause.MarkResumedBatch(ctx, answers); err != nil {
		return err
	}
	for _, c := range claims {
		if c.OwningWorkerID != "" {
			continue
		}
		if err := s.conv.AppendTurn(ctx, c.Turn); err != nil {
			return err
		}
	}
	return nil
}

func (*splitResumeCommitter) CommitParkedOutcome(context.Context, string, toolapprovals.Status, toolapprovals.Status, toolapprovals.CallResult, conversations.AppendTurnParams) error {
	return errToolApprovalsNotWired
}

// HasToolApprovals is false: the split committer never holds the record store.
func (*splitResumeCommitter) HasToolApprovals() bool { return false }

func (s *splitResumeCommitter) CommitPause(ctx context.Context, assistantTurn conversations.AppendTurnParams, pauses []askuser.InsertParams, approvals []toolapprovals.Input) error {
	if err := refuseParkRecords(pauses, approvals, false); err != nil {
		return err
	}
	if len(pauses) == 0 {
		return nil
	}
	for _, ins := range pauses {
		if err := s.pause.Insert(ctx, ins); err != nil {
			return err
		}
	}
	return s.conv.AppendTurn(ctx, assistantTurn)
}
