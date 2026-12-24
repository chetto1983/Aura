package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/mcp"
)

// hadNoEffect reports a failure that provably changed nothing: the call was stopped before Execute
// or before it was sent, or its server said so. Every other failure leaves open whether the call acted.
func hadNoEffect(err error) bool {
	var callErr *mcp.ToolCallError
	return errors.Is(err, ErrToolNotExecuted) || errors.Is(err, mcp.ErrNotSent) ||
		(errors.As(err, &callErr) && callErr.DeterministicNoEffect())
}

// unconfirmed marks the failure of a call that may have acted: any failure of a message, since a
// second send cannot be taken back, and a write its own context stopped. Another write's failure
// stays the plain one its tool gave. The gateway keeps such a message, so nothing repeats it.
func (a *LlmAgent) unconfirmed(ctx context.Context, spec tools.Spec, args json.RawMessage, err error) error {
	if err == nil || hadNoEffect(err) || tools.IsUnconfirmed(err) {
		return err
	}
	switch {
	case gateway.MessageFields(spec, args) != nil:
		a.gateway.SendUnconfirmed(ctx, a.ledgerConvID, spec, args)
		return &tools.UnconfirmedError{Err: err, Message: true}
	case spec.Mutating && ctx.Err() != nil:
		return &tools.UnconfirmedError{Err: err}
	default:
		return err
	}
}

// confirmedTool is a tool whose failures say when the call may have acted. It wraps Execute, so a
// call that left its turn answers tool_poll and its completion with the same error.
type confirmedTool struct {
	tools.Tool
	agent *LlmAgent
}

func (t confirmedTool) Execute(ctx context.Context, args json.RawMessage) (res tools.ToolResult, err error) {
	if gateway.MessageFields(t.Spec(), args) != nil {
		defer func() {
			if value := recover(); value != nil {
				recordRecoveredPanic("message_send")
				err = t.agent.unconfirmed(ctx, t.Spec(), args, fmt.Errorf("panic: %v", value))
			}
		}()
	}
	res, err = t.Tool.Execute(ctx, args)
	return res, t.agent.unconfirmed(ctx, t.Spec(), args, err)
}
