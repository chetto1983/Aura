package telegram

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/channels"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
)

// fakeAlertAnswers stands in for the ledger's RLS-scoped write: it keeps the answers on the refs
// its owner was alerted under, and a ref of anyone else's is ErrUnknownAlert.
type fakeAlertAnswers struct {
	mu      sync.Mutex
	owner   string
	refs    map[int64]string
	err     error
	scoped  []string
	written int
}

func (f *fakeAlertAnswers) Answer(ctx context.Context, identityID string, ref int64, useful bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scoped = append(f.scoped, identityctx.IdentityID(ctx)+"="+identityID)
	if f.err != nil {
		return f.err
	}
	if _, ok := f.refs[ref]; !ok || identityID != f.owner {
		return mailalert.ErrUnknownAlert
	}
	f.refs[ref] = map[bool]string{true: mailalert.FeedbackUseful, false: mailalert.FeedbackNotUseful}[useful]
	f.written++
	return nil
}

func (f *fakeAlertAnswers) feedback(ref int64) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refs[ref]
}

func alertChannel(t *testing.T, answers *fakeAlertAnswers, account Account, accountErr error) *Telegram {
	t.Helper()
	return dispatchChannel(t, &recordingTurn{}, func(d *Deps) {
		d.MailAlerts = answers
		d.profileAccounts = profileAccountFake{acct: account, err: accountErr}
	})
}

func pressAlert(t *testing.T, tg *Telegram, chatID int64, data string) string {
	t.Helper()
	bot := &dispatchBot{}
	cb := &tele.Callback{Message: chatMsg(chatID), Sender: &tele.User{ID: chatID}, Data: data}
	if err := tg.onAlertFeedback(context.Background())(tele.NewContext(bot, tele.Update{Callback: cb})); err != nil {
		t.Fatalf("press %q: %v", data, err)
	}
	got := bot.responseTexts()
	if len(got) != 1 {
		t.Fatalf("press %q answered %v, want one toast", data, got)
	}
	return got[0]
}

// "Non utile" keeps not_useful on the alert, as the chat's own identity, and thanks the person; a
// second press of "Utile" overwrites it: the last press wins.
func TestAlertButtonsRecordFeedback(t *testing.T) {
	t.Parallel()
	owner := profileAccount()
	answers := &fakeAlertAnswers{owner: owner.IdentityID, refs: map[int64]string{7: ""}}
	tg := alertChannel(t, answers, owner, nil)

	if toast := pressAlert(t, tg, owner.TelegramUserID, mailalert.AnswerData(7, false)); toast != alertThanksToast {
		t.Fatalf("Non utile answered %q", toast)
	}
	if got := answers.feedback(7); got != mailalert.FeedbackNotUseful {
		t.Fatalf("feedback after Non utile = %q", got)
	}
	if toast := pressAlert(t, tg, owner.TelegramUserID, mailalert.AnswerData(7, true)); toast != alertThanksToast {
		t.Fatalf("Utile answered %q", toast)
	}
	if got := answers.feedback(7); got != mailalert.FeedbackUseful {
		t.Fatalf("feedback after Utile = %q", got)
	}
	want := owner.IdentityID + "=" + owner.IdentityID
	if !slices.Equal(answers.scoped, []string{want, want}) {
		t.Fatalf("the answers ran scoped as %v, want the chat's identity twice", answers.scoped)
	}
}

// A press that names no alert of the chat's identity changes nothing: another identity's ref, a ref
// the ledger does not keep, an unlinked chat, forged or truncated data, a ref out of range, and a
// write that fails, which says so and never thanks.
func TestAlertButtonOfAnotherIdentityChangesNothing(t *testing.T) {
	t.Parallel()
	owner := profileAccount()
	other := Account{TelegramUserID: 777, IdentityID: "00000000-0000-0000-0000-000000000002"}
	for _, c := range []struct {
		name       string
		account    Account
		accountErr error
		data       string
		writeErr   error
		want       string
	}{
		{name: "another identity's chat", account: other, data: mailalert.AnswerData(7, true), want: alertGoneToast},
		{name: "a ref the ledger does not keep", account: owner, data: mailalert.AnswerData(8, true), want: alertGoneToast},
		{name: "an unlinked chat", accountErr: errors.New("no rows"), data: mailalert.AnswerData(7, true), want: activationRequiredToast},
		{name: "forged data", account: owner, data: "ma|7|maybe", want: alertGoneToast},
		{name: "truncated data", account: owner, data: "ma|7", want: alertGoneToast},
		{name: "a ref out of range", account: owner, data: "ma|9223372036854775808|y", want: alertGoneToast},
		{name: "a failing write", account: owner, data: mailalert.AnswerData(7, true), writeErr: errors.New("connection refused"), want: alertFailedToast},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			answers := &fakeAlertAnswers{owner: owner.IdentityID, refs: map[int64]string{7: ""}, err: c.writeErr}
			tg := alertChannel(t, answers, c.account, c.accountErr)
			if toast := pressAlert(t, tg, 91, c.data); toast != c.want {
				t.Fatalf("answered %q, want %q", toast, c.want)
			}
			if answers.written != 0 || answers.feedback(7) != "" {
				t.Fatalf("wrote %d answers, ref 7 = %q", answers.written, answers.feedback(7))
			}
		})
	}
	t.Run("a channel with no ledger", func(t *testing.T) {
		t.Parallel()
		tg := dispatchChannel(t, &recordingTurn{}, nil)
		if toast := pressAlert(t, tg, owner.TelegramUserID, mailalert.AnswerData(7, true)); toast != alertGoneToast {
			t.Fatalf("answered %q", toast)
		}
	})
}

