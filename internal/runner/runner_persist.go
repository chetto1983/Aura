package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync/atomic"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/cachemetrics"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// ledgerInsertTimeout bounds the tool-invocation ledger write. That write runs on a context
// detached from the caller's (see persistToolInvocationLedger), so it needs its own deadline.
const ledgerInsertTimeout = 5 * time.Second

func (r *Runner) offerConversationProjection(ctx context.Context, convID string) {
	if r == nil || r.conversationProjector == nil {
		return
	}
	identityID := identityctx.IdentityID(ctx)
	if identityID == "" {
		slog.Warn("conversation projection offer missing authenticated identity; reconciliation will repair lag")
		return
	}
	if !r.conversationProjector.OfferConversation(identityID, convID) {
		slog.Warn("conversation projection queue unavailable; reconciliation will repair lag")
	}
}

// turnTracker accumulates per-round persistence state: whether the round paused (so
// the auto-title worker is skipped), the running conversation id, and the round's
// pauses. When a round pauses on >=2 ask_user calls the agent rewrites its in-memory
// history to ONE assistant message carrying ALL the ask_user tool_calls (pass 1,
// llm_agent_pause.go pauseToolCalls), but the Runner observes one pause Event per call
// (emitPauses). To keep the persisted history wire-valid (CR-02), the pauses are
// accumulated here and the SINGLE combined assistant tool_call turn is written once
// at round end (flushPause), not one assistant turn per Event. A park round (pass 2,
// llm_agent_park.go) keeps every call in its assistant message instead, and announces
// them with its pauses in one ParkedTurn event before its siblings run.
type turnTracker struct {
	convID string
	paused bool
	// Only a real user steer delivered and persisted in this run can supersede
	// the scheduled-message decisions present in its original history.
	operatorSteered atomic.Bool
	// llmRuntime is the immutable route snapshot retained for this complete turn.
	llmRuntime llm.RuntimeSnapshot
	// userTurnSeq is the seq of the user row this run dispatched, 0 for a resumed run or a
	// branch re-run; contextKey and decision are that turn's reading, written back to the
	// row once (recordTurnDecision). userText is the message as typed, which the background
	// teacher reads (maybeTeachTurn).
	userTurnSeq      int
	contextKey       string
	userText         string
	decision         *agent.TurnDecision
	decisionRecorded bool
	// answered records that the round's assistant answer reached the store. A round ends
	// well by answering or by pausing; without either, recordInterruptedRound is what says
	// so in the conversation instead of leaving the question hanging.
	answered bool
	pauses   []*agent.AwaitingInput // the round's ask_user pauses, flushed as ONE assistant turn
	// pauseInserts are the round's paused_states rows (each with its minted token),
	// accumulated by persistPause; flushPause writes them + the single assistant ask_user
	// tool_call turn in ONE cross-store tx so a pause is exposed only after durable history (D-05).
	pauseInserts []askuser.InsertParams

	// pendingToolCalls holds the current runnable tool batch until the first result
	// arrives, when the runner can persist one assistant turn carrying the whole
	// batch before appending the matching RoleTool turns.
	pendingToolCalls []llm.ToolCall
	openToolCalls    map[string]struct{}
	toolSeq          int
	// parked records that a ParkedTurn committed the round's assistant turn and its pauses
	// (D19): the round's pause events are then no-ops and flushPause writes nothing.
	parked bool
	// persistedCalls holds the calls an assistant turn already persisted carries (D5): a park
	// round's unparked calls, or the accepted calls a continuation's prelude runs. Their Start
	// adds no assistant turn and their End appends only the tool turn.
	persistedCalls map[string]persistedCall

	// Display-only CoT accumulation (amendment #91 / fix-plan 1.12): the turn's
	// reasoning deltas joined in arrival order (interleaved spans across rounds),
	// rune-bounded by Runner.reasoningPersistMaxRunes, persisted onto the final
	// assistant answer turn. The observe/reset/read helpers live in
	// runner_reasoning_persist.go.
	reasoning           strings.Builder
	reasoningRunes      int
	reasoningTruncated  bool
	reasoningFirst      time.Time // timestamp of the turn's first reasoning delta
	reasoningLast       time.Time // timestamp of the turn's last reasoning delta
	reasoningGraph      ReasoningTraceBuilder
	lastAcceptedCapture uint64
}

