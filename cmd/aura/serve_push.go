package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/push"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// pushStore is what the cockpit's notification switch writes to. Without a database, or without the
// secret that seals it, it is absent: the routes answer 503 and the switch is not drawn.
func pushStore(chat *chatEnv) (*push.Store, bool) {
	if chat.pool == nil || chat.cfg == nil {
		return nil, false
	}
	store, err := push.New(chat.pool, chat.cfg.AuthulaSecret)
	if err != nil {
		slog.Warn("push notifications unavailable", "err", err)
		return nil, false
	}
	return store, true
}

// newPushNotices tells people's devices what waits for them; nil where no device can be kept.
func newPushNotices(chat *chatEnv) *conversations.Sweeper {
	store, ok := pushStore(chat)
	if !ok {
		return nil
	}
	return store.NewSweeper(waitingPauses{
		pauses: chat.pause, cards: toolapprovals.NewStore(chat.pool),
	}, quietHoursEnd(chat))
}

// waitingPauses reads a pause for the notice about it: whether it can still be answered, by the
// store the resume reads it through, and what it asks.
type waitingPauses struct {
	pauses interface {
		GetByToken(ctx context.Context, token string) (askuser.Pending, error)
	}
	cards interface {
		Titles(ctx context.Context, ownerID string, pauseTokens []string) (map[string]toolapprovals.Heading, error)
	}
}

func (w waitingPauses) Waiting(ctx context.Context, identityID, token string) (push.Waiting, error) {
	headings, err := w.cards.Titles(ctx, identityID, []string{token})
	if err != nil {
		return push.Waiting{}, fmt.Errorf("read the title of what waits: %w", err)
	}
	// Last, so that an answer given meanwhile is seen.
	pause, err := w.pauses.GetByToken(identityctx.WithIdentityID(ctx, identityID), token)
	if errors.Is(err, askuser.ErrPauseNotFound) || errors.Is(err, askuser.ErrPauseExpired) {
		return push.Waiting{}, nil
	}
	if err != nil {
		return push.Waiting{}, fmt.Errorf("read what waits: %w", err)
	}
	waiting := push.Waiting{Open: true, ConversationID: pause.ConversationID}
	switch {
	case messagedrafts.IsReviewPause(pause.ResumeContext):
		waiting.Kind = push.WaitingDraft
	case approvaltext.IsToolApproval(pause.ResumeContext):
		waiting.Kind, waiting.Title = push.WaitingApproval, headings[token].Title
	}
	return waiting, nil
}
