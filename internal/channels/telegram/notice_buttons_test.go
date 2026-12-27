package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/channels"
)

// An alert sent before the alerts were removed still shows its buttons: a press is answered in words
// by the endpoint the bot registers, whatever it carries, and an unlinked chat is told to link.
func TestAnOldAlertsButtonSaysTheAlertIsGone(t *testing.T) {
	t.Parallel()
	owner := profileAccount()
	for _, c := range []struct {
		data       string
		accountErr error
		want       string
	}{
		{data: "ma|7|y", want: "Avviso non più disponibile"},
		{data: "ma|7|n", want: "Avviso non più disponibile"},
		{data: "ma|7|maybe", want: "Avviso non più disponibile"},
		{data: "ma|7|y", accountErr: errors.New("no rows"), want: activationRequiredToast},
	} {
		answered := make(chan string, 1)
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Text string `json:"text"`
			}
			if strings.HasSuffix(r.URL.Path, "/answerCallbackQuery") && json.NewDecoder(r.Body).Decode(&body) == nil {
				answered <- body.Text
			}
			_, _ = io.WriteString(w, `{"ok":true,"result":true}`)
		}))
		bot, err := tele.NewBot(tele.Settings{Token: "123:offline", URL: api.URL, Offline: true, Synchronous: true})
		if err != nil {
			t.Fatal(err)
		}
		tg := dispatchChannel(t, &recordingTurn{}, func(d *Deps) {
			d.profileAccounts = profileAccountFake{acct: owner, err: c.accountErr}
		})
		tg.registerHandlers(context.Background(), bot)
		bot.ProcessUpdate(tele.Update{Callback: &tele.Callback{
			ID: "press", Message: chatMsg(owner.TelegramUserID), Sender: &tele.User{ID: owner.TelegramUserID}, Data: "\faura_alert|" + c.data,
		}})
		select {
		case got := <-answered:
			if got != c.want {
				t.Errorf("%q answered %q, want %q", c.data, got, c.want)
			}
		default:
			t.Errorf("%q was not answered: the button keeps spinning", c.data)
		}
		api.Close()
	}
}

func TestACallbackOneByteOverTheCapDoesNotFit(t *testing.T) {
	t.Parallel()
	if fitsCallback(followCallbackUnique, strings.Repeat("x", callbackDataMaxBytes-len(followCallbackUnique)-1)) {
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

// The answers go under the notice as an inline keyboard, two to a row, on the aura_follow endpoint;
// the notice stays plain text with no link preview, and a long one carries them on its last part.
func TestDeliverButtonsShowsTheAnswers(t *testing.T) {
	t.Parallel()
	const identityID = "11111111-1111-1111-1111-111111111111"
	seen := Account{TelegramUserID: 4242, IdentityID: identityID}
	named := Account{TelegramUserID: 4343, IdentityID: identityID}
	one := []channels.Button{{Text: "Prepara il sollecito", Data: "mf|7|s"}, {Text: "Non serve più", Data: "mf|7|n"}}

	t.Run("the account seen last", func(t *testing.T) {
		t.Parallel()
		bot := &sendRecorder{}
		ok, err := buttonChannel(bot, &stubResolver{acct: seen}).DeliverButtons(context.Background(), identityID, 0, "«Perché»: ha scritto Zoë.", one)
		sends := bot.recorded()
		if err != nil || !ok || len(sends) != 1 || sends[0].to != tele.ChatID(seen.TelegramUserID) {
			t.Fatalf("(%v, %v) sends %+v", ok, err, sends)
		}
		want := [][]string{{"Prepara il sollecito=aura_follow|mf|7|s", "Non serve più=aura_follow|mf|7|n"}}
		if got := keyboardOf(sends[0].markup); !slices.EqualFunc(got, want, slices.Equal) {
			t.Fatalf("keyboard %v, want %v", got, want)
		}
		if !sends[0].noPreview || sends[0].parseMode != tele.ModeHTML {
			t.Fatalf("send %+v, want a formatted push with no preview", sends[0])
		}
	})

	t.Run("a named account, several follow-ups, a long notice", func(t *testing.T) {
		t.Parallel()
		two := append(slices.Clone(one), channels.Button{Text: "2 · Prepara il sollecito", Data: "mf|8|s"}, channels.Button{Text: "2 · Non serve più", Data: "mf|8|n"})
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
		if got := keyboardOf(sends[len(sends)-1].markup); len(got) != 2 || got[1][0] != "2 · Prepara il sollecito=aura_follow|mf|8|s" {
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
		huge := []channels.Button{{Text: "Non serve più", Data: strings.Repeat("x", 60)}}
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