func (t *turnTracker) nextToolInvocationSeq() int {
	t.toolSeq++
	return t.toolSeq
}

// persistEvent is the Event-sourced persistence seam (ADK AppendEvent-per-Event,
// D-A1-01). It persists exactly the turns a round produces and, on a pause Event,
// writes the paused_states row as the SOLE writer (T-04-19):
//
//   - a final Event (FinishReason set) → the assistant answer turn + its usage;
//   - a ParkedTurn Event → the park round's assistant turn, all its pause rows and its
//     records in one transaction, before any sibling runs (commitParkedTurn);
//   - a pause Event (Actions.AwaitingInput) → the paused_states row (SOLE writer) +
//     an accumulated pause payload; the SINGLE assistant ask_user tool_call turn
//     carrying ALL the round's calls is flushed once at round end (flushPause, CR-02),
//     so resume history carries one wire-valid assistant-with-N-tool_calls message.
//
// Streamed chunks and model tool_call announcements remain transport-only for
// conversation_turns. Executed-tool start/end facts also reconstruct the assistant
// tool_calls + RoleTool turns, while the append-only ledger stays best-effort
// observability.
func (r *Runner) persistEvent(ctx context.Context, tr *turnTracker, ev *agent.Event) error {
	if ev == nil {
		return nil
	}
	// B-12 repudiation: a mid-stream retry repudiates everything already streamed —
	// the accumulated CoT included — so the persisted reasoning mirrors what the
	// consumer actually rendered (the retry over a blank slate), never failed-attempt
	// deltas joined with their replay. The graph drops the reasoning too but keeps the
	// tools: they ran in earlier rounds and stay in the turns and the tool ledger.
	if ev.Actions.DiscardStreamed {
		tr.resetReasoning()
		tr.reasoningGraph.DiscardReasoning()
	}
	if ev.Actions.ParkedTurn != nil {
		// Durable as flushPause is: a draft's row already exists by now, and a cancelled turn
		// must not leave it without its pause.
		return r.commitParkedTurn(context.WithoutCancel(ctx), tr, ev.Actions.ParkedTurn)
	}
	if ev.Actions.AwaitingInput != nil {
		return r.persistPause(tr, ev.Actions.AwaitingInput)
	}
	if ev.Actions.SteerDelta != nil {
		return r.persistSteerTurn(ctx, tr, ev)
	}
	if ev.Actions.ToolInvocation != nil {
		r.observeReasoningTool(tr, ev)
		// A call that ran is a fact, whatever happened to the turn waiting for it: shutdown
		// cancels a web turn mid-call (spec 2026-10-12, D), and writing the call's turns and
		// ledger rows with that context lost them, leaving a start without an end and a
		// tool_call without its answer (measured on the lab VM, 2026-10-13). The same reason
		// flushPause and recordInterruptedRound write with WithoutCancel.
		durable := context.WithoutCancel(ctx)
		// Read before the turn event consumes the park round's entry for the call.
		ledger := tr.recordsLedger(ev.Actions.ToolInvocation)
		if err := r.persistToolTurnEvent(durable, tr, ev.Actions.ToolInvocation); err != nil {
			// The call ran even when its turn cannot be stored (a refused end event, a
			// failed append), so the ledger still gets the row that closes its start.
			if ledger {
				r.recordToolLedger(durable, tr, ev)
			}
			return err
		}
		if err := r.acceptMemoryCapture(durable, tr, ev); err != nil {
			return err
		}
		if ledger {
			r.recordToolLedger(durable, tr, ev)
		}
		return nil
	}
	if ev.LLMResponse != nil && ev.LLMResponse.Reasoning != "" {
		r.observeReasoning(tr, ev)
	}
	if ev.LLMResponse != nil && ev.LLMResponse.FinishReason != "" {
		if err := r.persistAssistantAnswer(ctx, tr, ev); err != nil {
			return err
		}
		sequence := tr.lastAcceptedCapture
		if r.memoryCaptures != nil {
			sequence = r.memoryCaptures.AcceptedSequence()
		}
		if err := r.flushMemoryCaptures(ctx, sequence); err != nil {
			// The answer is stored and the person waits for it: a slow memory costs what it would have
			// captured, never the answer (on Telegram the error took its place, lab VM, 2026-12-30).
			slog.Warn("runner: an answer goes out before its memory is written", "conversation_id", redact.Line(tr.convID), "err", redact.String(err.Error()))
		}
	}
	return nil
}