// The largest ref still fits Telegram's 64-byte cap with the endpoint's framing.
func TestAlertCallbackDataFitsTelegram(t *testing.T) {
	t.Parallel()
	for _, useful := range []bool{true, false} {
		if data := mailalert.AnswerData(math.MaxInt64, useful); !fitsCallback(alertCallbackUnique, data) {
			t.Fatalf("%q does not fit", data)
		}
	}
	if fitsCallback(alertCallbackUnique, strings.Repeat("x", callbackDataMaxBytes-len(alertCallbackUnique)-1)) {
		t.Fatal("a payload one byte over the cap fits")
	}
}

// firstSendFails refuses the first send with err, as Telegram refusing a message, and records the rest.
type firstSendFails struct {
	sendRecorder
	err    error
	failed bool
}

func (b *firstSendFails) Send(to tele.Recipient, what any, opts ...any) (*tele.Message, error) {
	if !b.failed {
		b.failed = true
		return nil, b.err
	}
	return b.sendRecorder.Send(to, what, opts...)
}

// refusesKeyboards refuses every send that carries a keyboard, as Telegram refuses one it cannot
// take, and records the rest.
type refusesKeyboards struct {
	sendRecorder
	refused int
}

func (b *refusesKeyboards) Send(to tele.Recipient, what any, opts ...any) (*tele.Message, error) {
	for _, opt := range opts {
		if o, ok := opt.(*tele.SendOptions); ok && o.ReplyMarkup != nil {
			b.refused++
			return nil, tele.ErrBadButtonData
		}
	}
	return b.sendRecorder.Send(to, what, opts...)
}

func buttonChannel(bot botSender, res *stubResolver) *Telegram {
	tg := NewChannel(Deps{Offline: true})
	tg.deliverBot, tg.deliverResolver = bot, res
	tg.deliverSleep = func(time.Duration) {}
	return tg
}

func keyboardOf(markup *tele.ReplyMarkup) [][]string {
	if markup == nil {
		return nil
	}
	var rows [][]string
	for _, row := range markup.InlineKeyboard {
		var labels []string
		for _, b := range row {
			labels = append(labels, fmt.Sprintf("%s=%s|%s", b.Text, b.Unique, b.Data))
		}
		rows = append(rows, labels)
	}
	return rows
}

