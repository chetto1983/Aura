// serve_task_conversations.go adapts the conversation store onto the seams the scheduler answers
// people through: the record of a run, and the chat it goes in.
package main

import (
	"context"
	"errors"
	"slices"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/steer"
)

var _ cron.TaskConversations = conversationRecorder{}

// conversationRecorder adapts the conversation store onto cron's two conversation seams,
// the same consumer-declared-interface idiom as lapsedPauseCloser, so cron imports no
// conversation package: ConversationRecorder writes a run's outcome, TaskConversations
// finds the chat it goes in. Seq 0 lets AppendTurn allocate the next sequence under the
// conversation's row lock, which is what an out-of-band append needs — the scheduler is not
// inside the turn loop that would otherwise be numbering these.
type conversationRecorder struct {
	store    *conversations.Store
	runner   *runner.Runner
	telegram telegramLinks
}

// telegramLinks is the seam over *telegram.Store.
type telegramLinks interface {
	LinkedAccounts(ctx context.Context, identityID string) ([]telegram.Account, error)
}

// isTelegramThread is whether the conversation is the thread of one of the person's linked accounts.
func isTelegramThread(ctx context.Context, links telegramLinks, identityID, conversationID string) (bool, error) {
	accounts, err := links.LinkedAccounts(ctx, identityID)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(accounts, func(a telegram.Account) bool {
		return telegram.ThreadConversationID(a.TelegramUserID) == conversationID
	}), nil
}

// MainConversation is the person's one main chat.
func (r conversationRecorder) MainConversation(ctx context.Context, identityID string) (string, error) {
	main, err := r.store.EnsureMain(ctx, identityID)
	return main.ID, err
}

// KeepChannelThread brings back a thread /clear deleted, the way the channel's next message would.
func (r conversationRecorder) KeepChannelThread(ctx context.Context, conversationID, identityID string) (bool, error) {
	thread, err := isTelegramThread(ctx, r.telegram, identityID, conversationID)
	if err != nil || !thread {
		return false, err
	}
	return true, r.runner.EnsureConversation(identityctx.WithIdentityID(ctx, identityID), conversationID)
}

// ConversationExists counts a conversation soft-deleted from the cockpit as gone too: the
// operator no longer sees it, so an answer written there reaches nobody.
func (r conversationRecorder) ConversationExists(ctx context.Context, conversationID, identityID string) (bool, error) {
	status, err := r.statusOf(ctx, conversationID, identityID)
	return status != conversations.StatusDeleted, err
}

func (r conversationRecorder) ConversationListed(ctx context.Context, conversationID, identityID string) (bool, error) {
	status, err := r.statusOf(ctx, conversationID, identityID)
	return status == conversations.StatusActive, err
}

// statusOf reads one removed outright as deleted.
func (r conversationRecorder) statusOf(ctx context.Context, conversationID, identityID string) (string, error) {
	conv, err := r.store.GetForIdentity(ctx, conversationID, identityID)
	if errors.Is(err, conversations.ErrConversationNotFound) {
		return conversations.StatusDeleted, nil
	}
	return conv.Status, err
}

// CreateTaskConversation opens the conversation the way a chat does, owned by the task's identity and
// on that identity's model, and leaves it in the archive.
func (r conversationRecorder) CreateTaskConversation(ctx context.Context, identityID, title string) (string, error) {
	owned := identityctx.WithIdentityID(ctx, identityID)
	id, err := r.runner.NewConversation(owned)
	if err != nil {
		return "", err
	}
	if err := r.store.SetTitleIfNull(owned, id, title); err != nil {
		return "", err
	}
	return id, r.store.UpdateStatus(owned, id, conversations.StatusArchived)
}

// RunRecord is the run's result in the conversation as the person reads it, "" when it is gone.
func (r conversationRecorder) RunRecord(ctx context.Context, conversationID, identityID, runID string) (string, error) {
	record, err := r.store.Record(identityctx.WithIdentityID(ctx, identityID), conversationID, cron.RunDeliveryKey(runID))
	return agent.PlainRecord(record), err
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

// scheduledReportRecord is an agent_job's record: its author line, then the report in the untrusted
// envelope of steer.SourceScheduler, then Aura's own note outside it. The nonce is minted once and
// stored, so every reload replays the same bytes.
func scheduledReportRecord(author, report, note string) string {
	return author + "\n\n" + agent.FrameUntrustedPromptContent(steer.SourceScheduler, report) + note
}
