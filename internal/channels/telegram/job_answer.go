package telegram

import (
	"context"
	"fmt"
	"iter"
	"slices"
	"sync"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/channels"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/steer"
)

var _ channels.JobChannel = (*Telegram)(nil)

// jobRunner is the runner's part in the answer to an ended background job. *runner.Runner satisfies it.
type jobRunner interface {
	TryLockThread(ctx context.Context, convID string) (unlock func(), ok bool)
	PreparePendingSteer(ctx context.Context, convID, fanoutKey string) (iter.Seq2[*agent.Event, error], bool, error)
}

// AnswerJob shows the answer to an ended job in its chat, as a message's answer is shown: a message
// sent meanwhile redirects it and /cancel stops it. The chat is taken last, so that a message is
// never told that Aura is busy by a job that turns out to have to wait.
func (t *Telegram) AnswerJob(ctx context.Context, identityID, conversationID, fanoutKey string) (mine, started bool, err error) {
	sender, resolver, ok := t.pushSeams()
	if !ok || t.deps.Jobs == nil || t.cmds == nil {
		return false, false, nil
	}
	account, mine, err := recipient(ctx, resolver, identityID, conversationID)
	if err != nil || !mine {
		return false, false, err
	}
	if t.jobsWait(account.TelegramUserID) {
		return true, false, nil
	}
	ctx, err = idempotency.WithWake(identityctx.WithIdentityID(ctx, identityID), identityID, conversationID, steer.SourceWorker, "")
	if err != nil {
		return true, false, fmt.Errorf("telegram job answer: %w", err)
	}
	unlock, locked := t.deps.Jobs.TryLockThread(ctx, conversationID)
	if !locked {
		return true, false, nil
	}
	unlock = sync.OnceFunc(unlock)
	ctx, cancel := context.WithCancel(ctx)
	turn, ready, err := t.deps.Jobs.PreparePendingSteer(runner.WithThreadLockHeld(ctx), conversationID, fanoutKey)
	if err != nil || !ready || !t.startJobAnswer(ctx, cancel, sender, account.TelegramUserID, turn, unlock) {
		cancel()
		unlock()
		return true, false, err
	}
	return true, true, nil
}

// startJobAnswer runs the prepared turn beside the poller, unless the chat is taken or the channel is
// stopping. The conversation is let go when the turn ends, before a card it left is shown: the
// person can answer one at once. An answer is made only for a chat that can have it.
func (t *Telegram) startJobAnswer(ctx context.Context, cancel context.CancelFunc, sender botSender, chatID int64, turn iter.Seq2[*agent.Event, error], unlock func()) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if isClosed(t.stopping) || !t.cmds.registerTurn(chatID, cancel) {
		return false
	}
	t.wg.Go(func() {
		// The text is sent again with nothing held: the turn is over, and the chat is the person's.
		t.sendAgain(chatID, t.runJobAnswer(ctx, cancel, sender, chatID, turn, unlock))
	})
	return true
}

// runJobAnswer runs the turn to its end, as startTurn does a message's, and returns the consumer that
// showed its text, nil for a chat that cannot be reached.
func (t *Telegram) runJobAnswer(ctx context.Context, cancel context.CancelFunc, sender botSender, chatID int64, turn iter.Seq2[*agent.Event, error], unlock func()) (shown eventConsumer) {
	defer cancel()
	defer t.cmds.unregisterTurn(chatID)
	defer unlock()
	if t.reaches(sender, chatID) {
		shown = t.showTurn(ctx, sender, chatID, func(yield func(*agent.Event, error) bool) {
			defer unlock()
			turn(yield)
		}, false)
	}
	unlock()
	t.deliverPendingTurn(ctx, sender, chatID)
	return shown
}

// ShowPause shows a background worker's question in its chat. One answered meanwhile is not shown, nor
// one that a turn of the chat showed as it ended (promptAfterTurn).
func (t *Telegram) ShowPause(ctx context.Context, identityID, conversationID, pauseToken string) (bool, error) {
	sender, resolver, ok := t.pushSeams()
	if !ok || t.deps.Resume == nil {
		return false, nil
	}
	account, mine, err := recipient(ctx, resolver, identityID, conversationID)
	if err != nil || !mine {
		return false, err
	}
	ctx = identityctx.WithIdentityID(ctx, identityID)
	pending, err := t.deps.Resume.PendingFor(ctx, conversationID)
	if err != nil {
		return true, fmt.Errorf("telegram: read the question to show: %w", err)
	}
	i := slices.IndexFunc(pending, func(p askuser.Pending) bool { return p.Token == pauseToken })
	if i < 0 || !t.claimWorkerAsk(account.TelegramUserID, pending[i], pending) {
		return true, nil
	}
	t.showClaimed(ctx, sender, account.TelegramUserID, pending[i])
	return true, nil
}