func (r *Runner) persistToolTurnEvent(ctx context.Context, tr *turnTracker, ti *agent.ToolInvocation) error {
	if ti == nil || ti.ToolCallID == "" {
		return nil
	}
	switch ti.Event {
	case agent.ToolInvocationStart:
		if call, persisted := tr.persistedCalls[ti.ToolCallID]; persisted {
			if err := r.startApprovedCall(ctx, call, ti.ToolCallID); err != nil {
				return err
			}
			call.started = true
			tr.persistedCalls[ti.ToolCallID] = call
			return nil
		}
		tr.addPendingToolCall(ti)
		if ti.BatchSize > 0 && ti.BatchIndex == ti.BatchSize-1 {
			if err := r.flushToolCalls(ctx, tr); err != nil {
				return err
			}
		}
		return nil
	case agent.ToolInvocationEnd:
		// The model-facing rendering, not the raw preview: a reload that dropped the
		// untrusted envelope and the steer scrub handed a page's forged <user_steer> to
		// every later turn verbatim (measured 2026-11-28). An end event carrying a result
		// but no rendering comes from a producer other than toolResultEvent, and storing
		// either field would be wrong, so it is refused.
		if ti.HistoryContent == "" && ti.ResultPreview != "" {
			return fmt.Errorf("persist tool result turn %s/%s: the event carries no model-facing content", ti.ToolName, ti.ToolCallID)
		}
		// A park round's or a prelude's call is already in its assistant turn (D5): neither the
		// repair nor a flush may write a second one.
		call, persisted := tr.persistedCalls[ti.ToolCallID]
		if !persisted {
			if _, ok := tr.openToolCalls[ti.ToolCallID]; !ok {
				// Defensive repair for an end event observed without its start: synthesize
				// the assistant call from the end payload so we never persist an orphan
				// RoleTool turn.
				tr.addPendingToolCall(ti)
			}
			if err := r.flushToolCalls(ctx, tr); err != nil {
				return err
			}
		}
		turn := conversations.AppendTurnParams{
			ConversationID: tr.convID,
			Role:           llm.RoleTool,
			Content:        ti.HistoryContent,
			ToolCallID:     ti.ToolCallID,
			Held:           ti.Held,
		}
		var err error
		if call.recordID != "" && ti.Meta[tools.MetaInBackground] != true {
			err = r.settleApprovedCall(ctx, call, turn, ti.Refused || ti.Held, callResult(ti.Status, ti.Error))
		} else {
			// A call still running in the background leaves its record running (endBackgroundCall).
			err = r.Conv.AppendTurn(ctx, turn)
		}
		if err != nil {
			return fmt.Errorf("persist tool result turn %s/%s: %w", ti.ToolName, ti.ToolCallID, err)
		}
		delete(tr.persistedCalls, ti.ToolCallID)
		delete(tr.openToolCalls, ti.ToolCallID)
		if len(tr.openToolCalls) == 0 {
			tr.openToolCalls = nil
		}
		if call.recordID != "" {
			r.releaseAfterPrelude(ctx, tr)
		}
		return nil
	default:
		return nil
	}
}

func (t *turnTracker) addPendingToolCall(ti *agent.ToolInvocation) {
	if t.openToolCalls == nil {
		t.openToolCalls = make(map[string]struct{})
	}
	if _, ok := t.openToolCalls[ti.ToolCallID]; ok {
		return
	}
	tc := llm.ToolCall{ID: ti.ToolCallID, Type: "function"}
	tc.Function.Name = ti.ToolName
	tc.Function.Arguments = ti.Arguments
	t.pendingToolCalls = append(t.pendingToolCalls, tc)
	t.openToolCalls[ti.ToolCallID] = struct{}{}
}

