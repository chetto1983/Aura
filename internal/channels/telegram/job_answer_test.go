package telegram

import (
	"context"
	"errors"
	"iter"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
)

const (
	jobOwner = "11111111-1111-1111-1111-111111111111"
	jobChat  = int64(4242)
	jobKey   = "f-0123456789abcdef"
)

// fakeJobs is the runner's side: one lock, and the answer it prepares.
type fakeJobs struct {
	mu     sync.Mutex
	lock   sync.Mutex
	turn   iter.Seq2[*agent.Event, error] // nil: the conversation has to wait
	err    error
	asked  []string
	bound  []context.Context
	during func()
}

func (f *fakeJobs) TryLockThread(context.Context, string) (func(), bool) {
	return f.lock.Unlock, f.lock.TryLock()
}

func (f *fakeJobs) PreparePendingSteer(ctx context.Context, conv, key string) (iter.Seq2[*agent.Event, error], bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked, f.bound = append(f.asked, conv+" "+key), append(f.bound, ctx)
	if f.during != nil {
		f.during()
	}
	return f.turn, f.turn != nil, f.err
}

func (f *fakeJobs) free(t *testing.T) {
	t.Helper()
	if !f.lock.TryLock() {
		t.Fatal("the conversation is still held")
	}
	f.lock.Unlock()
}

func jobChannel(jobs *fakeJobs, resume resumeRunner) (*Telegram, *sendRecorder) {
	bot := &sendRecorder{}
	tg := NewChannel(Deps{Offline: true, Jobs: jobs, Resume: resume, StatusThrottleMS: 1, ContentThrottleMS: 1, ChatRateLimitMS: 1})
	tg.buildDispatch()
	tg.deliverBot, tg.deliverResolver = bot, &stubResolver{linked: []Account{{TelegramUserID: jobChat, IdentityID: jobOwner}}}
	return tg, bot
}

func saysThat(text string) iter.Seq2[*agent.Event, error] {
	return func(yield func(*agent.Event, error) bool) { yield(textEvent(text), nil) }
}

func textsWith(bot *sendRecorder, part string) (n int) {
	for _, send := range bot.recorded() {
		if strings.Contains(send.text, part) && send.to.Recipient() == "4242" {
			n++
		}
	}
	return n
}

// The answer to a job asked for on Telegram is shown in its chat, once, as the person's own and under
// an operation of its own, and the chat and the conversation are free after it.
func TestAJobsAnswerIsShownInItsChat(t *testing.T) {
	t.Parallel()
	jobs := &fakeJobs{turn: saysThat("Ecco i prezzi")}
	tg, bot := jobChannel(jobs, nil)
	mine, started, err := tg.AnswerJob(t.Context(), jobOwner, convID(jobChat), jobKey)
	if !mine || !started || err != nil {
		t.Fatalf("answer = %v, %v, %v", mine, started, err)
	}
	tg.wg.Wait()
	if n := textsWith(bot, "Ecco i prezzi"); n != 1 {
		t.Fatalf("the chat got the answer %d times: %+v", n, bot.recorded())
	}
	if !slices.Equal(jobs.asked, []string{convID(jobChat) + " " + jobKey}) {
		t.Fatalf("prepared %v", jobs.asked)
	}
	ctx := jobs.bound[0]
	operation, bound := idempotency.OperationFromContext(ctx)
	if identityctx.IdentityID(ctx) != jobOwner || !bound || operation.Key.Scope != idempotency.ScopeBackgroundWake {
		t.Fatalf("ran as %q under %+v", identityctx.IdentityID(ctx), operation.Key)
	}
	jobs.free(t)
	if !tg.cmds.registerTurn(jobChat, func() {}) {
		t.Fatal("the chat is still taken")
	}
}

