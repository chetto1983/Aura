package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
)

// MessageDraftResolution returns only a disposition and continuation decision.
// The API reads the owner's review projection separately from the draft store.
type MessageDraftResolution struct {
	ConversationID string
	Status         messagedrafts.Status
	Directive      ResolveDirective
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

// ResolveMessageDraft consumes one owner-scoped review. Nothing is sent here: a scheduled
// message's task sends it at its time. A settled draft whose answer commit failed may be
// answered again.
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
	ctx, unlock, err := r.lockUnlessHeld(ctx, draft.ConversationID)
	if err != nil {
		return MessageDraftResolution{}, err
	}
	defer unlock()
	draft, pending, err := r.answerDraftReview(ctx, ownerID, draftID, action, overrides)
	if err != nil {
		return MessageDraftResolution{}, err
	}
	directive, err := r.directiveAfter(ctx, pending, draftResumeAction(action))
	if err != nil {
		return MessageDraftResolution{}, err
	}
	return MessageDraftResolution{ConversationID: draft.ConversationID, Status: draft.Status, Directive: directive}, nil
}

func draftResumeAction(action string) string {
	if action == "decline" {
		return askuser.ActionDecline
	}
	return askuser.ActionAccept
}

// answerDraftReview is ResolveMessageDraft up to its commit, for a caller that holds the thread
// lock. It returns the draft as it ended and the pause it answered.
func (r *Runner) answerDraftReview(ctx context.Context, ownerID, draftID, action string, overrides json.RawMessage) (messagedrafts.Draft, askuser.Pending, error) {
	draft, err := r.messageDrafts.Reconcile(ctx, ownerID, draftID)
	if err != nil {
		return draft, askuser.Pending{}, err
	}
	pending, err := r.pendingForMessageDraft(ctx, draft)
	if err != nil {
		return draft, askuser.Pending{}, err
	}

	content := ""
	if draft.Scheduled() {
		draft, content, err = r.resolveScheduledMessage(ctx, ownerID, draft, action, overrides)
	} else {
		draft, content, err = r.resolveImmediateMessage(ctx, ownerID, draft, action)
	}
	if err != nil {
		return draft, pending, err
	}

	claim := r.resumeClaim(pending.Token, pending, ResponseInput{Action: draftResumeAction(action), Content: content})
	// The ordinary decline marker refers to answering a question. This pause was
	// a send request, so the tool result must state that no message was sent.
	claim.Turn.Content = content
	// A reload reads the mark, not the text: without it a declined message shows as completed.
	claim.Turn.Held = action == "decline"
	claim.Answer.Content = content
	if err := r.resumeCommitter.CommitResume(ctx, claim); err != nil {
		return draft, pending, fmt.Errorf("commit message review answer: %w", err)
	}
	r.releaseAfterClaims(ctx, draft.ConversationID, claim)
	return draft, pending, nil
}

// resolveImmediateMessage answers the review of a draft an older version of Aura held to send at
// once. Nothing sends it any more, so a pending one can only be declined, or expire; one whose send
// had ended is answered with its outcome. It returns the draft and the tool answer.
func (r *Runner) resolveImmediateMessage(ctx context.Context, ownerID string, draft messagedrafts.Draft, action string) (messagedrafts.Draft, string, error) {
	if action == "decline" && draft.Status == messagedrafts.StatusPending {
		var err error
		if draft, err = r.messageDrafts.Decline(ctx, ownerID, draft.ID); err != nil {
			return draft, "", err
		}
	}
	if verb, settled := settledDraftVerb(draft); !settled || verb != action {
		return draft, "", messagedrafts.ErrUnavailable
	}
	switch draft.Status {
	case messagedrafts.StatusDeclined:
		return draft, "user declined to send the message", nil
	case messagedrafts.StatusExpired:
		return draft, "message review expired without sending", nil
	case messagedrafts.StatusFailed:
		return draft, "message was not sent", nil
	case messagedrafts.StatusSent:
		return draft, withOperatorEdits(draft, "message sent"), nil
	default:
		return draft, withOperatorEdits(draft, "message delivery is uncertain; do not retry this call automatically"), nil
	}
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
