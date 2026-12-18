package telegram

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/channels"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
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
// DeliverToTelegramAccount's. A keyboard Telegram refuses would be refused again on every retry,
// so the notice then goes without it: losing the answers costs less than losing the alert.
func (t *Telegram) DeliverButtons(ctx context.Context, identityID string, telegramUserID int64, text string, buttons []channels.Button) (bool, error) {
	markup := alertKeyboard(buttons)
	delivered, err := t.push(ctx, identityID, telegramUserID, text, markup)
	if markup != nil && refusedKeyboard(err) {
		slog.Warn("telegram alert: Telegram refused the answers; the notice goes without them", "err", err)
		return t.push(ctx, identityID, telegramUserID, text, nil)
	}
	return delivered, err
}

func (t *Telegram) push(ctx context.Context, identityID string, telegramUserID int64, text string, markup *tele.ReplyMarkup) (bool, error) {
	if telegramUserID == 0 {
		return t.deliver(ctx, identityID, "", text, markup)
	}
	return t.pushToAccount(ctx, identityID, telegramUserID, text, markup)
}

// refusedKeyboard is a Bad Request on a send that no retry fixes and that is not about the chat:
// a chat that is gone, or a bot that was blocked, is classified permanent and refused with or
// without the keyboard.
func refusedKeyboard(err error) bool {
	var refused *tele.Error
	var gone undeliverable
	return errors.As(err, &refused) && refused.Code == http.StatusBadRequest && !errors.As(err, &gone)
}

// alertKeyboard lays the answers out two to a row, one alert's pair on each. An answer that does
// not fit Telegram's callback cap would make Telegram refuse the whole message, so the notice then
// goes without its answers: losing the answers costs less than losing the alert.
func alertKeyboard(buttons []channels.Button) *tele.ReplyMarkup {
	if len(buttons) == 0 {
		return nil
	}
	markup := &tele.ReplyMarkup{}
	for pair := range slices.Chunk(buttons, 2) {
		row := make([]tele.InlineButton, 0, len(pair))
		for _, b := range pair {
			if !fitsCallback(alertCallbackUnique, b.Data) {
				slog.Warn("telegram alert: an answer does not fit Telegram's callback cap; the notice goes without answers",
					"data_bytes", len(b.Data))
				return nil
			}
			row = append(row, tele.InlineButton{Unique: alertCallbackUnique, Text: b.Text, Data: b.Data})
		}
		markup.InlineKeyboard = append(markup.InlineKeyboard, row)
	}
	return markup
}

// onAlertFeedback keeps an answer pressed on an alert, as the chat's linked identity. The keyboard
// stays: the person may change their mind, and the last press wins.
func (t *Telegram) onAlertFeedback(daemonCtx context.Context) tele.HandlerFunc {
	return func(c tele.Context) error {
		cb := c.Callback()
		if !t.requireLinkedCallback(daemonCtx, c, cb) {
			return nil
		}
		_ = c.Respond(&tele.CallbackResponse{Text: t.answerAlert(daemonCtx, cb)})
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