func (r *Runner) flushToolCalls(ctx context.Context, tr *turnTracker) error {
	if len(tr.pendingToolCalls) == 0 {
		return nil
	}
	raw, err := json.Marshal(tr.pendingToolCalls)
	if err != nil {
		return fmt.Errorf("marshal tool_calls: %w", err)
	}
	if err := r.Conv.AppendTurn(ctx, conversations.AppendTurnParams{
		ConversationID: tr.convID,
		Role:           llm.RoleAssistant,
		ToolCalls:      raw,
	}); err != nil {
		return fmt.Errorf("persist assistant tool_calls turn: %w", err)
	}
	tr.pendingToolCalls = nil
	return nil
}

// recordToolLedger writes the event's ledger row. The ledger is operational observability
// (migration 0011 header), NOT a permission system: a transient insert failure (pg hiccup,
// pool exhaustion) must NOT abort the user-facing turn, so it is logged and the turn goes
// on. Contrast persistPause/persistAssistantAnswer, which gate durable history and stay
// turn-fatal.
func (r *Runner) recordToolLedger(ctx context.Context, tr *turnTracker, ev *agent.Event) {
	if err := r.persistToolInvocationLedger(ctx, tr, ev); err != nil {
		ti := ev.Actions.ToolInvocation
		slog.Warn("tool invocation ledger insert failed (continuing)",
			"tool", ti.ToolName, "tool_call_id", ti.ToolCallID, "event", ti.Event, "err", err)
	}
}

func (r *Runner) persistToolInvocationLedger(ctx context.Context, tr *turnTracker, ev *agent.Event) error {
	if r.toolInvocations == nil {
		// A nil ledger is a logged no-op, not a turn-killer: the ledger is observability,
		// not a required dependency for a turn that dispatches a tool. The prod
		// composition root injects one; a context without it (a test, a degraded boot)
		// simply does not record the forensic fact.
		slog.Warn("tool invocation ledger not wired; skipping ledger insert",
			"tool", ev.Actions.ToolInvocation.ToolName)
		return nil
	}
	ti := ev.Actions.ToolInvocation
	// The gateway is the sole writer of `start` rows wherever it reserves, and it has to be:
	// Reserve INSERTs the start under the UNIQUE (conversation_id, request_id, tool_call_id,
	// event_kind) index with ON CONFLICT DO NOTHING and reads the rows-affected count AS the
	// idempotency key (GATE-03/04). A second writer of that row destroys the key.
	//
	// This observer was that second writer and it won the race: the agent yields start events
	// BEFORE executing, so the cockpit can show the call as running, which put this row in
	// first. The gateway then read its own conflict as "someone already holds this slot",
	// found no end to replay, and refused to run the tool — every mutating tool call under a
	// strict profile failed that way. Measured on the appliance: each denied call had a start
	// row with an EMPTY meta, and the gateway's reservationStart always stamps
	// gateway_verdict/gateway_tier/reservation, so the row was this one's.
	//
	// Nothing is lost when it is skipped: the gateway's start carries the same arguments plus
	// the verdict and tier, and the `end` written below is unchanged. Under dev/local_trusted
	// the gateway writes nothing at all (SC-4), so the flag is false and this observer stays
	// the only writer.
	if ti.Event == agent.ToolInvocationStart && r.gatewayOwnsToolStarts {
		return nil
	}
	e := toolinvocations.Event{
		ConversationID: tr.convID,
		RequestID:      ev.RequestID.String(),
		ToolCallID:     ti.ToolCallID,
		ToolName:       ti.ToolName,
		Event:          ti.Event,
		Seq:            tr.nextToolInvocationSeq(),
		Timestamp:      toolInvocationTimestamp(ti, ev.Timestamp),
		StartedAt:      timePtrValue(ti.StartedAt),
		EndedAt:        timePtrValue(ti.EndedAt),
		DurationMS:     ti.DurationMS,
		// Arguments/ResultPreview are forwarded as-observed; the store's toParams seam
		// caps them to a byte ceiling and runs RedactForLedger over them BEFORE the
		// durable column (WR-02), so a secret the model placed on a command line lands
		// as [REDACTED] in the un-deletable ledger. The redaction lives at the store
		// boundary (store.go toParams) so it covers every emitter, not just this one.
		Arguments:         ti.Arguments,
		ArgsBytes:         ti.ArgsBytes,
		Status:            ti.Status,
		Error:             ti.Error,
		ResultPreview:     ti.ResultPreview,
		PreviewBytes:      ti.PreviewBytes,
		ResultBytes:       ti.ResultBytes,
		ResultTruncated:   ti.ResultTruncated,
		ResultSidecarPath: ti.ResultSidecarPath,
		ExitCode:          ti.ExitCode,
		Meta:              ledgerMeta(ti),
	}
	// Detached from ctx with a bound of its own. This row is the `end` that closes the
	// gateway's reservation, and the most common way to reach it is a turn that has just
	// been abandoned — page reload, dropped SSE, per-call timeout. Writing it on the
	// caller's context meant the end was lost exactly when it mattered, leaving the `start`
	// orphaned: the next dispatch of that same (conversation, request, tool_call) then found
	// the slot held with no recorded outcome. Recording that an effect happened must not be
	// cancellable by whatever cancelled the turn.
	insertCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ledgerInsertTimeout)
	defer cancel()
	if err := r.toolInvocations.Insert(insertCtx, e); err != nil {
		return fmt.Errorf("persist tool invocation %s/%s: %w", ti.ToolName, ti.ToolCallID, err)
	}
	return nil
}

