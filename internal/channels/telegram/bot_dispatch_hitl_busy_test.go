package telegram

import (
	"context"
	"errors"
	"fmt"
	"testing"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/runner"
)

// Final review B, Minor 1: a /cancel or a typed answer the runner refused because a turn still
// holds the conversation says so, as the buttons' toast and the cockpit do, instead of the
// generic "could not record your answer". One that comes after the question was closed, from the
// cockpit or by its expiry, says that: another try would not help. Any other failure keeps the
// generic notice.
func TestAnAnswerNotTakenSaysWhy(t *testing.T) {
	t.Parallel()
	question := askuser.Pending{Token: "ask-token", ConversationID: "conv", Kind: "ask_user", Question: "Quale cartella?"}
	for name, tc := range map[string]struct {
		err  error
		send func(tg *Telegram, c tele.Context) bool
		want string
	}{
		"a /cancel on a busy turn": {
			err:  fmt.Errorf("resolve: %w", runner.ErrThreadBusy),
			send: func(tg *Telegram, c tele.Context) bool { return tg.cancelPendingPause(context.Background(), c, 84) },
			want: hitlBusyMsg,
		},
		"a typed answer on a busy turn": {
			err: fmt.Errorf("resolve: %w", runner.ErrThreadBusy),
			send: func(tg *Telegram, c tele.Context) bool {
				return tg.hitlHandlesText(context.Background(), c, 84, "documenti")
			},
			want: hitlBusyMsg,
		},
		"another failure": {
			err: errors.New("no database"),
			send: func(tg *Telegram, c tele.Context) bool {
				return tg.hitlHandlesText(context.Background(), c, 84, "documenti")
			},
			want: hitlSubmitErrorMsg,
		},
		"a question answered in the cockpit": {
			err: fmt.Errorf("resolve: %w", askuser.ErrPauseNotFound),
			send: func(tg *Telegram, c tele.Context) bool {
				return tg.hitlHandlesText(context.Background(), c, 84, "documenti")
			},
			want: "Questa domanda non è più aperta: ha già avuto una risposta o è scaduta. Se il tuo messaggio serve ancora, mandalo di nuovo.",
		},
		"a question that expired": {
			err: fmt.Errorf("resolve: %w", askuser.ErrPauseExpired),
			send: func(tg *Telegram, c tele.Context) bool {
				return tg.hitlHandlesText(context.Background(), c, 84, "documenti")
			},
			want: "Questa domanda non è più aperta: ha già avuto una risposta o è scaduta. Se il tuo messaggio serve ancora, mandalo di nuovo.",
		},
		"a /cancel of a question already closed": {
			err:  fmt.Errorf("resolve: %w", askuser.ErrPauseNotFound),
			send: func(tg *Telegram, c tele.Context) bool { return tg.cancelPendingPause(context.Background(), c, 84) },
			want: "Questa domanda non è più aperta: ha già avuto una risposta o è scaduta.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resume := &fakeResume{pending: []askuser.Pending{question}, submitErr: tc.err}
			tg := dispatchChannel(t, &recordingTurn{}, func(d *Deps) { d.Resume = resume })
			bot := &dispatchBot{}
			if !tc.send(tg, tele.NewContext(bot, tele.Update{Message: chatMsg(84)})) {
				t.Fatal("the answer was not handled as an answer")
			}
			if sent := bot.sentTexts(); len(sent) != 1 || sent[0] != tc.want {
				t.Fatalf("sent = %q, want %q", sent, tc.want)
			}
		})
	}
}
