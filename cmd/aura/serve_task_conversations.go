// serve_task_conversations.go adapts the conversation store onto the seams the scheduler answers
// people through: the record of a run, and the conversation a task has of its own.
package main

import (
	"context"
	"errors"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/steer"
)

var _ cron.TaskConversationShelf = conversationRecorder{}

// conversationRecorder adapts the conversation store onto cron's two conversation seams,
// the same consumer-declared-interface idiom as lapsedPauseCloser, so cron imports no
// conversation package: ConversationRecorder writes a run's outcome where it was asked
// for, TaskConversations lets a task whose conversation was deleted open its own. Seq 0
// lets AppendTurn allocate the next sequence under the conversation's row lock, which is
// what an out-of-band append needs — the scheduler is not inside the turn loop that would
// otherwise be numbering these.
type conversationRecorder struct {
	store  *conversations.Store
	runner *runner.Runner
}

// ConversationExists counts a conversation soft-deleted from the cockpit as gone too: the
// operator no longer sees it, so an answer written there reaches nobody.
func (r conversationRecorder) ConversationExists(ctx context.Context, conversationID, identityID string) (bool, error) {
	conv, err := r.store.GetForIdentity(ctx, conversationID, identityID)
	if errors.Is(err, conversations.ErrConversationNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return conv.Status != conversations.StatusDeleted, nil
}

// CreateTaskConversation opens the conversation the way a chat does: owned by the task's
// identity and on that identity's model.
func (r conversationRecorder) CreateTaskConversation(ctx context.Context, identityID, title string) (string, error) {
	owned := identityctx.WithIdentityID(ctx, identityID)
	id, err := r.runner.NewConversation(owned)
	if err != nil {
		return "", err
	}
	return id, r.store.SetTitleIfNull(owned, id, title)
}

// RestoreTaskConversation brings a channel thread back under its own id, the way the channel's
// next message would.
func (r conversationRecorder) RestoreTaskConversation(ctx context.Context, conversationID, identityID string) error {
	return r.runner.EnsureConversation(identityctx.WithIdentityID(ctx, identityID), conversationID)
}

// ShelveTaskConversation archives a conversation that has nothing to read in it yet.
func (r conversationRecorder) ShelveTaskConversation(ctx context.Context, conversationID, identityID string) error {
	return r.moveTaskConversation(ctx, conversationID, identityID, conversations.StatusActive, conversations.StatusArchived)
}

// ShowTaskConversation brings the conversation back to the person's list.
func (r conversationRecorder) ShowTaskConversation(ctx context.Context, conversationID, identityID string) error {
	return r.moveTaskConversation(ctx, conversationID, identityID, conversations.StatusArchived, conversations.StatusActive)
}

// moveTaskConversation leaves a conversation in any other status alone: one the person deleted while
// the run was going must not come back.
func (r conversationRecorder) moveTaskConversation(ctx context.Context, conversationID, identityID, from, to string) error {
	conv, err := r.store.GetForIdentity(ctx, conversationID, identityID)
	if err != nil || conv.Status != from {
		return err
	}
	_, err = r.store.UpdateStatusForIdentity(ctx, conversationID, identityID, to)
	return err
}

func (r conversationRecorder) AppendAssistantTurn(ctx context.Context, conversationID, deliveryKey, text string) error {
	if r.store == nil {
		return nil
	}
	return r.store.AppendTurn(ctx, conversations.AppendTurnParams{
		ConversationID: conversationID,
		Role:           "assistant",
		Content:        text,
		DeliveryKey:    deliveryKey,
	})
}

func (r conversationRecorder) AppendReportTurn(ctx context.Context, conversationID, deliveryKey, author, report, note string) error {
	return r.AppendAssistantTurn(ctx, conversationID, deliveryKey, scheduledReportRecord(author, report, note))
}

// scheduledReportRecord is an agent_job's record: its author line, then the report in the
// envelope agent.MarkSteer gives its steer copy (steer.SourceScheduler), then Aura's own note
// outside it. The nonce is minted once and stored, so every reload replays the same bytes.
func scheduledReportRecord(author, report, note string) string {
	return author + "\n\n" + agent.FrameUntrustedPromptContent(steer.SourceScheduler, report) + note
}
