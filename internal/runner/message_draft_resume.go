package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
)

// MessageDraftResolution returns only a disposition and continuation decision.
// The API reads the owner's review projection separately from the draft store.
type MessageDraftResolution struct {
	Status    messagedrafts.Status
	Directive ResolveDirective
}

// ListMessageDrafts joins draft rows to durable pending pauses. A failed pause
// commit can leave an orphan draft; it is never shown as actionable. Terminal
// drafts with an unresolved answer remain visible for safe completion on reload.
func (r *Runner) ListMessageDrafts(ctx context.Context, conversationID string) ([]messagedrafts.Draft, error) {
	ownerID := identityctx.IdentityID(ctx)
	if ownerID == "" || r.messageDrafts == nil || r.pause == nil {
		return nil, messagedrafts.ErrUnavailable
	}
	pendings, err := r.pause.ListPending(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	active, err := r.messageDrafts.ListPending(ctx, ownerID, conversationID)
	if err != nil {
		return nil, err
	}
	return pausedDrafts(ctx, ownerID, pendings, active, r.messageDrafts.Reconcile)
}

// identityPauseLister is the cross-conversation pause read; *askuser.Store has it, the
// PauseStore fakes need not.
type identityPauseLister interface {
	ListPendingAllForIdentity(ctx context.Context, identityID string, limit int) ([]askuser.Pending, error)
}

// ListPendingMessageDraftsForIdentity returns the caller's drafts still waiting for review in
// every conversation, each joined to its durable pause.
func (r *Runner) ListPendingMessageDraftsForIdentity(ctx context.Context, limit int) ([]messagedrafts.Draft, error) {
	ownerID := identityctx.IdentityID(ctx)
	lister, ok := r.pause.(identityPauseLister)
	if ownerID == "" || r.messageDrafts == nil || !ok {
		return nil, messagedrafts.ErrUnavailable
	}
	return pendingDraftsForIdentity(ctx, ownerID, limit, lister, r.messageDrafts)
}

// identityDraftReader is the part of *messagedrafts.Store the cross-conversation read uses.
type identityDraftReader interface {
	ListPendingForIdentity(ctx context.Context, ownerID string) ([]messagedrafts.Draft, error)
	Reconcile(ctx context.Context, ownerID, draftID string) (messagedrafts.Draft, error)
}

type reconcileDraft func(ctx context.Context, ownerID, draftID string) (messagedrafts.Draft, error)

// pendingDraftsForIdentity reads the pauses before the drafts, so a draft resolved between the
// two reads is reconciled to its terminal status and left out.
func pendingDraftsForIdentity(ctx context.Context, ownerID string, limit int, pauses identityPauseLister, store identityDraftReader) ([]messagedrafts.Draft, error) {
	pendings, err := pauses.ListPendingAllForIdentity(ctx, ownerID, limit)
	if err != nil {
		return nil, err
	}
	active, err := store.ListPendingForIdentity(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	drafts, err := pausedDrafts(ctx, ownerID, pendings, active, store.Reconcile)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(drafts, func(draft messagedrafts.Draft) bool {
		return draft.Status != messagedrafts.StatusPending
	}), nil
}

// pausedDrafts keeps, for each review pause, the draft it names when the draft belongs to the
// same conversation and tool call: the match the resolve path requires (pendingForMessageDraft).
// A draft missing from the active read is reconciled; one that no longer exists for the owner
// is skipped.
func pausedDrafts(ctx context.Context, ownerID string, pendings []askuser.Pending, active []messagedrafts.Draft, reconcile reconcileDraft) ([]messagedrafts.Draft, error) {
	activeByID := make(map[string]messagedrafts.Draft, len(active))
	for _, draft := range active {
		activeByID[draft.ID] = draft
	}
	drafts := make([]messagedrafts.Draft, 0)
	for _, pending := range pendings {
		id, ok := messagedrafts.PauseDraftID(pending.ResumeContext)
		if !ok {
			continue
		}
		draft, found := activeByID[id]
		if !found {
			var err error
			draft, err = reconcile(ctx, ownerID, id)
			if errors.Is(err, messagedrafts.ErrUnavailable) {
				continue
			}
			if err != nil {
				return nil, err
			}
		}
		if draft.ConversationID == pending.ConversationID && draft.ToolCallID == pending.ToolCallID {
			drafts = append(drafts, draft)
		}
	}
	return drafts, nil
}

// ResolveMessageDraft consumes one owner-scoped review. A terminal draft whose
// answer commit failed may be finalized again, but no terminal draft is dispatched
// again. The message draft CAS is the one-send boundary.
func (r *Runner) ResolveMessageDraft(ctx context.Context, draftID, action string, overrides json.RawMessage) (MessageDraftResolution, error) {
	if r.messageDrafts == nil || r.pause == nil || r.resumeCommitter == nil {
		return MessageDraftResolution{}, messagedrafts.ErrUnavailable
	}
	ownerID := identityctx.IdentityID(ctx)
	if ownerID == "" || (action != "send" && action != "decline") {
		return MessageDraftResolution{}, messagedrafts.ErrUnavailable
	}
	draft, err := r.messageDrafts.Get(ctx, ownerID, draftID)
	if err != nil {
		return MessageDraftResolution{}, err
	}
	unlock, err := r.tryLockUnlessHeld(ctx, draft.ConversationID)
	if err != nil {
		return MessageDraftResolution{}, err
	}
	defer unlock()
	draft, err = r.messageDrafts.Reconcile(ctx, ownerID, draftID)
	if err != nil {
		return MessageDraftResolution{}, err
	}
	pending, err := r.pendingForMessageDraft(ctx, draft)
	if err != nil {
		return MessageDraftResolution{}, err
	}

	content := ""
	if draft.Scheduled() {
		draft, content, err = r.resolveScheduledMessage(ctx, ownerID, draft, action, overrides)
		if err != nil {
			return MessageDraftResolution{}, err
		}
	} else {
		draft, content, err = r.resolveImmediateMessage(ctx, ownerID, draft, action, overrides)
		if err != nil {
			return MessageDraftResolution{}, err
		}
	}

	resumeAction := askuser.ActionAccept
	if action == "decline" {
		resumeAction = askuser.ActionDecline
	}
	claim := r.resumeClaim(pending.Token, pending, ResponseInput{Action: resumeAction, Content: content})
	// The ordinary decline marker refers to answering a question. This pause was
	// a send request, so the tool result must state that no message was sent.
	claim.Turn.Content = content
	// A reload reads the mark, not the text: without it a declined message shows as completed.
	claim.Turn.Held = action == "decline"
	claim.Answer.Content = content
	if err := r.resumeCommitter.CommitResume(ctx, claim); err != nil {
		return MessageDraftResolution{}, fmt.Errorf("commit message review answer: %w", err)
	}
	r.releaseAfterClaims(ctx, draft.ConversationID, claim)
	remaining, err := r.remainingPending(ctx, draft.ConversationID)
	if err != nil {
		return MessageDraftResolution{}, err
	}
	return MessageDraftResolution{Status: draft.Status, Directive: classifyResolve(pending, resumeAction, remaining)}, nil
}

// resolveImmediateMessage answers the review of a draft sent now: send claims it and runs the
// trusted tool once, decline declines it. It returns the draft and the tool answer.
func (r *Runner) resolveImmediateMessage(ctx context.Context, ownerID string, draft messagedrafts.Draft, action string, overrides json.RawMessage) (messagedrafts.Draft, string, error) {
	var err error
	content := ""
	switch action {
	case "decline":
		if draft.Status == messagedrafts.StatusPending {
			draft, err = r.messageDrafts.Decline(ctx, ownerID, draft.ID)
			if err != nil {
				return draft, "", err
			}
		}
		if draft.Status != messagedrafts.StatusDeclined && draft.Status != messagedrafts.StatusExpired {
			return draft, "", messagedrafts.ErrUnavailable
		}
		if draft.Status == messagedrafts.StatusExpired {
			content = "message review expired without sending"
		} else {
			content = "user declined to send the message"
		}
	case "send":
		if draft.Status == messagedrafts.StatusPending {
			if r.registry == nil {
				return draft, "", messagedrafts.ErrUnavailable
			}
			tool, ok := r.registry.Get(draft.RegisteredToolName)
			if !ok {
				return draft, "", messagedrafts.ErrUnavailable
			}
			spec := tool.Spec()
			target, trusted := messagedrafts.TrustedOutboundTarget(spec)
			if !trusted || target != draft.Target || spec.Name != draft.RegisteredToolName {
				return draft, "", messagedrafts.ErrUnavailable
			}
			draft, err = r.messageDrafts.ClaimSend(ctx, ownerID, draft.ID, overrides)
			if err != nil {
				return draft, "", err
			}
			result, executeErr := agent.ExecuteReviewedMessage(ctx, tool, r.gateway, draft, r.runDir, r.previewCap)
			status, code := agent.ReviewedMessageOutcome(executeErr)
			if executeErr != nil {
				slog.Warn("message review: send did not complete",
					"draft_id", draft.ID, "status", status, "outcome", code, "detail", reviewedSendFailureDetail(executeErr))
			}
			// The HTTP request can disappear after the sidecar has sent. Preserve the
			// disposition on a bounded detached context so retry never dispatches.
			outcomeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			draft, err = r.messageDrafts.MarkOutcome(outcomeCtx, ownerID, draft.ID, status, code)
			cancel()
			if err != nil {
				return draft, "", fmt.Errorf("record message dispatch outcome: %w", err)
			}
			if executeErr == nil {
				content = result.Preview
			}
		}
		if draft.Status != messagedrafts.StatusSent && draft.Status != messagedrafts.StatusFailed && draft.Status != messagedrafts.StatusUncertain {
			return draft, "", messagedrafts.ErrUnavailable
		}
		if content == "" {
			content = reviewedMessageAnswer(draft.Status)
		}
		if draft.Status != messagedrafts.StatusFailed {
			content = withOperatorEdits(draft, content)
		}
	}
	return draft, content, nil
}

// withOperatorEdits puts the fields the review changed ahead of the answer, so the model knows
// what went out rather than what it asked for.
func withOperatorEdits(draft messagedrafts.Draft, answer string) string {
	if note := draft.OperatorEdits(); note != "" {
		return note + "\n\n" + answer
	}
	return answer
}

func (r *Runner) pendingForMessageDraft(ctx context.Context, draft messagedrafts.Draft) (askuser.Pending, error) {
	pendings, err := r.pause.ListPending(ctx, draft.ConversationID)
	if err != nil {
		return askuser.Pending{}, err
	}
	for _, pending := range pendings {
		id, ok := messagedrafts.PauseDraftID(pending.ResumeContext)
		if ok && id == draft.ID && pending.ToolCallID == draft.ToolCallID && pending.ConversationID == draft.ConversationID {
			return pending, nil
		}
	}
	return askuser.Pending{}, messagedrafts.ErrUnavailable
}

// reviewedSendFailureDetail says why a reviewed send did not complete without logging the
// message. A failure before dispatch comes from Aura's own operation and policy checks and
// carries no message content; one from the transport or the server may echo the recipient
// or the text, so only its type is logged.
func reviewedSendFailureDetail(err error) string {
	if errors.Is(err, agent.ErrToolNotExecuted) {
		return err.Error()
	}
	return fmt.Sprintf("error type %T", err)
}

func reviewedMessageAnswer(status messagedrafts.Status) string {
	switch status {
	case messagedrafts.StatusSent:
		return "message sent"
	case messagedrafts.StatusFailed:
		return "message was not sent"
	default:
		return "message delivery is uncertain; do not retry this call automatically"
	}
}
