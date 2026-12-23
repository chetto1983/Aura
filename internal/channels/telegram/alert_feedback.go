package telegram

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/channels"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
	"github.com/chetto1983/aura/internal/mailfollow"
)

var _ channels.ButtonDeliverer = (*Telegram)(nil)

// alertCallbackUnique is the endpoint the answers on an important-mail alert press back to.
const alertCallbackUnique = "aura_alert"

const (
	alertThanksToast = "Grazie, ne terrò conto"
	alertGoneToast   = "Avviso non più disponibile"
	alertFailedToast = "Non sono riuscita a salvare la risposta, riprova"
)

// mailAlertFeedback keeps a person's answer on one of their alerts, through their RLS scope; a ref
// that names no alert of theirs is mailalert.ErrUnknownAlert. *mailalert.Store satisfies it.
type mailAlertFeedback interface {
	Answer(ctx context.Context, identityID string, ref int64, useful bool) error
}

// DeliverButtons pushes a notice with its answers under it, to the named account or, with
// telegramUserID 0, to the identity's account, as Deliver does. The tri-state contract is
// DeliverToTelegramAccount's; a keyboard Telegram refuses is sendText's to drop.
func (t *Telegram) DeliverButtons(ctx context.Context, identityID string, telegramUserID int64, text string, buttons []channels.Button) (bool, error) {
	return t.push(ctx, identityID, telegramUserID, text, alertKeyboard(buttons))
}

func (t *Telegram) push(ctx context.Context, identityID string, telegramUserID int64, text string, markup *tele.ReplyMarkup) (bool, error) {
	if telegramUserID == 0 {
		return t.deliver(ctx, identityID, "", text, markup)
	}
	return t.pushToAccount(ctx, identityID, telegramUserID, text, markup)
}

// alertKeyboard lays the answers out at most two to a row, those on one alert or follow-up together.
// An answer that does not fit Telegram's callback cap would make Telegram refuse the whole message,
// so the notice then goes without its answers: losing the answers costs less than losing the alert.
func alertKeyboard(buttons []channels.Button) *tele.ReplyMarkup {
	if len(buttons) == 0 {
		return nil
	}
	markup := &tele.ReplyMarkup{}
	last := ""
	for _, b := range buttons {
		unique := answerEndpoint(b.Data)
		if !fitsCallback(unique, b.Data) {
			slog.Warn("telegram alert: an answer does not fit Telegram's callback cap; the notice goes without answers",
				"data_bytes", len(b.Data))
			return nil
		}
		rows := markup.InlineKeyboard
		if n := len(rows); n == 0 || len(rows[n-1]) == 2 || answersOn(b.Data) != last {
			markup.InlineKeyboard = append(rows, nil)
		}
		row := &markup.InlineKeyboard[len(markup.InlineKeyboard)-1]
		*row = append(*row, tele.InlineButton{Unique: unique, Text: b.Text, Data: b.Data})
		last = answersOn(b.Data)
	}
	return markup
}

// answerEndpoint is where a button's data is read back: a follow-up's, else an alert's.
func answerEndpoint(data string) string {
	if _, _, ok := mailfollow.ParseAnswer(data); ok {
		return followCallbackUnique
	}
	return alertCallbackUnique
}

// answersOn is what a button's data answers: all but its last field, the answer itself.
func answersOn(data string) string {
	return data[:strings.LastIndex(data, "|")+1]
}

// onAlertFeedback keeps an answer pressed on an alert, as the chat's linked identity. The keyboard
// stays: the person may change their mind, and the last press wins.
func (t *Telegram) onAlertFeedback(daemonCtx context.Context) tele.HandlerFunc {
	return t.onAnswer(daemonCtx, func(ctx context.Context, cb *tele.Callback) (string, func(tele.Context)) {
		return t.answerAlert(ctx, cb), nil
	})
}

// onAnswer toasts how answer went for a linked chat's press, then runs what the answer starts, if
// anything.
func (t *Telegram) onAnswer(
	daemonCtx context.Context, answer func(context.Context, *tele.Callback) (toast string, start func(tele.Context)),
) tele.HandlerFunc {
	return func(c tele.Context) error {
		cb := c.Callback()
		if !t.requireLinkedCallback(daemonCtx, c, cb) {
			return nil
		}
		toast, start := answer(daemonCtx, cb)
		_ = c.Respond(&tele.CallbackResponse{Text: toast})
		if start != nil {
			start(c)
		}
		return nil
	}
}

// answerAlert writes the answer and says how it went. The data comes back from a client, so it is
// read strictly, and the write runs scoped to the chat's identity: a ref of anyone else's matches
// no row of theirs and writes nothing.
func (t *Telegram) answerAlert(daemonCtx context.Context, cb *tele.Callback) string {
	ref, useful, ok := mailalert.ParseAnswer(cb.Data)
	if !ok || t.deps.MailAlerts == nil {
		return alertGoneToast
	}
	ctx, ok := t.scopeTurnToIdentity(daemonCtx, cb.Message.Chat.ID)
	if !ok {
		return alertFailedToast
	}
	err := t.deps.MailAlerts.Answer(ctx, identityctx.IdentityID(ctx), ref, useful)
	switch {
	case err == nil:
		return alertThanksToast
	case errors.Is(err, mailalert.ErrUnknownAlert):
		return alertGoneToast
	default:
		slog.Warn("telegram alert: keeping the answer failed", "ref", ref, "err", err)
		return alertFailedToast
	}
}
