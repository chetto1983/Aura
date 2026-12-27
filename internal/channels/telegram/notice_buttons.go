package telegram

import (
	"context"
	"log/slog"
	"strings"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/channels"
)

var _ channels.ButtonDeliverer = (*Telegram)(nil)

// retiredAlertUnique is the endpoint of the buttons under the important-mail alerts, removed on
// 2026-12-27. The messages are still in people's chats: without it a press would answer nothing.
const retiredAlertUnique = "aura_alert"

const (
	retiredAlertToast = "Avviso non più disponibile"
	answerFailedToast = "Non sono riuscita a salvare la risposta, riprova"
)

// DeliverButtons pushes a notice with its answers under it, to the named account or, with
// telegramUserID 0, to the identity's account, as Deliver does. The tri-state contract is
// DeliverToTelegramAccount's; a keyboard Telegram refuses is sendText's to drop.
func (t *Telegram) DeliverButtons(ctx context.Context, identityID string, telegramUserID int64, text string, buttons []channels.Button) (bool, error) {
	return t.push(ctx, identityID, telegramUserID, text, noticeKeyboard(buttons))
}

func (t *Telegram) push(ctx context.Context, identityID string, telegramUserID int64, text string, markup *tele.ReplyMarkup) (bool, error) {
	if telegramUserID == 0 {
		return t.deliver(ctx, identityID, "", text, markup)
	}
	return t.pushToAccount(ctx, identityID, telegramUserID, text, markup)
}

// noticeKeyboard lays the answers out at most two to a row, those on one follow-up together.
// An answer that does not fit Telegram's callback cap would make Telegram refuse the whole message,
// so the notice then goes without its answers: losing the answers costs less than losing the notice.
func noticeKeyboard(buttons []channels.Button) *tele.ReplyMarkup {
	if len(buttons) == 0 {
		return nil
	}
	markup := &tele.ReplyMarkup{}
	last := ""
	for _, b := range buttons {
		if !fitsCallback(followCallbackUnique, b.Data) {
			slog.Warn("telegram: an answer does not fit Telegram's callback cap; the notice goes without answers",
				"data_bytes", len(b.Data))
			return nil
		}
		rows := markup.InlineKeyboard
		if n := len(rows); n == 0 || len(rows[n-1]) == 2 || answersOn(b.Data) != last {
			markup.InlineKeyboard = append(rows, nil)
		}
		row := &markup.InlineKeyboard[len(markup.InlineKeyboard)-1]
		*row = append(*row, tele.InlineButton{Unique: followCallbackUnique, Text: b.Text, Data: b.Data})
		last = answersOn(b.Data)
	}
	return markup
}

// answersOn is what a button's data answers: all but its last field, the answer itself.
func answersOn(data string) string {
	return data[:strings.LastIndex(data, "|")+1]
}

// onRetiredAlert says that the alert under the button is gone.
func (t *Telegram) onRetiredAlert(daemonCtx context.Context) tele.HandlerFunc {
	return t.onAnswer(daemonCtx, func(context.Context, *tele.Callback) (string, func(tele.Context)) {
		return retiredAlertToast, nil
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