// ledgerMeta is the meta of the runner's own row. A refused call carries the gateway's deny
// verdict here as on recordDenyFact's row: that insert is best-effort, both writers use
// ON CONFLICT DO NOTHING, and a reload reads the refusal from whichever row landed (spec
// 2026-10-12). The agent's map is copied, never written.
func ledgerMeta(ti *agent.ToolInvocation) map[string]any {
	if !ti.Refused {
		return ti.Meta
	}
	meta := make(map[string]any, len(ti.Meta)+1)
	maps.Copy(meta, ti.Meta)
	meta["gateway_verdict"] = string(gateway.Deny)
	return meta
}

func timePtrValue(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.UTC()
}

func toolInvocationTimestamp(ti *agent.ToolInvocation, fallback time.Time) time.Time {
	if ti.Event == agent.ToolInvocationStart && ti.StartedAt != nil {
		return ti.StartedAt.UTC()
	}
	if ti.Event == agent.ToolInvocationEnd && ti.EndedAt != nil {
		return ti.EndedAt.UTC()
	}
	return fallback.UTC()
}

// persistAssistantAnswer persists the terminal assistant answer turn with its
// per-turn usage (read off the final Event's StateDelta, mirroring chat_render.go)
// plus the turn's accumulated display-only reasoning (amendment #91): the bounded
// CoT + first→last delta wall time land on the same row, "" / 0 mapping to NULL.
//
// Consistency contract: the assistant turn, conversation aggregate update, and
// cache_metrics row are persisted through the conversation store's atomic
// assistant-write seam. A metric failure rolls the turn back, so callers never see a
// failed turn while the conversation history already contains the answer.
func (r *Runner) persistAssistantAnswer(ctx context.Context, tr *turnTracker, ev *agent.Event) error {
	u := usageFromStateDelta(ev.Actions.StateDelta)
	runtime := r.trackerLLMSnapshot(tr)
	// Prefer the provider's wire-reported cost (D-18); fall back to the rate resolved
	// at boot from /models (D-23, amendment #93) when the provider omits it, so a priced
	// turn never persists $0 while the displayed footer (same llm.CostUSD precedence)
	// shows the computed price. A turn with no honest price (an unresolved model, an
	// unpriced Claude turn: llm.TurnCostUSD) adds nothing to the conversation's total and
	// is counted in its unpriced_turns, and is NULL in cache_metrics: every spend read
	// says what its sum leaves out.
	cost, priced := llm.TurnCostUSD(runtime.Config.Provider, runtime.Config.Prices, runtime.Config.Model, u)
	var metricCost *float64
	if priced {
		metricCost = &cost
	}
	reasoning, reasoningDurationMS := tr.persistedReasoning()
	turn := conversations.AppendTurnParams{
		ConversationID: tr.convID,
		Role:           llm.RoleAssistant,
		Content:        ev.LLMResponse.Content,
		// The bill and the fill, both persisted: PromptTokens sums the round's calls
		// (each one is charged and each re-sends the prefix) while ContextTokens is the
		// prompt of the FINAL call — the only one of the two that describes the window.
		InputTokens:         u.PromptTokens,
		ContextTokens:       u.ContextTokens,
		OutputTokens:        u.CompletionTokens,
		CachedTokens:        u.CachedTokens,
		CostUSD:             cost,
		CostUnknown:         !priced,
		Reasoning:           reasoning,
		ReasoningDurationMS: reasoningDurationMS,
	}
	metric, err := r.cacheMetricParams(tr.convID, 0, u, metricCost)
	if err != nil {
		return err
	}
	if err := r.Conv.AppendAssistantTurnWithCacheMetric(ctx, turn, metric); err != nil {
		return fmt.Errorf("persist assistant answer: %w", err)
	}
	r.commitSourceTurn(ctx, tr, ev)
	r.recordTurnDecision(ctx, tr)
	r.offerConversationProjection(ctx, tr.convID)
	tr.answered = true
	return nil
}

