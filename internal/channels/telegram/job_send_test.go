package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/steer/steertest"
)

// jobPhone is the chat of a job's answer as its person sees it: refuse decides what does not get there.
type jobPhone struct {
	mu     sync.Mutex
	refuse func(call, text string) error
	typed  int
	shown  []string // the messages, an edited one in its place
}

func (p *jobPhone) Notify(tele.Recipient, tele.ChatAction, ...any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.typed++
	return p.refuse("typing", "")
}

func (p *jobPhone) Send(_ tele.Recipient, what any, _ ...any) (*tele.Message, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	text, _ := what.(string)
	if err := p.refuse("send", text); err != nil {
		return nil, err
	}
	p.shown = append(p.shown, text)
	return &tele.Message{ID: len(p.shown)}, nil
}

func (p *jobPhone) Edit(msg tele.Editable, what any, _ ...any) (*tele.Message, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	text, _ := what.(string)
	if err := p.refuse("edit", text); err != nil {
		return nil, err
	}
	sent := msg.(*tele.Message)
	p.shown[sent.ID-1] = text
	return sent, nil
}

func (p *jobPhone) times(part string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Count(strings.Join(p.shown, "\n"), part)
}

// answersAJob is a channel in front of phone, and the errors it logs.
func answersAJob(t *testing.T, phone *jobPhone, turn iter.Seq2[*agent.Event, error]) (*Telegram, *fakeJobs, *bytes.Buffer) {
	t.Helper()
	jobs := &fakeJobs{turn: turn}
	tg, _ := jobChannel(jobs, nil)
	tg.deliverBot = phone
	logged, before := &bytes.Buffer{}, slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logged, &slog.HandlerOptions{Level: slog.LevelError})))
	t.Cleanup(func() { slog.SetDefault(before) })
	return tg, jobs, logged
}

func answerTheJob(t *testing.T, tg *Telegram, jobs *fakeJobs) {
	t.Helper()
	if mine, _, err := tg.AnswerJob(t.Context(), jobOwner, convID(jobChat), jobKey); !mine || err != nil {
		t.Fatalf("answer = %v, %v", mine, err)
	}
	tg.wg.Wait()
	jobs.free(t)
	if !tg.cmds.registerTurn(jobChat, func() {}) {
		t.Fatal("the chat is still taken")
	}
	tg.cmds.unregisterTurn(jobChat)
}

var errUnreachable = errors.New("dial tcp: connection refused")

// askedToWait is the client's own error for a 429.
func askedToWait(t *testing.T, seconds int) error {
	t.Helper()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after %d","parameters":{"retry_after":%d}}`, seconds, seconds)
	}))
	defer api.Close()
	bot, err := tele.NewBot(tele.Settings{URL: api.URL, Offline: true, Client: api.Client()})
	if err != nil {
		t.Fatal(err)
	}
	return bot.Notify(tele.ChatID(jobChat), tele.Typing)
}

// While Telegram cannot be reached, or asks to be left alone, no answer is made: the job stays owed and
// is answered once the chat can have it.
func TestAJobWaitsForAChatThatCannotBeReached(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		wait time.Duration
	}{
		"unreachable":       {errUnreachable, 30 * time.Second},
		"too many requests": {askedToWait(t, 120), 2 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				down := true
				phone := &jobPhone{refuse: func(string, string) error {
					if down {
						return c.err
					}
					return nil
				}}
				answers := 0
				tg, jobs, _ := answersAJob(t, phone, func(yield func(*agent.Event, error) bool) {
					answers++
					yield(textEvent("Ecco i prezzi"), nil)
				})
				answerTheJob(t, tg, jobs)
				time.Sleep(c.wait - time.Second)
				answerTheJob(t, tg, jobs)
				if answers != 0 || phone.typed != 1 {
					t.Fatalf("%d answers were made and the chat tried %d times, want none and once", answers, phone.typed)
				}
				down = false
				time.Sleep(time.Second)
				answerTheJob(t, tg, jobs)
				if n := phone.times("Ecco i prezzi"); answers != 1 || n != 1 {
					t.Fatalf("%d answers were made and %d shown, want one", answers, n)
				}
			})
		})
	}
}

