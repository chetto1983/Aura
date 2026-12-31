package runner

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/steer/steertest"
)

const jobKey = "f-0123456789abcdef"

var jobResult = JobResult{
	Record: agent.JobRecord("Prezzi", "Rossi: 12 € <b>"),
	Line:   "The background job above has ended.",
	Said:   agent.FrameUntrustedPromptContent(steer.SourceWorker, "Rossi: 12 € <b>") + "\n\nVuoi che riprovi?",
}

// fakeJobs is an inbox of one job. onSettle runs before a settle counts.
type fakeJobs struct {
	owed     bool
	noLine   bool   // the job was stopped with nothing done
	settled  []bool // each settle's tell
	onSettle func()
}

func (f *fakeJobs) Job(_ context.Context, identityID, _, key string) (JobResult, bool, error) {
	if identityID == "" || key != jobKey {
		return JobResult{}, false, errors.New("the wrong job was asked for")
	}
	result := jobResult
	if f.noLine {
		result.Line, result.Said = "", ""
	}
	return result, f.owed, nil
}

func (f *fakeJobs) Settle(ctx context.Context, _, _, _ string, tell bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.onSettle != nil {
		f.onSettle()
	}
	f.owed = false
	f.settled = append(f.settled, tell)
	return nil
}

// cutClient is a model whose answers are cut off by cut, while there is one.
type cutClient struct {
	*agenttest.FakeClient
	cut func()
}

func (c *cutClient) Stream(ctx context.Context, req llm.Request) (<-chan llm.Chunk, error) {
	if c.cut == nil {
		return c.FakeClient.Stream(ctx, req)
	}
	c.cut()
	<-ctx.Done()
	return nil, ctx.Err()
}

// jobRunner is a runner with one ended job in a conversation, and the locked context a wake has.
func jobRunner(t *testing.T, rounds ...agenttest.FakeTurn) (*Runner, *fakeConvStore, *fakeJobs, *cutClient, string, context.Context) {
	t.Helper()
	client := &cutClient{FakeClient: agenttest.NewFakeClient(rounds...)}
	r, conv, _ := newTestRunner(t, agenttest.TitleClient{Main: client, Title: agenttest.NewFakeClient(agenttest.TextChunks("stop", "Prezzi"))})
	id := newConvID(t)
	mustCreate(t, r, id)
	jobs := &fakeJobs{owed: true}
	r.jobs = jobs
	unlock, ok := r.TryLockThread(context.Background(), id)
	if !ok {
		t.Fatal("cannot acquire thread")
	}
	t.Cleanup(unlock)
	return r, conv, jobs, client, id, WithThreadLockHeld(context.Background())
}

func answerJob(t *testing.T, ctx context.Context, r *Runner, id string) ([]*agent.Event, error) {
	t.Helper()
	turn, ready, err := r.PreparePendingSteer(ctx, id, jobKey)
	if err != nil || !ready {
		t.Fatalf("prepare: ready=%v err=%v", ready, err)
	}
	return drain(turn)
}

// written is a conversation's turns as "role:content", a record by its delivery key.
func written(conv *fakeConvStore, id string) []string {
	conv.mu.Lock()
	defer conv.mu.Unlock()
	var out []string
	for _, turn := range conv.turns[id] {
		text := turn.Content
		if turn.DeliveryKey != "" {
			text = turn.DeliveryKey
		}
		if turn.Interrupted != "" {
			text = "interrupted " + string(turn.Interrupted)
		}
		out = append(out, turn.Role+":"+text)
	}
	return out
}

func TestAJobsAnswerFollowsItsRecordAndSettlesIt(t *testing.T) {
	r, conv, jobs, client, id, ctx := jobRunner(t, agenttest.ToolCallTurn(textResponseCall("done", "Rossi costa 12 €")))
	var atSettle []string
	jobs.onSettle = func() { atSettle = written(conv, id) }
	if _, err := answerJob(t, ctx, r, id); err != nil {
		t.Fatal(err)
	}
	want := []string{"assistant:" + jobKey, "assistant:Rossi costa 12 €"}
	if !slices.Equal(atSettle, want) || !slices.Equal(jobs.settled, []bool{true}) {
		t.Fatalf("settled %v when the turns were %v, want once, told, after %v", jobs.settled, atSettle, want)
	}
	reads, asked := 0, false
	for _, m := range client.LastRequest().Messages {
		reads += strings.Count(m.Content, "Rossi: 12 €")
		asked = asked || m.Role == llm.RoleUser && reads == 1 && strings.Contains(m.Content, jobResult.Line)
	}
	if reads != 1 || !asked {
		t.Fatalf("the model reads the report %d times and is asked after it: %v, want once and yes", reads, asked)
	}
	if _, ready, err := r.PreparePendingSteer(ctx, id, jobKey); err != nil || ready || client.CallCount() != 1 {
		t.Fatalf("an answered job woke again: ready=%v err=%v", ready, err)
	}
}

