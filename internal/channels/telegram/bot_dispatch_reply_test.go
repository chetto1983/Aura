package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/runner"
)

// onceAnswered is a pause store in which a question is answered once, as Postgres has it. An answer
// waits a moment for a second one, so that two handlers of one message meet there.
type onceAnswered struct {
	*fakeResume
	mu      sync.Mutex
	answers int
	both    chan struct{}
}

func (r *onceAnswered) SubmitAnswer(ctx context.Context, token string, resp runner.ResponseInput) (runner.ResolveDirective, error) {
	r.mu.Lock()
	r.answers++
	second := r.answers == 2
	if second {
		close(r.both)
	}
	r.mu.Unlock()
	if second {
		return runner.ResolveDirective{}, fmt.Errorf("submit answer: %w", askuser.ErrPauseNotFound)
	}
	select {
	case <-r.both:
	case <-time.After(300 * time.Millisecond):
	}
	return r.fakeResume.SubmitAnswer(ctx, token, resp)
}

// The person's reply to a question goes through the bot as Telegram delivers it, with telebot's
// handlers beside each other as in production: it is one answer, and nothing calls it lost.
func TestAReplyToAQuestionIsOneAnswer(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var sent []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text string `json:"text"`
		}
		if strings.HasSuffix(r.URL.Path, "/sendMessage") && json.NewDecoder(r.Body).Decode(&body) == nil {
			mu.Lock()
			sent = append(sent, body.Text)
			mu.Unlock()
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1}}`)
	}))
	defer api.Close()
	settings, _ := botSettings("123:offline", true, defaultPollLimits, nil)
	settings.URL = api.URL
	bot, err := tele.NewBot(settings)
	if err != nil {
		t.Fatal(err)
	}
	resume := &onceAnswered{both: make(chan struct{}), fakeResume: &fakeResume{
		clearPendingOnSubmit: true, pending: []askuser.Pending{{Token: "ask", Kind: "clarification", Question: "Quale zona?"}},
	}}
	turns := &recordingTurn{}
	tg := dispatchChannel(t, turns, func(d *Deps) { d.Resume = resume })
	tg.registerHandlers(context.Background(), bot)

	answer := chatMsg(91)
	answer.ID, answer.Text, answer.ReplyTo = 7, "il centro", &tele.Message{ID: 1}
	bot.ProcessUpdate(tele.Update{Message: answer})
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if calls, _ := turns.snapshot(); calls > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the answer did not let Aura go on")
		}
	}
	time.Sleep(500 * time.Millisecond) // a second handler would have spoken by now
	tg.wg.Wait()

	if calls := resume.calls(); resume.answers != 1 || len(calls) != 1 || calls[0].content != "il centro" {
		t.Errorf("answered %d times, %+v, want the person's answer once", resume.answers, calls)
	}
	if _, msgs := turns.snapshot(); !slices.Equal(msgs, []string{"<resume>"}) {
		t.Errorf("turns ran on %q, want only the one that goes on", msgs)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, text := range sent {
		if strings.HasPrefix(text, "⚠️") {
			t.Errorf("the person reads %q of an answer that was taken", text)
		}
	}
}

type refused struct{}

func (refused) RoundTrip(*http.Request) (*http.Response, error) { return nil, io.ErrUnexpectedEOF }

// "/cancel" typed as a reply to the question cancels it: it is not the answer.
func TestACancelInAReplyIsNotAnAnswer(t *testing.T) {
	t.Parallel()
	resume := &fakeResume{pending: []askuser.Pending{{Token: "ask", Kind: "clarification", Question: "Quale zona?"}}}
	bot, err := tele.NewBot(tele.Settings{Token: "123:offline", Offline: true, Synchronous: true, Client: &http.Client{Transport: refused{}}})
	if err != nil {
		t.Fatal(err)
	}
	tg := dispatchChannel(t, &recordingTurn{}, func(d *Deps) { d.Resume = resume })
	tg.registerHandlers(context.Background(), bot)
	msg := chatMsg(92)
	msg.ID, msg.Text, msg.ReplyTo = 8, "/cancel", &tele.Message{ID: 1}
	bot.ProcessUpdate(tele.Update{Message: msg})
	tg.wg.Wait()
	if calls := resume.calls(); len(calls) != 1 || calls[0].action != askuser.ActionCancel {
		t.Fatalf("submitted %+v, want one cancel", calls)
	}
}
