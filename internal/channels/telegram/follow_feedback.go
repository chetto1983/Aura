package telegram

import (
	"context"
	"errors"
	"log/slog"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailfollow"
)

// followCallbackUnique is the endpoint the answers on a mail follow-up's notice press back to.
const followCallbackUnique = "aura_follow"

const followGoneToast = "Non più disponibile"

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
func (t *Telegram) answerFollow(daemonCtx context.Context, cb *tele.Callback) string {
	id, action, ok := mailfollow.ParseAnswer(cb.Data)
	if !ok || t.deps.MailFollows == nil {
		return followGoneToast
	}
	ctx, ok := t.scopeTurnToIdentity(daemonCtx, cb.Message.Chat.ID)
	if !ok {
		return alertFailedToast
	}
	f, err := t.deps.MailFollows.Answer(ctx, identityctx.IdentityID(ctx), id, action)
	switch {
	case errors.Is(err, mailfollow.ErrUnknown):
		return followGoneToast
	case err != nil:
		slog.Warn("telegram follow-up: applying the answer failed", "id", id, "err", err)
		return alertFailedToast
	case action == mailfollow.ActionDrop:
		return "Non la seguo più"
	case action == mailfollow.ActionLater:
		// The day the notice comes, which a deadline at night or on a weekend is not.
		return "Te lo ricordo " + mailfollow.ShortDay(mailfollow.NoticeAt(f.Deadline, f.Deadline.Location()))
	default:
		return "La seguo ancora"
	}
}
