package conversations

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/pgnumeric"
	"github.com/chetto1983/aura/internal/secret"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrSeqRequired is returned by AppendTurnTx when the caller does not supply a positive
// Seq. The tx-inner body never allocates a seq (that stays in AppendTurn's seq-allocated
// branch); the 34-06 ResumeCommitter must pass the seq it reserved.
var ErrSeqRequired = errors.New("conversations: append turn requires a positive Seq")

// ErrContentSpillUnsupported is returned by AppendTurnTx when the turn content would
// exceed turnCapBytes and spill to a sidecar file. AppendTurnTx is the no-spill tx-inner
// half of AppendTurn and carries NO cleanupSidecarOnTxError wrapper, so a sidecar spilled
// inside the caller's cross-store tx would be ORPHANED on rollback (only the delayed boot
// scan reconciles it). Rather than ASSUME "resume/pause turns are always < turnCapBytes"
// (A3), AppendTurnTx CHECKS it and rejects a would-be spill BEFORE any file is written, so
// the caller's tx rolls back cleanly with no orphan (WR-01). The caller must keep
// resume/pause turns under the cap.
var ErrContentSpillUnsupported = errors.New("conversations: append turn tx content exceeds the spill cap (resume/pause turns must stay under turnCapBytes)")

// AppendTurnParams carries one new turn plus its token/cost delta. Cost is the
// USD figure to fold into the running total_cost_usd aggregate (RESEARCH OQ4 —
// aggregated in SQL inside the same tx). A Seq <= 0 asks the Store to allocate the
// next per-conversation seq inside the append transaction.
type AppendTurnParams struct {
	ConversationID string
	Seq            int
	Role           string
	Content        string
	// DeliveryKey makes an asynchronous append idempotent within its conversation.
	// Ordinary interactive turns leave it empty, so it also tells a record: a turn delivered
	// from outside the conversation's own turns (LeafAfterRecords).
	DeliveryKey string
	ToolCallID  string
	ToolCalls   []byte
	// InputTokens is the BILL: llm.Usage.PromptTokens, the sum of every call in the
	// round, because the provider charges each one and each re-sends the prefix.
	InputTokens int
	// ContextTokens is the FILL: the prompt of the round's FINAL call, which is what
	// actually occupied the window. The two are the same number only on a single-call
	// round, which is how serving one as the other went unnoticed — see migration 0115.
	ContextTokens int
	OutputTokens  int
	CachedTokens  int
	// AttachmentIDs are the assets this turn was sent with, in the order the client
	// listed them. Every modality, not only the ones projected into the model's content:
	// a PDF reaches the model through document scope rather than as an image part, but it
	// was still attached to THIS turn and a reader that dropped it would lose the file
	// from the conversation exactly as before migration 0116. Empty leaves the column
	// NULL, which is how "sent with nothing" and "predates the column" stay the same
	// answer for a reader that has no other way to tell them apart.
	AttachmentIDs []string
	CostUSD       float64
	// CostUnknown marks an assistant turn with no honest price: CostUSD stays 0 and the turn
	// is counted in unpriced_turns, which total_cost_usd leaves out (migration 0162).
	CostUnknown bool
	// Held marks the tool turn of a call that never ran: held behind a parked one, stopped, its
	// run cancelled while it waited for the person, or its message declined (migration 0163).
	Held bool
	// Interrupted is the reason code of the assistant turn a round writes when it ends with no
	// answer (migration 0164). Content keeps the English sentence the model reads; the cockpit
	// translates the code. "" is an ordinary turn and leaves the column NULL.
	Interrupted InterruptedReason
	// Reasoning is the turn's accumulated chain-of-thought, persisted DISPLAY-ONLY
	// on the final assistant answer turn (amendment #91 / fix-plan 1.12). "" maps to
	// SQL NULL (mirrors ToolCallID/optionalText). It is bounded upstream by the
	// runner's AURA_REASONING_PERSIST_MAX_RUNES cap and is NEVER selected by the
	// llm.Message history rebuild (ListTurnsBySeq omits the column by design).
	Reasoning string
	// ReasoningDurationMS is the wall time (ms) from the first to the last reasoning
	// delta of the turn ("Thought for X s" rehydration). 0 maps to SQL NULL.
	ReasoningDurationMS int64
	// ParentSeq names the turn this one continues when that is not the turn before it: a
	// fork, or a send on a branch other than the one written last. 0 makes the turn a root.
	// Nil continues seq - 1, which is every turn a run appends to itself. A parent named
	// here must exist (ErrTurnNotFound).
	ParentSeq *int
	// AfterRecords says that ParentSeq is the last turn the writer saw: the turn continues the
	// records that follow it, if any (LeafAfterRecords). That is read under the conversation's row
	// lock, which every append at the next seq takes, so no record slips in between.
	AfterRecords bool
}

