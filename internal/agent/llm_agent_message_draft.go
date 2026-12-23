package agent

import (
	"context"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/messagedrafts"
)

// ReviewedMessageOutcome is the draft status a reviewed send ends in: sent, failed when the call
// provably had no effect (stopped before Execute, or the server said so), else uncertain. A send
// that may have happened is never retried.
func ReviewedMessageOutcome(err error) (messagedrafts.Status, string) {
	if err == nil {
		return messagedrafts.StatusSent, "ok"
	}
	if hadNoEffect(err) {
		return messagedrafts.StatusFailed, "no_effect"
	}
	return messagedrafts.StatusUncertain, "unknown_effect"
}

// ExecuteReviewedMessage re-enters the normal gateway PEP with the durable
// one-send claim and the exact arguments the operator reviewed.
//
// It runs outside any model loop, under the scheduler's operation, so the
// dispatch is its own single model round: deriveToolOperationContext refuses to derive a
// child operation without one. Before the round was declared here, every approved send
// failed there, ahead of the gateway and the transport (measured on 2026-10-05).
//
// No Runner reads its events, so the gateway must close the ledger row it opens: unmarked, every
// reviewed send kept a bare `start` that the reconciler later stamped as a crash-orphaned error
// over a delivered message (measured on 2026-11-12).
func ExecuteReviewedMessage(ctx context.Context, tool tools.Tool, policy *gateway.Gateway, claim messagedrafts.Draft, runDir string, previewCap int) (tools.ToolResult, error) {
	ctx = tools.WithUnobservedDispatch(ctx)
	ctx = tools.WithRequestID(ctx, claim.ID)
	ctx = tools.WithToolCallContext(ctx, claim.ConversationID, claim.ToolCallID, runDir, previewCap)
	ctx = gateway.WithReviewedMessageDraft(ctx, claim)
	ctx = withModelRound(ctx, modelRound{ordinal: 1})
	a := &LlmAgent{gateway: policy, ledgerConvID: claim.ConversationID}
	return a.execTool(ctx, tool, true, claim.EffectiveArgs)
}