// cacheMetricParams builds the per-turn cache_metrics row from the already-computed
// llm.Usage + cost, nil when the turn has no honest price. A nil cacheMetrics is a wiring bug, not a silent skip: the prod
// composition root MUST inject a Store, so the metric path is never unwired without
// notice.
func (r *Runner) cacheMetricParams(convID string, seq int, u llm.Usage, cost *float64) (sqlc.InsertCacheMetricParams, error) {
	if r.cacheMetrics == nil {
		return sqlc.InsertCacheMetricParams{}, fmt.Errorf("persist cache metric: cacheMetrics store is nil (composition root must inject one)")
	}
	p, err := cachemetrics.NewInsertParams(cachemetrics.MetricParams{
		ConversationID: convID,
		Seq:            seq,
		PromptTokens:   u.PromptTokens,
		CachedTokens:   u.CachedTokens,
		CostUSD:        cost,
	})
	if err != nil {
		return sqlc.InsertCacheMetricParams{}, fmt.Errorf("persist cache metric: %w", err)
	}
	return p, nil
}

// usageFromStateDelta reconstructs the per-turn llm.Usage the LlmAgent stamped into
// the final Event's StateDelta (mirrors cmd/aura/chat_render.go usageFromStateDelta;
// duplicated here so the runner package does not import cmd/aura).
func usageFromStateDelta(d map[string]any) llm.Usage {
	if d == nil {
		return llm.Usage{}
	}
	u := llm.Usage{
		PromptTokens:     anyInt(d["prompt_tokens"]),
		CompletionTokens: anyInt(d["completion_tokens"]),
		CachedTokens:     anyInt(d["cache_hit_tokens"]),
		// The FILL, alongside the bill. The event has carried it since the gauge started
		// reading it live (llm_agent_events.go), and this reconstruction quietly left it
		// out — so the column added to store it was written as 0 on every turn, and a
		// reloaded conversation kept falling back to the summed prompt. The two are the
		// same number on a single-call round, which is why the omission was invisible
		// until a tool round made them differ.
		ContextTokens: anyInt(d["context_tokens"]),
	}
	if c, ok := anyFloat(d["cost_usd"]); ok {
		u.Cost = &c
	}
	return u
}

func anyInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		// A UseNumber decoder or a jsonb round-trip widens token counts to
		// json.Number (M-07); parse it instead of silently zeroing the usage row.
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
		return 0
	default:
		return 0
	}
}

// anyFloat mirrors anyInt's type set and adds a json.Number case (IN-03): the
// StateDelta is decoded with UseNumber (event.go), so cost_usd can arrive as a
// json.Number rather than a float64. Without the json.Number/int64 cases a priced
// turn would silently fall back to the price table instead of using the wire cost.
func anyFloat(v any) (float64, bool) {
	switch f := v.(type) {
	case float64:
		return f, true
	case int:
		return float64(f), true
	case int64:
		return float64(f), true
	case json.Number:
		n, err := f.Float64()
		return n, err == nil
	default:
		return 0, false
	}
}