// AppendTurn writes one turn AND folds its token/cost delta into the conversation
// aggregates in a SINGLE db.WithCallerIdentityTx transaction (SC-2) — see AppendTurnSeq,
// which it is, without the seq.
func (s *Store) AppendTurn(ctx context.Context, p AppendTurnParams) error {
	_, err := s.AppendTurnSeq(ctx, p)
	return err
}

// AppendTurnSeq writes one turn AND folds its token/cost delta into the conversation
// aggregates in a SINGLE db.WithCallerIdentityTx transaction (SC-2): a failure between the turn
// INSERT and the aggregates UPDATE rolls the whole thing back, leaving no partial
// turn. When Seq <= 0, the Store row-locks the parent conversation and allocates
// MAX(seq)+1 inside the same tx so concurrent appenders cannot race. Content over
// turnCapBytes spills to a sidecar file once the final seq is known (the file write
// is not part of the DB atomicity); cleanupSidecarOnTxError removes a just-spilled
// file when the tx rolls back (M-04), and a boot scan reconciles any leftover. The
// row then stores content=NULL + content_sidecar_path.
//
// It returns the seq the turn was stored at. The runner keeps the seq of the user turn it
// dispatches, so that turn's decision (migration 0137) is written to exactly that row. A
// delivery-keyed append that was already delivered stores nothing and still returns the seq
// it would have used; nothing writes a decision on a delivery-keyed turn.
func (s *Store) AppendTurnSeq(ctx context.Context, p AppendTurnParams) (int, error) {
	if p.Seq > 0 {
		turn, agg, err := s.appendTurnWrites(p)
		if err != nil {
			return 0, err
		}
		if err := cleanupSidecarOnTxError(
			func() error {
				return db.WithCallerIdentityTx(ctx, s.pool, func(q *sqlc.Queries) error {
					return insertTurnAndAggregates(ctx, q, turn, agg)
				})
			},
			func() string { return turn.ContentSidecarPath.String },
		); err != nil {
			return 0, fmt.Errorf("append turn %s seq %d: %w", p.ConversationID, p.Seq, err)
		}
		return p.Seq, nil
	}

	return s.appendAllocated(ctx, p, nil)
}

// AppendTurnAfter is AppendTurn at the next seq, in a transaction that first runs claim: a state
// change the turn must commit with, which also decides whether the turn is written at all. A claim
// that fails rolls back before a row or a sidecar is written.
func (s *Store) AppendTurnAfter(ctx context.Context, p AppendTurnParams, claim func(context.Context, *sqlc.Queries) error) error {
	_, err := s.appendAllocated(ctx, p, claim)
	return err
}

// appendAllocated allocates the seq inside the tx, so the sidecar (keyed by seq) is spilled
// there too; the spilled path is recorded so a rollback removes the orphaned file.
func (s *Store) appendAllocated(ctx context.Context, p AppendTurnParams, claim func(context.Context, *sqlc.Queries) error) (int, error) {
	var spilledPath string
	if err := cleanupSidecarOnTxError(
		func() error {
			return db.WithCallerIdentityTx(ctx, s.pool, func(q *sqlc.Queries) error {
				if claim != nil {
					if err := claim(ctx, q); err != nil {
						return err
					}
				}
				seq, err := s.allocateTurnSeq(ctx, q, p.ConversationID)
				if err != nil {
					return err
				}
				p.Seq = seq
				if p.ParentSeq, err = parentAfterRecords(ctx, q, p); err != nil {
					return err
				}
				turn, agg, err := s.appendTurnWrites(p)
				if err != nil {
					return err
				}
				spilledPath = turn.ContentSidecarPath.String
				return insertTurnAndAggregates(ctx, q, turn, agg)
			})
		},
		func() string { return spilledPath },
	); err != nil {
		return 0, fmt.Errorf("append turn %s seq %d: %w", p.ConversationID, p.Seq, err)
	}
	return p.Seq, nil
}

