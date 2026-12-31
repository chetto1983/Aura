package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailfollow"
)

// followCallbackUnique is the endpoint the answers on a mail follow-up's notice press back to.
const followCallbackUnique = "aura_follow"

const (
	followGoneToast    = "Non più disponibile"
	followPrepareToast = "Lo preparo"
	followPausedToast  = "Prima rispondi alla richiesta in sospeso"
)

// mailFollowAnswers applies a person's answer to one of their follow-ups, through their RLS scope; a
// number that is not theirs, or a follow-up that moved on, is mailfollow.ErrUnknown.
type mailFollowAnswers interface {
	Answer(ctx context.Context, identityID string, id int64, a mailfollow.Action) (mailfollow.Follow, error)
}

// onFollowFeedback applies an answer pressed on a follow-up's notice. The keyboard stays: it may
// hold the answers of other follow-ups.
func (t *Telegram) onFollowFeedback(daemonCtx context.Context) tele.HandlerFunc {
	return t.onAnswer(daemonCtx, t.answerFollow)
}

// answerFollow applies the answer as the chat's identity and says how it went.
func (t *Telegram) answerFollow(daemonCtx context.Context, cb *tele.Callback) (string, func(tele.Context)) {
	id, action, ok := mailfollow.ParseAnswer(cb.Data)
	if !ok || t.deps.MailFollows == nil {
		return followGoneToast, nil
	}
	chatID := cb.Message.Chat.ID
	ctx, ok := t.scopeTurnToIdentity(daemonCtx, chatID)
	if !ok {
		return answerFailedToast, nil
	}
	f, err := t.deps.MailFollows.Answer(ctx, identityctx.IdentityID(ctx), id, action)
	switch {
	case errors.Is(err, mailfollow.ErrUnknown):
		return followGoneToast, nil
	case err != nil:
		slog.Warn("telegram follow-up: applying the answer failed", "id", id, "err", err)
		return answerFailedToast, nil
	case action == mailfollow.ActionPrepare:
		return t.prepareReminder(ctx, chatID, id)
	case action == mailfollow.ActionDrop:
		return "Va bene, non la seguo più", nil
	}
	// The day the notice comes, which a deadline at night or on a weekend is not.
	day := mailfollow.LongDay(mailfollow.NoticeAt(f.Deadline, f.Deadline.Location()))
	if action == mailfollow.ActionContinue {
		return "La seguo ancora. Se non arriva altro te lo dico " + day, nil
	}
	return "Te lo ricordo " + day, nil
}

// prepareReminder has the chat's thread draft the reminder. A message started over a waiting approval
// closes it unrun, and one typed over a question answers it: with either waiting, nothing starts.
func (t *Telegram) prepareReminder(ctx context.Context, chatID, id int64) (string, func(tele.Context)) {
	if t.deps.Resume != nil {
		pending, err := t.deps.Resume.PendingFor(ctx, convID(chatID))
		if err != nil {
			slog.Warn("telegram follow-up: reading the waiting requests failed", "id", id, "err", err)
			return answerFailedToast, nil
		}
		if len(pending) > 0 {
			return followPausedToast, nil
		}
	}
	return followPrepareToast, func(c tele.Context) {
		t.runTurnRooted(ctx, c, chatID, 0, prepareReminderText(id), nil, false)
	}
}

// prepareReminderText is what the button says in the person's name. It names the follow-up by number
// alone: the mail's subject and sender are someone else's text, which only a tool result may carry. It
// says to send: asked to prepare a mail, the model saves a draft, and no card asks to send it.
func prepareReminderText(id int64) string {
	return fmt.Sprintf("Manda un sollecito per la conversazione seguita n. %d.", id)
}
