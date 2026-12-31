package telegram

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
)

func messageCard(args string) approvaltext.Presentation {
	return approvaltext.Presentation{Key: approvaltext.GatewayKey, Message: true, Params: map[string]string{
		"tool": "mail__send_message", "risk": "destructive", "args": args,
	}}
}

func mailScopeOptions(t *testing.T) json.RawMessage {
	return optsJSON(t,
		[2]string{"Approve once", "gateway_scope:once:mail__send_message"},
		[2]string{"Approve mail__send_message for this conversation", "gateway_scope:session:mail__send_message"},
		[2]string{"Always approve mail__send_message, tasks included", "gateway_scope:always:mail__send_message"},
	)
}

func buttonTexts(rows [][]tele.InlineButton) string {
	var texts []string
	for _, row := range rows {
		for _, b := range row {
			texts = append(texts, b.Text)
		}
	}
	return strings.Join(texts, "|")
}

// A message is sent or not sent, and a longer yes says how far it reaches. The same card without the
// mark, as one stored before the mark existed, keeps today's.
func TestAMessageIsAnsweredWithInviaAndNonInviare(t *testing.T) {
	t.Parallel()
	const longer = "Approva mail__send_message per questa conversazione|Approva sempre, anche nei task: mail__send_message"
	const reach = "Invia sempre questo tipo di messaggi, a chiunque, in questa conversazione|Invia sempre questo tipo di messaggi, a chiunque, anche nei task"
	short := messageCard("to: a@example.net")
	unmarked := short
	unmarked.Message = false
	for name, c := range map[string]struct {
		card    approvaltext.Presentation
		options json.RawMessage
		want    string
	}{
		"with scopes":            {short, mailScopeOptions(t), "Invia|" + reach + "|Non inviare"},
		"with once alone":        {short, optsJSON(t, [2]string{"Approve once", "gateway_scope:once:mail__send_message"}), "Invia|Non inviare"},
		"too long for Telegram":  {messageCard("to: a@example.net\nbody: " + strings.Repeat("riga ", 1500)), mailScopeOptions(t), "Non inviare"},
		"not a message":          {unmarked, mailScopeOptions(t), "Approva una volta|" + longer + "|Rifiuta"},
		"not one, and no scopes": {unmarked, nil, "Approva|Rifiuta"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bot := &hitlBot{}
			newHitl(&fakeResume{pending: []askuser.Pending{parkedPause(t, c.card, c.options)}}, nil).prompt(context.Background(), bot, 42, "conv")
			sends := bot.recorded()
			if len(sends) != 1 {
				t.Fatalf("sends = %d, want one card", len(sends))
			}
			if got := buttonTexts(sends[0].markup.InlineKeyboard); got != c.want {
				t.Errorf("buttons = %s\nwant      %s", got, c.want)
			}
		})
	}
}

// The toast says the decision: it is sent before the message is, so it never says it left.
func TestAMessagesToastSaysTheDecision(t *testing.T) {
	t.Parallel()
	unmarked := messageCard("to: a@example.net")
	unmarked.Message = false
	for name, c := range map[string]struct {
		card   approvaltext.Presentation
		action string
		want   string
	}{
		"a message sent":     {messageCard("to: a@example.net"), askuser.ActionAccept, "Invio approvato ✓"},
		"a message not sent": {messageCard("to: a@example.net"), askuser.ActionDecline, "Invio rifiutato"},
		"a deletion run":     {unmarked, askuser.ActionAccept, "Confermato ✓"},
		"a deletion refused": {unmarked, askuser.ActionDecline, "Rifiutato"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resume := &fakeResume{pending: []askuser.Pending{parkedPause(t, c.card, mailScopeOptions(t))}, clearPendingOnSubmit: true}
			tg := dispatchChannel(t, &recordingTurn{}, func(d *Deps) { d.Resume = resume })
			bot := &dispatchBot{}
			cb := &tele.Callback{Message: chatMsg(84), Data: callbackData(parkedToken, c.action, "0")}
			if err := tg.onCallback(context.Background())(tele.NewContext(bot, tele.Update{Callback: cb})); err != nil {
				t.Fatal(err)
			}
			tg.wg.Wait()
			if got := bot.responseTexts(); len(got) != 1 || got[0] != c.want {
				t.Errorf("toasts = %q, want %q", got, c.want)
			}
		})
	}
}

// The words change, not what a press sends.
func TestAMessagesButtonsAnswerAsBefore(t *testing.T) {
	t.Parallel()
	for i, want := range []submitCall{
		{parkedToken, askuser.ActionAccept, "gateway_scope:once:mail__send_message"},
		{parkedToken, askuser.ActionAccept, "gateway_scope:session:mail__send_message"},
		{parkedToken, askuser.ActionAccept, "gateway_scope:always:mail__send_message"},
		{parkedToken, askuser.ActionDecline, ""},
	} {
		resume := &fakeResume{pending: []askuser.Pending{parkedPause(t, messageCard("to: a@example.net"), mailScopeOptions(t))}}
		bot := &hitlBot{}
		h := newHitl(resume, resume.resumeTurn)
		h.prompt(context.Background(), bot, 42, "conv")
		button := bot.recorded()[0].markup.InlineKeyboard[i][0]
		h.handleCallback(context.Background(), button.Data, "conv")
		if calls := resume.calls(); len(calls) != 1 || calls[0] != want {
			t.Errorf("%s submitted %+v, want %+v", button.Text, calls, want)
		}
	}
}