// Nothing is shown and nothing stays held while the conversation or the chat is busy, while the job
// has to wait, on an error, for another's conversation and once the channel stops.
func TestAJobsAnswerWaits(t *testing.T) {
	t.Parallel()
	down := errors.New("connection refused")
	for _, tc := range []struct {
		name  string
		conv  string
		setup func(*Telegram, *fakeJobs)
		mine  bool
		err   error
	}{
		{name: "a conversation of the cockpit", conv: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"},
		{name: "the job has to wait", mine: true, setup: func(_ *Telegram, j *fakeJobs) { j.turn = nil }},
		{name: "the inbox fails", mine: true, err: down, setup: func(_ *Telegram, j *fakeJobs) { j.err = down }},
		{name: "the chat has a turn", mine: true, setup: func(tg *Telegram, _ *fakeJobs) { tg.cmds.registerTurn(jobChat, func() {}) }},
		{name: "a message comes in between", mine: true, setup: func(tg *Telegram, j *fakeJobs) {
			j.during = func() { tg.cmds.registerTurn(jobChat, func() {}) }
		}},
		{name: "the channel is stopping", mine: true, setup: func(tg *Telegram, _ *fakeJobs) { _ = tg.Stop(context.Background()) }},
		{name: "the links cannot be read", err: down, setup: func(tg *Telegram, _ *fakeJobs) {
			tg.deliverResolver = &stubResolver{linkedErr: down}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			jobs := &fakeJobs{turn: saysThat("Ecco i prezzi")}
			tg, bot := jobChannel(jobs, nil)
			if tc.setup != nil {
				tc.setup(tg, jobs)
			}
			conv := convID(jobChat)
			if tc.conv != "" {
				conv = tc.conv
			}
			mine, started, err := tg.AnswerJob(t.Context(), jobOwner, conv, jobKey)
			tg.wg.Wait()
			if mine != tc.mine || started || !errors.Is(err, tc.err) || len(bot.recorded()) != 0 {
				t.Fatalf("answer = %v, %v, %v with %+v sent", mine, started, err, bot.recorded())
			}
			jobs.free(t)
		})
	}

	jobs := &fakeJobs{turn: saysThat("Ecco i prezzi")}
	tg, _ := jobChannel(jobs, nil)
	jobs.lock.Lock()
	if mine, started, err := tg.AnswerJob(t.Context(), jobOwner, convID(jobChat), jobKey); !mine || started || err != nil || len(jobs.asked) != 0 {
		t.Fatalf("a busy conversation = %v, %v, %v after preparing %v", mine, started, err, jobs.asked)
	}
	jobs.lock.Unlock()
}

// /cancel stops the answer, as it stops one to a message.
func TestCancelStopsAJobsAnswer(t *testing.T) {
	t.Parallel()
	running := make(chan struct{})
	jobs := &fakeJobs{}
	jobs.turn = func(func(*agent.Event, error) bool) {
		close(running)
		<-jobs.bound[0].Done()
	}
	tg, _ := jobChannel(jobs, nil)
	if _, started, err := tg.AnswerJob(t.Context(), jobOwner, convID(jobChat), jobKey); !started || err != nil {
		t.Fatalf("answer = %v, %v", started, err)
	}
	<-running
	tg.cmds.cancel(jobChat)
	tg.wg.Wait()
	jobs.free(t)
}

// A worker's question is shown by its own token, whichever else waits in the chat; one answered
// meanwhile is not.
func TestAWorkersQuestionIsShownInItsChat(t *testing.T) {
	t.Parallel()
	resume := &fakeResume{pending: []askuser.Pending{
		{Token: "older", Kind: "clarification", Question: "Quale casella?"},
		{Token: "mine", Kind: "clarification", Question: "Quale listino?"},
	}}
	tg, bot := jobChannel(nil, resume)
	for _, token := range []string{"mine", "answered"} {
		if mine, err := tg.ShowPause(t.Context(), jobOwner, convID(jobChat), token); !mine || err != nil {
			t.Fatalf("show %q = %v, %v", token, mine, err)
		}
	}
	if sends := bot.recorded(); len(sends) != 1 || sends[0].text != "Quale listino?" || sends[0].to.Recipient() != "4242" {
		t.Fatalf("sent %+v, want the question once", sends)
	}
	if mine, err := tg.ShowPause(t.Context(), jobOwner, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "mine"); mine || err != nil {
		t.Fatalf("a cockpit conversation = %v, %v", mine, err)
	}
	resume.pendingErr = errors.New("connection refused")
	if _, err := tg.ShowPause(t.Context(), jobOwner, convID(jobChat), "mine"); err == nil {
		t.Fatal("a pause that could not be read passed for one not there")
	}
}