// The person is given the job's own words, and nothing in the chat says that an answer failed.
func TestAJobIsToldInItsOwnWordsWhenTheModelFails(t *testing.T) {
	down := errors.New("provider is down")
	for name, round := range map[string]agenttest.FakeTurn{
		"before any text": {Err: down},
		"after some text": agenttest.TextThenErr(down, "Rossi co"),
	} {
		t.Run(name, func(t *testing.T) {
			r, conv, jobs, _, id, ctx := jobRunner(t, round, round, round, round)
			events, err := answerJob(t, ctx, r, id)
			if err != nil {
				t.Fatalf("the person was shown %v", err)
			}
			if want := []string{"assistant:" + jobKey, "assistant:" + JobSaidKey(jobKey)}; !slices.Equal(written(conv, id), want) {
				t.Fatalf("turns %v, want %v", written(conv, id), want)
			}
			if !slices.Equal(jobs.settled, []bool{true}) {
				t.Fatalf("settled %v, want once, told", jobs.settled)
			}
			last := events[len(events)-1]
			if last.LLMResponse == nil || last.LLMResponse.Content != "Rossi: 12 € <b>\n\nVuoi che riprovi?" {
				t.Fatalf("the person reads %+v, want the job's words without the envelope", last.LLMResponse)
			}
			if !events[len(events)-3].Actions.DiscardStreamed {
				t.Fatal("what the failed answer had streamed stays on the screen")
			}
		})
	}
}

// An agent whose model says nothing ends its turn with a line of its own, which is no result.
func TestAJobIsToldAfterAnAnswerWithNothingInIt(t *testing.T) {
	r, conv, jobs, _, id, ctx := jobRunner(t)
	events, err := answerJob(t, ctx, r, id)
	if err != nil {
		t.Fatal(err)
	}
	got := written(conv, id)
	if len(got) != 3 || got[2] != "assistant:"+JobSaidKey(jobKey) || !slices.Equal(jobs.settled, []bool{true}) {
		t.Fatalf("turns %v settled %v, want the job's words last, once", got, jobs.settled)
	}
	if last := events[len(events)-1]; !strings.HasPrefix(last.LLMResponse.Content, "Rossi: 12 €") {
		t.Fatalf("the person reads %q last", last.LLMResponse.Content)
	}
}

func TestAJobStaysOwedWhenNothingCouldBeStored(t *testing.T) {
	r, conv, jobs, _, id, ctx := jobRunner(t, agenttest.FakeTurn{Err: errors.New("provider is down")}, agenttest.FakeTurn{Err: errors.New("provider is down")})
	conv.failAppN = conv.appendN + 2 // the record is the first
	if _, err := answerJob(t, ctx, r, id); err == nil {
		t.Fatal("a lost answer was not told")
	}
	if len(jobs.settled) != 0 {
		t.Fatal("the job was settled with nothing stored")
	}
}

func TestAStoppedAnswerIsNotToldAndNotGivenAgain(t *testing.T) {
	r, conv, jobs, client, id, ctx := jobRunner(t)
	ctx, stop := context.WithCancel(ctx)
	client.cut = stop
	_, _ = answerJob(t, ctx, r, id)
	if !slices.Equal(jobs.settled, []bool{false}) {
		t.Fatalf("settled %v, want once and not told", jobs.settled)
	}
	if got := written(conv, id); len(got) != 2 || got[1] != "assistant:interrupted "+string(conversations.InterruptedStopped) {
		t.Fatalf("turns %v, want the stop said as for any answer", got)
	}
}

func TestADaemonThatStopsLeavesTheJobForTheNextOne(t *testing.T) {
	r, conv, jobs, client, id, ctx := jobRunner(t, agenttest.ToolCallTurn(textResponseCall("again", "eccolo")))
	ctx, stop := context.WithCancel(ctx)
	client.cut = func() { r.BeginShutdown(); stop() }
	_, _ = answerJob(t, ctx, r, id)
	if len(jobs.settled) != 0 || !slices.Equal(written(conv, id), []string{"assistant:" + jobKey}) {
		t.Fatalf("settled %v with the turns %v, want the record alone and the job still owed", jobs.settled, written(conv, id))
	}
	r.stopping.Store(false)
	client.cut = nil
	if _, err := answerJob(t, WithThreadLockHeld(context.Background()), r, id); err != nil {
		t.Fatal(err)
	}
	if want := []string{"assistant:" + jobKey, "assistant:eccolo"}; !slices.Equal(written(conv, id), want) || !slices.Equal(jobs.settled, []bool{true}) {
		t.Fatalf("after the restart the turns are %v, settled %v; want %v once", written(conv, id), jobs.settled, want)
	}
}