// parentAfterRecords is the parent of p, whose seq is allocated: past the records that follow it for
// an AfterRecords turn. One that continues the turn written last costs no read.
func parentAfterRecords(ctx context.Context, q *sqlc.Queries, p AppendTurnParams) (*int, error) {
	if !p.AfterRecords || p.ParentSeq == nil || *p.ParentSeq >= p.Seq-1 {
		return p.ParentSeq, nil
	}
	id, err := db.ParseUUID("conversation_id", p.ConversationID)
	if err != nil {
		return nil, err
	}
	leaf, err := leafAfterRecords(ctx, q, id, *p.ParentSeq)
	if err != nil {
		return nil, fmt.Errorf("records after the parent: %w", err)
	}
	return new(int(leaf)), nil
}

// AppendTurnTx is the no-spill, tx-inner half of AppendTurn, EXPORTED so the 34-06
// runner-package ResumeCommitter can span a pause claim (askuser.MarkResumedFencedTx) and the
// resume/answer turn append in ONE cross-store transaction (D-03). The caller's transaction
// must already carry the RLS identity — the committer opens it with
// db.WithCallerIdentityTx — because aura.conversation_turns is fail-closed (0089) and this
// method opens no transaction of its own to set it. It folds the turn +
// aggregate writes with insertTurnAndAggregates using the caller-supplied Queries (bound
// to the caller's transaction) — it opens NO transaction of its own. It requires a
// caller-provided Seq > 0 (ErrSeqRequired otherwise): the tx-inner path does not
// allocate a seq, which stays in AppendTurn's seq-allocated branch.
//
// It carries NO cleanupSidecarOnTxError/spill logic, so a sidecar spilled inside the
// caller's tx would be ORPHANED on rollback. Rather than ASSUME "resume/pause turns are
// always < turnCapBytes" (A3), it ENFORCES that as a checked contract: content that would
// spill is rejected with ErrContentSpillUnsupported BEFORE appendTurnWrites writes any
// file, so the caller's tx rolls back cleanly with no orphaned sidecar (WR-01). The
// general large-content spill+rollback path stays in AppendTurn (whose Seq>0 branch keeps
// its pre-built-turn cleanup so it can remove exactly the file THIS turn spilled).
func (s *Store) AppendTurnTx(ctx context.Context, q *sqlc.Queries, p AppendTurnParams) error {
	if p.Seq <= 0 {
		return fmt.Errorf("append turn tx %s: %w", p.ConversationID, ErrSeqRequired)
	}
	// Reject a would-be spill BEFORE appendTurnWrites so maybeSpill never writes a sidecar
	// this no-cleanup tx path could orphan on rollback (WR-01). The length test mirrors
	// maybeSpill exactly (postgresTextSafe applied, compared against turnCapBytes).
	if len(db.PostgresTextSafe(secret.RedactConfigured(p.Content))) > s.turnCapBytes {
		return fmt.Errorf("append turn tx %s seq %d: %w", p.ConversationID, p.Seq, ErrContentSpillUnsupported)
	}
	turn, agg, err := s.appendTurnWrites(p)
	if err != nil {
		return err
	}
	return insertTurnAndAggregates(ctx, q, turn, agg)
}

