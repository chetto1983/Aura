package telegram

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/channels"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailfollow"
)

// fakeFollowAnswers stands in for the store: rows 7 and 42 belong to owner.
type fakeFollowAnswers struct {
	owner                string
	subject, counterpart string
	deadline             time.Time // zero is Friday 26 December 2025 at nine
	err                  error
	scoped               []string
}

func (f *fakeFollowAnswers) Answer(ctx context.Context, identityID string, id int64, _ mailfollow.Action) (mailfollow.Follow, error) {
	f.scoped = append(f.scoped, identityctx.IdentityID(ctx)+"="+identityID)
	if f.err != nil {
		return mailfollow.Follow{}, f.err
	}
	if id != 7 && id != 42 || identityID != f.owner {
		return mailfollow.Follow{}, mailfollow.ErrUnknown
	}
	deadline := f.deadline
	if deadline.IsZero() {
		deadline = time.Date(2025, 12, 26, 9, 0, 0, 0, time.UTC)
	}
	return mailfollow.Follow{ID: id, Deadline: deadline, Subject: f.subject, Counterpart: f.counterpart}, nil
}

func pressFollow(t *testing.T, tg *Telegram, chatID int64, data string) string {
	t.Helper()
	return pressFollowOn(context.Background(), t, tg, &dispatchBot{}, chatID, data)
}

// pressFollowOn presses a button under a notice, a message the bot sent, and returns the toast.
func pressFollowOn(ctx context.Context, t *testing.T, tg *Telegram, bot *dispatchBot, chatID int64, data string) string {
	t.Helper()
	notice := chatMsg(chatID)
	notice.ID, notice.Sender = 900, &tele.User{ID: 1, IsBot: true}
	before := len(bot.responseTexts())
	cb := &tele.Callback{Message: notice, Sender: &tele.User{ID: chatID}, Data: data}
	if err := tg.onFollowFeedback(ctx)(tele.NewContext(bot, tele.Update{Callback: cb})); err != nil {
		t.Fatalf("press %q: %v", data, err)
	}
	got := bot.responseTexts()[before:]
	if len(got) != 1 {
		t.Fatalf("press %q answered %v, want one toast", data, got)
	}
	return got[0]
}

func TestFollowFeedbackToasts(t *testing.T) {
	t.Parallel()
	owner := profileAccount()
	answers := &fakeFollowAnswers{owner: owner.IdentityID}
	tg := dispatchChannel(t, &recordingTurn{}, func(d *Deps) {
		d.MailFollows = answers
		d.profileAccounts = profileAccountFake{acct: owner}
	})
	for data, want := range map[string]string{
		mailfollow.AnswerData(8, mailfollow.ActionDrop): "Non più disponibile",
		"mf|7|z": "Non più disponibile",
		"ma|7|y": "Non più disponibile",
		mailfollow.AnswerData(7, mailfollow.ActionDrop):     "Non la seguo più",
		mailfollow.AnswerData(7, mailfollow.ActionLater):    "Te lo ricordo ven 26",
		mailfollow.AnswerData(7, mailfollow.ActionContinue): "La seguo ancora",
	} {
		if got := pressFollow(t, tg, owner.TelegramUserID, data); got != want {
			t.Errorf("%q answered %q, want %q", data, got, want)
		}
	}
	for _, scoped := range answers.scoped {
		if scoped != owner.IdentityID+"="+owner.IdentityID {
			t.Errorf("answered as %q", scoped)
		}
	}
	answers.err = errors.New("down")
	if got := pressFollow(t, tg, owner.TelegramUserID, mailfollow.AnswerData(7, mailfollow.ActionDrop)); got != alertFailedToast {
		t.Errorf("a failure answered %q", got)
	}
}

func TestFollowFeedbackWithoutAStoreSaysItIsGone(t *testing.T) {
	t.Parallel()
	owner := profileAccount()
	tg := dispatchChannel(t, &recordingTurn{}, func(d *Deps) { d.profileAccounts = profileAccountFake{acct: owner} })
	data := mailfollow.AnswerData(7, mailfollow.ActionDrop)
	if got := pressFollow(t, tg, owner.TelegramUserID, data); got != "Non più disponibile" {
		t.Fatalf("answered %q", got)
	}
}

func TestAnswerDataFitsTelegram(t *testing.T) {
	t.Parallel()
	if !fitsCallback("aura_follow", mailfollow.AnswerData(math.MaxInt64, mailfollow.ActionLater)) {
		t.Fatal("the largest answer does not fit")
	}
}

// Each follow-up's buttons share a row and press back to the follow endpoint; alerts keep theirs.
func TestFollowButtonsPressTheirOwnEndpoint(t *testing.T) {
	t.Parallel()
	markup := alertKeyboard([]channels.Button{
		{Text: "1 · Continua a seguirla", Data: mailfollow.AnswerData(3, mailfollow.ActionContinue)},
		{Text: "2 · Prepara il sollecito", Data: mailfollow.AnswerData(9, mailfollow.ActionPrepare)},
		{Text: "2 · Non serve più", Data: mailfollow.AnswerData(9, mailfollow.ActionDrop)},
		{Text: "2 · Rimandami tra 3 giorni", Data: mailfollow.AnswerData(9, mailfollow.ActionLater)},
		{Text: "Utile", Data: "ma|9|y"}, {Text: "Non utile", Data: "ma|9|n"},
	})
	var rows []int
	var uniques []string
	for _, row := range markup.InlineKeyboard {
		rows = append(rows, len(row))
		for _, b := range row {
			uniques = append(uniques, b.Unique)
		}
	}
	want := []string{"aura_follow", "aura_follow", "aura_follow", "aura_follow", "aura_alert", "aura_alert"}
	if !slices.Equal(rows, []int{1, 2, 1, 2}) || !slices.Equal(uniques, want) {
		t.Fatalf("rows %v, uniques %v", rows, uniques)
	}
}

// The toast names the day the notice comes: a deadline on Friday evening is told on Monday.
func TestFollowFeedbackNamesTheDayOfTheNotice(t *testing.T) {
	t.Parallel()
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	owner := profileAccount()
	answers := &fakeFollowAnswers{owner: owner.IdentityID, deadline: time.Date(2026, 12, 25, 20, 0, 0, 0, rome)}
	tg := dispatchChannel(t, &recordingTurn{}, func(d *Deps) {
		d.MailFollows = answers
		d.profileAccounts = profileAccountFake{acct: owner}
	})
	got := pressFollow(t, tg, owner.TelegramUserID, mailfollow.AnswerData(7, mailfollow.ActionLater))
	if got != "Te lo ricordo lun 28" {
		t.Fatalf("answered %q", got)
	}
}
