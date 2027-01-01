package agent

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/llm"
)

// runApprovedCalls runs the accepted calls of the parked turn this run continues, as one
// dispatch batch, before the first model call (D3, D4.4). The dispatch yields every Start before
// anything executes, so a run cancel leaves no record accepted.
//
// The accept authorizes this dispatch's context only (AD-M4): the loop's ic never carries it, so
// a later round that emits the same call again is reviewed again. The parked assistant turn is
// already in the loaded history, so only the calls' results are appended. The dispatch runs in
// park-round mode: a dedup trip answers through the stream instead of recovering or finalizing
// ahead of the model, which would leave a started call without its result.
func (a *LlmAgent) runApprovedCalls(ic InvocationContext, spanID [8]byte, requestID string,
	acc *turnUsage, yield func(*Event, error) bool,
) (stop bool, infraErr error) {
	calls := make([]llm.ToolCall, len(a.approvedCalls))
	a.approvedRun = make(map[string]tools.ApprovedCall, len(a.approvedCalls))
	defer func() { a.approvedRun = nil }()
	for i, approved := range a.approvedCalls {
		calls[i] = llm.ToolCall{ID: approved.ToolCallID, Type: "function"}
		calls[i].Function.Name = approved.ToolName
		calls[i].Function.Arguments = string(approved.Arguments)
		a.approvedRun[approved.ToolCallID] = approved
	}
	ic = ic.WithContext(tools.WithApprovedCalls(ic.Ctx, a.approvedCalls))
	return a.dispatchCalls(ic, spanID, requestID, calls, acc, yield, true)
}

// approvedFilesChanged refuses an accepted call whose files are not the ones its card showed. execTool
// asks before the gateway claims the call's operation: two accepted cards of one turn can share that
// claim, and the refusal of one would spend it for the other.
func approvedFilesChanged(ctx context.Context, tool tools.Tool, args json.RawMessage) error {
	binder, ok := tool.(tools.FileBinder)
	if _, accepted := tools.ApprovedCallFor(ctx); !ok || !accepted {
		return nil
	}
	files, err := binder.BindFiles(ctx, args)
	if ctx.Err() != nil {
		return tools.ErrRunStopped
	}
	return tools.CheckApprovedFiles(ctx, files.Binding, err)
}

// approvedHookRefusal answers an accepted call that a BeforeTool hook rewrote or refused (D22,
// AM-6): the accept covers the call the operator saw, so the call is never swapped for the hook's,
// and the model reads that it did not run.
func approvedHookRefusal(c tools.ApprovedCall) tools.ToolResult {
	text := "A hook stopped the approved call " + strings.TrimSpace(c.ToolName+" "+c.Brief) + "; it was not run."
	return tools.ToolResult{Preview: text, Bytes: len(text)}
}