// AppendAssistantTurnWithCacheMetric writes a terminal assistant turn, folds its
// usage into the conversation aggregate, and appends the matching cache_metrics row
// in one database transaction. The Runner uses this for final assistant Events so a
// metric failure cannot leave the conversation with an answer the caller never
// receives.
func (s *Store) AppendAssistantTurnWithCacheMetric(ctx context.Context, p AppendTurnParams, metric sqlc.InsertCacheMetricParams) error {
	if p.Seq > 0 {
		metric.Seq = int32(p.Seq) // sync the cache_metric seq to the caller-supplied turn seq
		turn, agg, err := s.appendTurnWrites(p)
		if err != nil {
			return err
		}
		if err := cleanupSidecarOnTxError(
			func() error {
				return db.WithCallerIdentityTx(ctx, s.pool, func(q *sqlc.Queries) error {
					if err := insertTurnAndAggregates(ctx, q, turn, agg); err != nil {
						return err
					}
					if err := q.InsertCacheMetric(ctx, metric); err != nil {
						return fmt.Errorf("insert cache metric: %w", err)
					}
					return nil
				})
			},
			func() string { return turn.ContentSidecarPath.String },
		); err != nil {
			return fmt.Errorf("append assistant turn with cache metric %s seq %d: %w", p.ConversationID, p.Seq, err)
		}
		return nil
	}

	var spilledPath string
	if err := cleanupSidecarOnTxError(
		func() error {
			return db.WithCallerIdentityTx(ctx, s.pool, func(q *sqlc.Queries) error {
				seq, err := s.allocateTurnSeq(ctx, q, p.ConversationID)
				if err != nil {
					return err
				}
				p.Seq = seq
				metric.Seq = int32(seq)
				turn, agg, err := s.appendTurnWrites(p)
				if err != nil {
					return err
				}
				spilledPath = turn.ContentSidecarPath.String
				if err := insertTurnAndAggregates(ctx, q, turn, agg); err != nil {
					return err
				}
				if err := q.InsertCacheMetric(ctx, metric); err != nil {
					return fmt.Errorf("insert cache metric: %w", err)
				}
				return nil
			})
		},
		func() string { return spilledPath },
	); err != nil {
		return fmt.Errorf("append assistant turn with cache metric %s seq %d: %w", p.ConversationID, p.Seq, err)
	}
	return nil
}

// AppendAssistantTurnTx allocates a sequence for an out-of-band assistant turn and
// appends it in the caller's identity-scoped transaction, once for each deliveryKey.
func (s *Store) AppendAssistantTurnTx(ctx context.Context, q *sqlc.Queries, conversationID, deliveryKey, content string) error {
	seq, err := s.allocateTurnSeq(ctx, q, conversationID)
	if err != nil {
		return err
	}
	return s.AppendTurnTx(ctx, q, AppendTurnParams{
		ConversationID: conversationID, Seq: seq, Role: "assistant", Content: content, DeliveryKey: deliveryKey,
	})
}

func (s *Store) allocateTurnSeq(ctx context.Context, q *sqlc.Queries, conversationID string) (int, error) {
	id, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return 0, fmt.Errorf("allocate turn seq: %w", err)
	}
	if _, err := q.LockConversationForTurnAppend(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("allocate turn seq %s: %w", conversationID, ErrConversationNotFound)
		}
		return 0, fmt.Errorf("lock conversation %s for turn append: %w", conversationID, err)
	}
	seq, err := q.NextConversationTurnSeq(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("next turn seq %s: %w", conversationID, err)
	}
	return int(seq), nil
}

func (s *Store) appendTurnWrites(p AppendTurnParams) (sqlc.InsertConversationTurnParams, sqlc.UpdateConversationAggregatesParams, error) {
	convID, err := db.ParseUUID("conversation_id", p.ConversationID)
	if err != nil {
		return sqlc.InsertConversationTurnParams{}, sqlc.UpdateConversationAggregatesParams{}, fmt.Errorf("append turn: %w", err)
	}
	safeContent := db.PostgresTextSafe(secret.RedactConfigured(p.Content))
	content, sidecarPath, err := s.maybeSpill(p.ConversationID, p.Seq, safeContent)
	if err != nil {
		return sqlc.InsertConversationTurnParams{}, sqlc.UpdateConversationAggregatesParams{}, fmt.Errorf("append turn %s seq %d: %w", p.ConversationID, p.Seq, err)
	}
	cost, err := pgnumeric.NumericFromFloat(p.CostUSD)
	if err != nil {
		return sqlc.InsertConversationTurnParams{}, sqlc.UpdateConversationAggregatesParams{}, fmt.Errorf("append turn %s seq %d: %w", p.ConversationID, p.Seq, err)
	}
	parent := p.Seq - 1
	if p.ParentSeq != nil {
		parent = *p.ParentSeq
	}
	if parent < 0 || parent >= p.Seq {
		return sqlc.InsertConversationTurnParams{}, sqlc.UpdateConversationAggregatesParams{}, fmt.Errorf("append turn %s seq %d: parent seq %d: %w", p.ConversationID, p.Seq, parent, ErrTurnNotFound)
	}

	turn := sqlc.InsertConversationTurnParams{
		ConversationID:     convID,
		Seq:                int32(p.Seq),
		Role:               p.Role,
		Content:            content,
		ContentSidecarPath: sidecarPath,
		ToolCallID:         db.OptionalText(p.ToolCallID),
		ToolCalls:          p.ToolCalls,
		InputTokens:        int32(p.InputTokens),
		ContextTokens:      int32(p.ContextTokens),
		OutputTokens:       int32(p.OutputTokens),
		CachedTokens:       int32(p.CachedTokens),
		// Display-only CoT (amendment #91): rune-bounded upstream so it never spills;
		// NUL-scrubbed like content (model text can carry \x00, which pg text rejects).
		Reasoning:           db.OptionalText(db.PostgresTextSafe(p.Reasoning)),
		ReasoningDurationMs: optionalInt8(p.ReasoningDurationMS),
		ParentSeq:           pgtype.Int4{Int32: int32(parent), Valid: parent > 0},
		DeliveryKey:         db.OptionalText(p.DeliveryKey),
		AttachmentIds:       attachmentUUIDs(p.AttachmentIDs),
		Held:                p.Held,
		InterruptedReason:   db.OptionalText(string(p.Interrupted)),
	}
	agg := sqlc.UpdateConversationAggregatesParams{
		InputTokens:  int64(p.InputTokens),
		OutputTokens: int64(p.OutputTokens),
		CachedTokens: int64(p.CachedTokens),
		CostUsd:      cost,
		ID:           convID,
	}
	if p.CostUnknown {
		agg.UnpricedTurns = 1
	}

	return turn, agg, nil
}

