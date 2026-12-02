// approve.go holds what the gateway's approval reading shares with its refusals:
// responder-presence detection, the card's question and argument-key summary, the tool's
// description of its target, and the terminal deny-fact recorder. Approval is host-side
// only: no tool schema exposes it (D-03c), and the host parks a call that needs the
// operator before it is dispatched, so the model never relays an approval.
package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/scoring"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// responderCtxKey marks a ctx as an interactive session with a positively-known human
// responder (a live CLI REPL / cockpit SSE subscriber / live Telegram chat). A cron run and a
// background delegation never carry it, so responderPresent defaults to false → a gated call
// is denied there unless the identity holds an "always" grant for it (D-03a, ADR 0041).
// A synchronous swarm worker inherits it from the turn that spawned it: see personPresent.
type responderCtxKey struct{}

// WithResponder marks ctx as an interactive session with a live human responder. The
// interactive composition root (the runner) sets it; the headless roots (cron
// agent_job, swarm child) never do — so a call that needs the operator is denied there.
func WithResponder(ctx context.Context) context.Context {
	return context.WithValue(ctx, responderCtxKey{}, true)
}

// responderPresent reports whether an interactive human responder is positively known
// on ctx. The default is DENY (D-03a): the absence of the marker means "no responder",
// never "assume one" — a mistaken pause hangs a headless run.
func responderPresent(ctx context.Context) bool {
	v, _ := ctx.Value(responderCtxKey{}).(bool)
	return v
}

// HasResponder reports whether a live owner can review a parked call.
// Headless agent roots must fail closed instead of creating an unanswerable draft.
func HasResponder(ctx context.Context) bool { return responderPresent(ctx) }

// describeTarget asks the tool what the parked call acts on and returns the answer through
// approvalLine, ready to show on the card.
func describeTarget(ctx context.Context, d tools.ApprovalDescriber, rawArgs json.RawMessage) (string, error) {
	if d == nil {
		return "", nil
	}
	target, err := d.DescribeForApproval(ctx, rawArgs)
	if err != nil {
		return "", err
	}
	return approvalLine(target), nil
}

// ResolvedApproval is a standing session grant: who granted it, for the reservation that a
// call it covers records.
type ResolvedApproval struct {
	Approved   bool
	OperatorID string
}

// gatewayApprovalQuestion is the card's canonical question: the tool name, the tier and the
// sorted top-level argument KEYS, never their values, so a secret-bearing argument never
// reaches the card or the pending list.
func gatewayApprovalQuestion(spec tools.Spec, tier scoring.RiskTier, rawArgs json.RawMessage) string {
	return fmt.Sprintf(
		"Approve %s (risk=%s)?\nThis mutating action is WITHHELD until you accept.\nargs: %s",
		spec.Name, tier, argKeySummary(rawArgs))
}

// maxArgKeySummaryBytes is the approval card's limit on its args parameter
// (approvaltext's maxArgsBytes): a longer summary makes the whole card invalid.
const maxArgKeySummaryBytes = 1024

// argKeySummary renders the sorted top-level argument keys (NOT values — secret-safe) so
// the operator sees the shape of the parked action without any secret value surfacing.
// A key is the model's own text, so each one is cut to one line by approvalLine. The list is
// cut at a key boundary to fit the card, so a cut never splits a rune.
func argKeySummary(rawArgs json.RawMessage) string {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(rawArgs, &obj); err != nil || len(obj) == 0 {
		return "(none)"
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, approvalLine(k))
	}
	sort.Strings(keys)
	if summary := strings.Join(keys, ", "); len(summary) <= maxArgKeySummaryBytes {
		return summary
	}
	const elided = ", …"
	var b strings.Builder
	for _, k := range keys {
		next := k
		if b.Len() > 0 {
			next = ", " + k
		}
		if b.Len()+len(next)+len(elided) > maxArgKeySummaryBytes {
			break
		}
		b.WriteString(next)
	}
	b.WriteString(elided)
	return b.String()
}

// denyMarkers is the meta of a deny fact: the verdict, the call's tier and the refusal's markers.
func denyMarkers(tier scoring.RiskTier, marker map[string]any) map[string]any {
	meta := map[string]any{
		"gateway_verdict": string(Deny),
		"gateway_tier":    string(tier),
	}
	maps.Copy(meta, marker)
	return meta
}

// stampScheduledRun names the scheduled run a ledger row belongs to, so a refusal in a run is
// found by its run like the run's other rows, and a trial never reads a run's row as evidence.
func stampScheduledRun(ctx context.Context, meta map[string]any) {
	if runID := tools.ScheduledRunID(ctx); runID != "" {
		meta["scheduled_run_id"] = runID
	}
}

// recordDenyFact durably records a refusal as a TERMINAL `end` row (event_kind='end',
// status='error') keyed on the ORIGINATING conversation UUID (D-03 point 1 / GATE-01). These
// refusals write it: the headless/production degraded deny (reason=no_approver), an
// identity's deny policy (reason=policy), an outbound send no review covers
// (reason=message_review), a person's verb in a run with no person (reason=needs_person), a
// call that needs the operator but was not parked for one (reason=approval_not_parked) and a
// scheduled run's call its consent does not cover (reason=outside_consent, recipient or
// domain); marker carries which, and a scheduled run's fact names its run. This is the only legal
// terminal shape (migration 0011 event_kind ∈ {'start','end'}); because the call never
// executes, a lone `end` row is correct — the 35-05 reconciler's start∧¬end anti-join never
// flags it, and a denied triple never later executes (a model retry yields a fresh
// tool_call_id), so it never collides with a future start/end. A store or key failure is a
// WARN: the denial itself still stands (fail-closed) — only the audit fact is best-effort.
func (g *Gateway) recordDenyFact(ctx context.Context, spec tools.Spec, key ReservationKey, tier scoring.RiskTier, message string, marker map[string]any) {
	if g.store == nil {
		return
	}
	meta := denyMarkers(tier, marker)
	stampScheduledRun(ctx, meta)
	ev := toolinvocations.Event{
		ConversationID: key.ConversationID,
		RequestID:      key.RequestID,
		ToolCallID:     key.ToolCallID,
		ToolName:       spec.Name,
		Event:          toolinvocations.EventEnd,
		EndedAt:        time.Now().UTC(),
		Status:         "error",
		Error:          message,
		Meta:           meta,
	}
	if err := g.store.Insert(ctx, ev); err != nil {
		slog.Warn("gateway: deny fact insert failed",
			"tool", spec.Name, "conversation_id", key.ConversationID, "reason", marker["reason"], "err", err)
	}
}