func TestAnAnswerThatEndsOnACardSettlesTheJob(t *testing.T) {
	r, _, jobs, _, id, ctx := jobRunner(t, agenttest.ToolCallTurn(askUserCall("ask", "quale?", "clarification")))
	turn, ready, err := r.PreparePendingSteer(ctx, id, jobKey)
	if err != nil || !ready {
		t.Fatalf("prepare: %v %v", ready, err)
	}
	for ev, err := range turn { // a host stops reading at the pause
		if err != nil {
			t.Fatal(err)
		}
		if ev.Actions.AwaitingInput != nil {
			break
		}
	}
	if !slices.Equal(jobs.settled, []bool{false}) {
		t.Fatalf("settled %v, want once, its card telling the phone", jobs.settled)
	}
	jobs.owed = true
	if _, ready, err := r.PreparePendingSteer(ctx, id, jobKey); err != nil || ready {
		t.Fatalf("another job was answered under an open card: ready=%v err=%v", ready, err)
	}
}

// What the person wrote while they waited has its own answer, and the job's follows it.
func TestThePersonsWaitingWordsComeBeforeTheJob(t *testing.T) {
	r, conv, jobs, client, id, ctx := jobRunner(t,
		agenttest.ToolCallTurn(textResponseCall("a", "391")), agenttest.ToolCallTurn(textResponseCall("b", "Rossi costa 12 €")))
	inbox := steertest.New(steer.Config{})
	r.steer = inbox
	if err := inbox.Push(id, "cockpit", "Quanto fa 17 per 23?"); err != nil {
		t.Fatal(err)
	}
	if _, err := answerJob(t, ctx, r, id); err != nil {
		t.Fatal(err)
	}
	want := []string{"user:Quanto fa 17 per 23?", "assistant:391", "assistant:" + jobKey, "assistant:Rossi costa 12 €"}
	if !slices.Equal(written(conv, id), want) || len(jobs.settled) != 1 || client.CallCount() != 2 {
		t.Fatalf("turns %v, want %v", written(conv, id), want)
	}
}

func TestAJobsAnswerNeedsTheLockAndALiveContext(t *testing.T) {
	r, _, jobs, client, id, ctx := jobRunner(t)
	if _, _, err := r.PreparePendingSteer(context.Background(), id, jobKey); err == nil {
		t.Fatal("accepted a missing conversation lock")
	}
	r.jobs = nil
	if _, ready, err := r.PreparePendingSteer(ctx, id, jobKey); ready || err != nil {
		t.Fatalf("without an inbox: ready=%v err=%v", ready, err)
	}
	if len(jobs.settled) != 0 || client.CallCount() != 0 {
		t.Fatal("a refused preparation settled the job or called the model")
	}
}

// A job stopped before anything of it was done: the model knows of it afterwards, and the person,
// who stopped it, is told nothing. No run is started for it.
func TestAStoppedJobIsRecordedAndNotAnswered(t *testing.T) {
	r, conv, jobs, client, id, ctx := jobRunner(t)
	jobs.noLine = true
	for range 2 {
		if turn, ready, err := r.PreparePendingSteer(ctx, id, jobKey); err != nil || ready || turn != nil {
			t.Fatalf("a stopped job woke an answer: ready=%v err=%v", ready, err)
		}
	}
	if got := written(conv, id); !slices.Equal(got, []string{"assistant:" + jobKey}) || !slices.Equal(jobs.settled, []bool{false}) {
		t.Fatalf("turns %v settled %v, want its record once and nothing told", got, jobs.settled)
	}
	if client.CallCount() != 0 {
		t.Fatal("the model was asked about a stopped job")
	}
}

func TestAStoppedJobStaysOwedWhenItsRecordIsNotStored(t *testing.T) {
	r, conv, jobs, _, id, ctx := jobRunner(t)
	jobs.noLine = true
	conv.failAppN = conv.appendN + 1
	if _, ready, err := r.PreparePendingSteer(ctx, id, jobKey); err == nil || ready || len(jobs.settled) != 0 {
		t.Fatalf("ready=%v err=%v settled=%v, want the failure told and the job still owed", ready, err, jobs.settled)
	}
}

func TestAStoppedJobsRecordWaitsBehindACard(t *testing.T) {
	r, conv, jobs, _, id, ctx := jobRunner(t, agenttest.ToolCallTurn(askUserCall("ask", "quale?", "clarification")))
	if _, err := drain(r.Turn(ctx, id, new("vai"))); err != nil {
		t.Fatal(err)
	}
	before := written(conv, id)
	jobs.noLine = true
	if _, ready, err := r.PreparePendingSteer(ctx, id, jobKey); err != nil || ready {
		t.Fatalf("ready=%v err=%v", ready, err)
	}
	if got := written(conv, id); !slices.Equal(got, before) || len(jobs.settled) != 0 {
		t.Fatalf("turns %v settled %v, want nothing between the question and its answer", got, jobs.settled)
	}
}