// The answers go under the notice as an inline keyboard, two to a row, on the aura_alert endpoint;
// the notice stays plain text with no link preview, and a long one carries them on its last part.
func TestDeliverButtonsShowsTheAnswers(t *testing.T) {
	t.Parallel()
	const identityID = "11111111-1111-1111-1111-111111111111"
	seen := Account{TelegramUserID: 4242, IdentityID: identityID}
	named := Account{TelegramUserID: 4343, IdentityID: identityID}
	one := []channels.Button{{Text: "Utile", Data: "ma|7|y"}, {Text: "Non utile", Data: "ma|7|n"}}

	t.Run("the account seen last", func(t *testing.T) {
		t.Parallel()
		bot := &sendRecorder{}
		ok, err := buttonChannel(bot, &stubResolver{acct: seen}).DeliverButtons(context.Background(), identityID, 0, "📬 Gmail · Zoë — Perché", one)
		sends := bot.recorded()
		if err != nil || !ok || len(sends) != 1 || sends[0].to != tele.ChatID(seen.TelegramUserID) {
			t.Fatalf("(%v, %v) sends %+v", ok, err, sends)
		}
		want := [][]string{{"Utile=aura_alert|ma|7|y", "Non utile=aura_alert|ma|7|n"}}
		if got := keyboardOf(sends[0].markup); !slices.EqualFunc(got, want, slices.Equal) {
			t.Fatalf("keyboard %v, want %v", got, want)
		}
		if !sends[0].noPreview || sends[0].parseMode != tele.ModeHTML {
			t.Fatalf("send %+v, want a formatted push with no preview", sends[0])
		}
	})

	t.Run("a named account, several alerts, a long notice", func(t *testing.T) {
		t.Parallel()
		two := append(slices.Clone(one), channels.Button{Text: "2 utile", Data: "ma|8|y"}, channels.Button{Text: "2 non utile", Data: "ma|8|n"})
		bot := &sendRecorder{}
		long := strings.Repeat("Però è lungo 🙂 ", 600)
		ok, err := buttonChannel(bot, &stubResolver{linked: []Account{seen, named}}).DeliverButtons(context.Background(), identityID, named.TelegramUserID, long, two)
		sends := bot.recorded()
		if err != nil || !ok || len(sends) < 2 {
			t.Fatalf("(%v, %v) %d sends, want a split push", ok, err, len(sends))
		}
		for i, s := range sends {
			if s.to != tele.ChatID(named.TelegramUserID) || (s.markup != nil) != (i == len(sends)-1) {
				t.Fatalf("part %d of %d went to %v with markup %v", i+1, len(sends), s.to, s.markup)
			}
		}
		if got := keyboardOf(sends[len(sends)-1].markup); len(got) != 2 || got[1][0] != "2 utile=aura_alert|ma|8|y" {
			t.Fatalf("keyboard %v", got)
		}
	})

	t.Run("an account no longer linked is skipped", func(t *testing.T) {
		t.Parallel()
		bot := &sendRecorder{}
		ok, err := buttonChannel(bot, &stubResolver{linked: []Account{seen}}).DeliverButtons(context.Background(), identityID, named.TelegramUserID, "x", one)
		if ok || !permanent(err) || len(bot.recorded()) != 0 {
			t.Fatalf("(%v, %v) with %d sends", ok, err, len(bot.recorded()))
		}
	})

	t.Run("a button that does not fit leaves the notice plain", func(t *testing.T) {
		t.Parallel()
		bot := &sendRecorder{}
		huge := []channels.Button{{Text: "Utile", Data: strings.Repeat("x", 60)}}
		ok, err := buttonChannel(bot, &stubResolver{acct: seen}).DeliverButtons(context.Background(), identityID, 0, "notice", huge)
		if sends := bot.recorded(); err != nil || !ok || len(sends) != 1 || sends[0].markup != nil {
			t.Fatalf("(%v, %v) sends %+v, want the notice alone", ok, err, sends)
		}
	})

	t.Run("a keyboard Telegram refuses leaves the notice plain, a chat or network failure does not", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct {
			name      string
			err       error
			delivered bool
		}{
			{"refused keyboard", tele.ErrBadButtonData, true},
			{"chat gone", tele.ErrChatNotFound, false},
			{"network", errors.New("connection reset"), false},
		} {
			bot := &firstSendFails{err: c.err}
			ok, err := buttonChannel(bot, &stubResolver{acct: seen}).DeliverButtons(context.Background(), identityID, 0, "notice", one)
			sends := bot.recorded()
			if c.delivered && (!ok || err != nil || len(sends) != 1 || sends[0].markup != nil || sends[0].text != "notice") {
				t.Fatalf("%s: (%v, %v) sends %+v, want the notice alone", c.name, ok, err, sends)
			}
			if !c.delivered && (ok || !errors.Is(err, c.err) || len(sends) != 0) {
				t.Fatalf("%s: (%v, %v) sends %+v, want the error and no resend", c.name, ok, err, sends)
			}
		}
	})

	t.Run("a refused keyboard under a split notice resends only its last part", func(t *testing.T) {
		t.Parallel()
		bot := &refusesKeyboards{}
		long := strings.Repeat("Però è lungo 🙂 ", 600)
		ok, err := buttonChannel(bot, &stubResolver{acct: seen}).DeliverButtons(context.Background(), identityID, 0, long, one)
		parts, sends := splitTelegramText(long, telegramTextCap), bot.recorded()
		if err != nil || !ok || bot.refused != 1 || len(parts) < 2 || len(sends) != len(parts) {
			t.Fatalf("(%v, %v) refused %d, %d sends of %d parts", ok, err, bot.refused, len(sends), len(parts))
		}
		for i, s := range sends {
			if s.text != RenderTelegramPushHTML(parts[i]) || s.markup != nil {
				t.Fatalf("send %d is not part %d alone", i+1, i+1)
			}
		}
	})

	t.Run("a channel that cannot push is not mine", func(t *testing.T) {
		t.Parallel()
		ok, err := NewChannel(Deps{Offline: true}).DeliverButtons(context.Background(), identityID, 0, "x", one)
		if ok || err != nil {
			t.Fatalf("(%v, %v), want (false, nil)", ok, err)
		}
	})
}
