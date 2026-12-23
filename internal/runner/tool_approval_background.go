package runner

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// inBackground tells the open records whose calls left their turn and still run: the model was
// answered that they are in progress, so nothing of the conversation waits for them. A call still in
// its turn has no answer yet.
func (r *Runner) inBackground(ctx context.Context, owner string, open []toolapprovals.Record) (func(toolapprovals.Record) bool, error) {
	var ids []string
	for _, rec := range open {
		if rec.Status != toolapprovals.StatusRunning || !r.backgroundCalls.Running(rec.ConversationID, rec.ToolCallID) {
			continue
		}
		answered, err := r.toolApprovals.ResultCommitted(ctx, owner, rec)
		if err != nil {
			return nil, err
		}
		if answered {
			ids = append(ids, rec.ID)
		}
	}
	return func(rec toolapprovals.Record) bool { return slices.Contains(ids, rec.ID) }, nil
}

// endBackgroundCall closes the record of an accepted call that ended in the background, whatever
// ended it. The turn it left is over, and so may be the run's context. A record it cannot close is
// recovered as unknown by the next turn or the sweep, once the call no longer runs.
func (r *Runner) endBackgroundCall(ctx context.Context, call tools.ApprovedCall, res tools.ToolResult, callErr error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backgroundWriteTimeout)
	defer cancel()
	owner := identityctx.IdentityID(ctx)
	running, err := r.toolApprovals.Running(ctx, owner)
	if err == nil {
		i := slices.IndexFunc(running, func(rec toolapprovals.Record) bool { return rec.PauseToken == call.PauseToken })
		if i < 0 {
			return // recovered already
		}
		err = r.toolApprovals.Finish(ctx, owner, running[i].ID, callResult(gateway.CallStatus(res, callErr)))
	}
	if err != nil && !errors.Is(err, toolapprovals.ErrUnavailable) {
		slog.Error("runner: the record of an approved call that ended in the background stays open",
			"conv", redact.Line(call.ConversationID), "call", redact.Line(call.ToolCallID), "err", redact.Line(err.Error()))
	}
}
