package agent

import (
	"context"
	"log/slog"
	"strings"

	"github.com/chetto1983/aura/internal/agent/prompt"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/google/uuid"
)

// PreparedReasoningRequest carries one built model request together with any
// BeforeModel hook interception, so the run loop can short-circuit on a hook
// result without re-deriving the request.
type PreparedReasoningRequest struct {
	Request    llm.Request
	HookResult *ModelHookResult
}

// prepareReasoningRequest builds the model request for one round at the turn's decided
// effort, then runs the BeforeModel hooks over it.
func (a *LlmAgent) prepareReasoningRequest(
	ctx context.Context,
	budget prompt.Budget,
	round modelRound,
	effort llm.ReasoningEffort,
) (PreparedReasoningRequest, error) {
	a.lightenHistory()
	request := a.buildRequest(budget, effort)
	request.SessionID = a.sessionID
	withTurnMedia(ctx, &request)
	hookResult, err := a.transformModelRequest(ctx, &request, round.requestID)
	if err != nil {
		return PreparedReasoningRequest{}, err
	}
	return PreparedReasoningRequest{
		Request: request, HookResult: hookResult,
	}, nil
}

// lightenHistory replaces the oldest tool results of a run that has nearly filled the model's window.
// The context ladder does it between turns; inside one, forty pages read by a worker filled the window
// and ended it (lab VM, 2026-12-30). A result that carries the operator's own words stays whole.
func (a *LlmAgent) lightenHistory() {
	keepBytes, full := conversations.NearlyFull(a.history, a.lastRequest, a.cfg)
	if !full {
		return
	}
	history, replaced := conversations.LightenToolResults(a.history, keepBytes, func(content string) bool {
		return strings.Contains(content, steerMarkerOpen)
	})
	if replaced == 0 {
		return
	}
	a.history, a.lastRequest = history, conversations.RequestSize{}
	slog.Info("agent.history.lightened", "thread_id", a.sessionID, "results", replaced)
}

// sizeLastRequest keeps the provider's count of the request just answered. Call it before the answer
// joins the history.
func (a *LlmAgent) sizeLastRequest(usage llm.Usage) {
	a.lastRequest = conversations.RequestSize{}
	if usage.PromptTokens > 0 {
		a.lastRequest = conversations.RequestSize{Tokens: usage.PromptTokens, Bytes: conversations.HistoryBytes(a.history)}
	}
}

// withTurnMedia gives request the media of the turn ctx belongs to: the user's own uploads
// and the images this turn's tools produced. Every request the turn sends goes through it,
// the finalize synthesis included, or that request would say an image is attached below and
// carry none.
func withTurnMedia(ctx context.Context, request *llm.Request) {
	if projection, ok := llm.ContentProjectionFromContext(ctx); ok {
		request.ContentProjection = &projection
	}
	request.ToolMedia = llm.ToolMediaFromContext(ctx).Snapshot()
}

func (a *LlmAgent) transformModelRequest(
	ctx context.Context,
	request *llm.Request,
	requestID uuid.UUID,
) (*ModelHookResult, error) {
	prefixBefore := prefixSnapshot(request.Messages)
	result, err := a.hooks.BeforeModel(ctx, request)
	if err != nil {
		return nil, err
	}
	a.checkPrefixDrift(prefixBefore, request.Messages, requestID.String())
	return result, nil
}