func insertTurnAndAggregates(ctx context.Context, q *sqlc.Queries, turn sqlc.InsertConversationTurnParams, agg sqlc.UpdateConversationAggregatesParams) error {
	if err := requireParent(ctx, q, turn); err != nil {
		return err
	}
	inserted, err := q.InsertConversationTurn(ctx, turn)
	if err != nil {
		return fmt.Errorf("insert turn: %w", err)
	}
	if inserted == 0 {
		return nil
	}
	if err := q.UpdateConversationAggregates(ctx, agg); err != nil {
		return fmt.Errorf("update aggregates: %w", err)
	}
	return nil
}

// requireParent checks a parent the caller named. seq - 1 is the turn the append path
// itself put before this one; any other parent came from outside, and a turn chained to
// one that does not exist would cut every path through it.
func requireParent(ctx context.Context, q *sqlc.Queries, turn sqlc.InsertConversationTurnParams) error {
	if !turn.ParentSeq.Valid || turn.ParentSeq.Int32 == turn.Seq-1 {
		return nil
	}
	if _, err := q.GetTurnPointers(ctx, sqlc.GetTurnPointersParams{
		ConversationID: turn.ConversationID, Seq: turn.ParentSeq.Int32,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("parent seq %d: %w", turn.ParentSeq.Int32, ErrTurnNotFound)
		}
		return fmt.Errorf("read parent seq %d: %w", turn.ParentSeq.Int32, err)
	}
	return nil
}

// cleanupSidecarOnTxError runs the turn-append transaction and, when it returns an
// error (rollback), best-effort removes the sidecar file that was spilled for THAT
// turn so a rolled-back turn never leaves an orphaned file alive for the rest of a
// long-running daemon (M-04 / AP-16). spilledPath is evaluated only on the error
// path — for the seq-allocated branch the spill happens inside run, so the path is
// not known until after run returns. The remove error is intentionally ignored: the
// boot orphan scan (orphan_scan.go) remains the backstop. The success path is left
// untouched: the file is the durable home of the committed turn's content.
func cleanupSidecarOnTxError(run func() error, spilledPath func() string) error {
	err := run()
	if err != nil {
		if path := spilledPath(); path != "" {
			_ = os.Remove(path)
		}
	}
	return err
}

// attachmentUUIDs renders the id list for the column. An id that is not a UUID is dropped
// rather than failing the append: the turn itself is the thing worth keeping, and a
// malformed reference could only ever point at an asset that does not exist. nil for an
// empty list, so the column stays NULL rather than becoming an empty array.
func attachmentUUIDs(ids []string) []pgtype.UUID {
	if len(ids) == 0 {
		return nil
	}
	out := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		parsed, err := db.ParseUUID("attachment_id", id)
		if err != nil {
			continue
		}
		out = append(out, parsed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