// What Telegram did not take of a job's answer is sent again, that alone and in its place.
func TestAJobsTextArrivesOnceThoughRefused(t *testing.T) {
	long := strings.Repeat("a", telegramTextCap-1) + "\nla coda"
	same := tele.NewError(400, "Bad Request: message is not modified: specified new message content and reply markup are exactly the same")
	says := func(events ...*agent.Event) iter.Seq2[*agent.Event, error] {
		return func(yield func(*agent.Event, error) bool) {
			for _, ev := range events {
				if !yield(ev, nil) {
					return
				}
			}
		}
	}
	for name, c := range map[string]struct {
		turn    iter.Seq2[*agent.Event, error]
		call    string // which call is refused, any when empty
		refused string // of a text that holds this
		err     error
		want    []string
		waits   bool
	}{
		"the whole answer": {
			says(textEvent("Ecco i prezzi")), "", "Ecco", errUnreachable, []string{"Ecco i prezzi"}, true,
		},
		"its second part": {
			says(textEvent(long)), "", "la coda", errUnreachable, []string{long[:telegramTextCap-1], "la coda"}, true,
		},
		"the end of a draft": {
			says(textEvent("Ecco"), textEvent(" i prezzi")), "edit", "Ecco", errUnreachable, []string{"Ecco i prezzi", "Ecco"}, true,
		},
		"a message before the last": {
			says(textEvent("Guardo"), toolStartEvent("c1", "x"), textEvent("Ecco i prezzi")), "", "Guardo",
			errUnreachable, []string{"Guardo", "Ecco i prezzi"}, true,
		},
		"nothing, the draft was whole": {
			says(textEvent("Ecco i prezzi")), "edit", "Ecco", same, []string{"Ecco i prezzi"}, false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				phone := &jobPhone{refuse: func(call, text string) error {
					if time.Since(start) < 4*time.Second && (c.call == "" || c.call == call) && strings.Contains(text, c.refused) {
						return c.err
					}
					return nil
				}}
				tg, jobs, logged := answersAJob(t, phone, c.turn)
				answerTheJob(t, tg, jobs)
				for _, part := range c.want {
					if n := phone.times(part); n != 1 {
						t.Errorf("%.20q is in the chat %d times, want once", part, n)
					}
				}
				if waited := time.Since(start) > 4*time.Second; waited != c.waits || logged.Len() != 0 {
					t.Errorf("after %v, logged %q", time.Since(start), logged)
				}
			})
		})
	}
}

// Sending again has an end, and says so. A chat that blocked the bot does not hold the job for ever: the
// answer is made, and stays in its conversation.
func TestAJobsTextIsGivenUpInTheEnd(t *testing.T) {
	for name, c := range map[string]struct {
		err, typing error
		after       time.Duration
	}{
		"unreachable again":       {errUnreachable, nil, 65 * time.Second},
		"asked to wait longer":    {askedToWait(t, 30), nil, 105 * time.Second},
		"asked to wait an hour":   {askedToWait(t, 3600), nil, 0},
		"a bot that was blocked":  {tele.ErrBlockedByUser, tele.ErrBlockedByUser, 0},
		"a token no longer valid": {tele.ErrUnauthorized, tele.ErrUnauthorized, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				phone := &jobPhone{refuse: func(call, _ string) error {
					if call == "typing" {
						return c.typing
					}
					return c.err
				}}
				answers := 0
				tg, jobs, logged := answersAJob(t, phone, func(yield func(*agent.Event, error) bool) {
					answers++
					yield(textEvent("Ecco i prezzi"), nil)
				})
				start := time.Now()
				answerTheJob(t, tg, jobs)
				if waited := time.Since(start).Truncate(time.Second); waited != c.after || answers != 1 {
					t.Errorf("given up after %v and %d answers, want %v and one", waited, answers, c.after)
				}
				if n := strings.Count(logged.String(), "level=ERROR"); n != 1 {
					t.Errorf("%d errors logged, want one: %s", n, logged)
				}
			})
		})
	}
}

// withRefusedText starts a job's answer whose text the chat never takes, and returns while it waits.
func withRefusedText(t *testing.T, turn turnDriver, inbox SteerPusher) (*Telegram, *jobPhone) {
	t.Helper()
	phone := &jobPhone{refuse: func(call, _ string) error {
		if call == "typing" {
			return nil
		}
		return errUnreachable
	}}
	tg, jobs, _ := answersAJob(t, phone, saysThat("Ecco i prezzi"))
	seeded := newFakeMemoryStore()
	seeded.markCompleted(profileAccount().IdentityID)
	tg.deps.Turn, tg.deps.Steer, tg.deps.Profile = turn, inbox, seeded
	tg.deps.profileAccounts = profileAccountFake{acct: profileAccount()}
	tg.buildDispatch()
	if _, started, err := tg.AnswerJob(t.Context(), jobOwner, convID(jobChat), jobKey); !started || err != nil {
		t.Fatalf("answer = %v, %v", started, err)
	}
	time.Sleep(time.Second)
	jobs.free(t)
	return tg, phone
}

// The channel's stop ends the wait at once.
func TestNothingIsSentAgainAfterTheChannelStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tg, _ := withRefusedText(t, nil, nil)
		start := time.Now()
		if err := tg.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		tg.wg.Wait()
		if waited := time.Since(start); waited > 0 {
			t.Errorf("the wait went on for %v", waited)
		}
	})
}

// The job's turn is over while its text waits to be sent again: what the person writes meanwhile has an
// answer of its own, and that turn is still the chat's when the last try ends.
func TestAMessageDuringTheNewTriesIsATurnOfItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var written []string
		inbox := steertest.New(steer.Config{})
		tg, _ := withRefusedText(t, func(_ context.Context, _ string, msg *TurnMessage) iter.Seq2[*agent.Event, error] {
			written = append(written, msg.Visible)
			return func(func(*agent.Event, error) bool) { <-release }
		}, inbox)
		message := chatMsg(jobChat)
		message.Text = "E i tempi di consegna?"
		if err := tg.onText(t.Context())(msgContext(&dispatchBot{}, message)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if steered := inbox.Drain(convID(jobChat)); len(written) != 1 || written[0] != message.Text || len(steered) != 0 {
			t.Errorf("turns of %q and steers %v, want one turn", written, steered)
		}
		if tg.cmds.registerTurn(jobChat, func() {}) {
			t.Error("the end of the new tries let go of the newer turn's chat")
		}
		close(release)
		tg.wg.Wait()
	})
}
