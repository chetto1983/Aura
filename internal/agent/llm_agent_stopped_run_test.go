package agent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/canonicaljson"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
)

// stoppingTool counts its runs and, given a cancel, stops the run while it executes.
type stoppingTool struct {
	name string
	stop context.CancelFunc
	ran  int
}

func (s *stoppingTool) Spec() tools.Spec {
	return tools.Spec{Name: s.name, Summary: s.name, Parameters: json.RawMessage(`{"type":"object"}`), Mutating: true}
}

func (s *stoppingTool) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	s.ran++
	if s.stop != nil {
		s.stop()
	}
	return tools.ToolResult{Preview: "ran " + s.name, Bytes: len("ran " + s.name)}, nil
}

// assertStopped checks a result that never ran because its run ended: held (never ran), with the
// run-stopped text the model reads, and neither an error nor a refusal.
func assertStopped(t *testing.T, a *LlmAgent, run toolRunResult) {
	t.Helper()
	end := a.toolResultEvent(InvocationContext{}, [8]byte{}, run).Actions.ToolInvocation
	if !end.Held || end.Refused || end.Status == "error" || end.ResultPreview != tools.ErrRunStopped.Error() {
		t.Fatalf("result = %+v, want a held %q", end, tools.ErrRunStopped)
	}
}

// A Stop ends the batch: the call running when it lands keeps its result, and every call after
// it is answered as not run without being dispatched (measured 2026-11-29: a sibling search was
// dispatched after a Stop and denied as if it needed approval).
func TestAStoppedRunDispatchesNoFurtherCall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first, second := &stoppingTool{name: "first", stop: cancel}, &stoppingTool{name: "second"}
	reg := tools.NewRegistry()
	reg.Register(first)
	reg.Register(second)
	a := &LlmAgent{registry: reg}

	runs := a.executeBatch(ctx, testBudget(t), []llm.ToolCall{toolCall("c1", "first", `{}`), toolCall("c2", "second", `{}`)}, time.Now())

	if first.ran != 1 || second.ran != 0 {
		t.Fatalf("ran = %d, %d; want the first call only", first.ran, second.ran)
	}
	if runs[0].Preview == "" || runs[0].Held {
		t.Fatalf("first = %+v, want its own result", runs[0])
	}
	assertStopped(t, a, runs[1])
}

// A cancel that lands between the batch's own check and the gateway's is answered the same way,
// not as a tool error.
func TestAGatewayOnAStoppedRunAnswersTheCallAsNotRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tool := &stoppingTool{name: "skill_manage"}
	reg := tools.NewRegistry()
	reg.Register(tool)
	a := &LlmAgent{registry: reg, gateway: gateway.New(config.ProfileSingleUserHardened, &fakeReserveStore{}), ledgerConvID: "conv-stopped"}

	run := a.runTool(ctx, testBudget(t), toolCall("c1", "skill_manage", gatedDeleteArgs), time.Now())

	if tool.ran != 0 || run.Err != "" {
		t.Fatalf("ran = %d, err = %q; want nothing run and no tool error", tool.ran, run.Err)
	}
	assertStopped(t, a, run)
}

// hangingPolicies answers a policy lookup only once its ctx is done, as a store that hangs does.
type hangingPolicies struct{}

func (hangingPolicies) Get(ctx context.Context, _, _, _ string) (gateway.Policy, bool, error) {
	<-ctx.Done()
	return "", false, ctx.Err()
}

// The call's own node timeout ending a policy lookup is no Stop: the run goes on, so the model
// reads a timeout, the call ends as an error, and the error path logs it (FW1 surfaces m1).
func TestANodeTimeoutDuringTheGatewayIsNotAStop(t *testing.T) {
	t.Setenv("AURA_LOOP_NODE_TIMEOUT_SEC", "1")
	tool := &stoppingTool{name: "skill_manage"}
	reg := tools.NewRegistry()
	reg.Register(tool)
	gw := gateway.New(config.ProfileSingleUserHardened, &fakeReserveStore{})
	gw.SetPolicyStore(hangingPolicies{})
	a := &LlmAgent{registry: reg, gateway: gw, ledgerConvID: "conv-node-timeout"}

	run := a.runTool(personCtx(), testBudget(t), toolCall("c1", "skill_manage", gatedDeleteArgs), time.Now())

	if tool.ran != 0 {
		t.Fatalf("ran = %d, want nothing run", tool.ran)
	}
	end := a.toolResultEvent(InvocationContext{}, [8]byte{}, run).Actions.ToolInvocation
	if end.Held || end.Status != "error" || end.Error != errNodeTimeoutBeforeDecision.Error() ||
		end.ResultPreview != "error: "+errNodeTimeoutBeforeDecision.Error() {
		t.Fatalf("result = %+v, want the node-timeout error, not a stop", end)
	}
}

// The dedup gate answers a whole batch when it trips. On a stopped run the terminal was already
// answered as not run, so the trip answers only the other calls: one answer per call id.
func TestAStoppedTerminalBatchThatTripsDedupAnswersTheTerminalOnce(t *testing.T) {
	f := newParkFixture(t, true)
	budget := testBudget(t)
	canon := canonicaljson.CanonicalArgs(readA)
	for range 3 {
		budget.BeforeToolCall("read_notes", canon)
		budget.AfterToolResult("read_notes", canon, []byte("same notes"))
	}
	ctx, cancel := context.WithCancel(personCtx())
	cancel()
	calls := []llm.ToolCall{toolCall("A", "read_notes", readA), toolCall("T", "text_response", `{"text":"done"}`)}

	if _, err := f.agent.dispatchCalls(InvocationContext{Ctx: ctx, Budget: budget}, [8]byte{}, "req", calls, &turnUsage{},
		func(*Event, error) bool { return true }, false); err != nil {
		t.Fatalf("dispatch: %v", err)
	}

	answers := map[string][]string{}
	for _, m := range f.agent.HistoryForTest() {
		if m.Role == llm.RoleTool {
			answers[m.ToolCallID] = append(answers[m.ToolCallID], m.Content)
		}
	}
	if !slices.Equal(answers["A"], []string{dedupSuppressed}) {
		t.Fatalf("A's answers = %q, want the dedup trip's one", answers["A"])
	}
	if !slices.Equal(answers["T"], []string{tools.ErrRunStopped.Error()}) {
		t.Fatalf("T's answers = %q, want one %q", answers["T"], tools.ErrRunStopped)
	}
}

// A stopped run parks no card: a gated call on it is answered as not run, not held for a person
// who already ended the turn.
func TestAStoppedRunParksNothing(t *testing.T) {
	f := newParkFixture(t, true)
	ctx, cancel := context.WithCancel(personCtx())
	cancel()

	pauses, askUser := f.agent.pauseCalls(ctx, []llm.ToolCall{toolCall("G", "skill_manage", gatedDeleteArgs)})

	if len(pauses) != 0 || askUser {
		t.Fatalf("pauses = %+v, ask_user = %v; want none on a stopped run", pauses, askUser)
	}
}

// A Stop that lands while the park step reviews a call parks no card and refuses nothing: the
// call is answered as not run, whether the review got through or failed for the Stop.
func TestAStopDuringTheReviewParksNothing(t *testing.T) {
	for name, reviewErr := range map[string]error{"the review succeeds": nil, "the review fails": context.Canceled} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(personCtx())
			defer cancel()
			f := newParkFixture(t, true, callsRound(toolCall("G", "skill_manage", gatedDeleteArgs)))
			f.gated.onDescribe, f.gated.describeErr = cancel, reviewErr

			evs := f.run(t, ctx)

			if len(f.gated.described) != 1 {
				t.Fatalf("described = %v, want the Stop to land in the review", f.gated.described)
			}
			if pauses := pausesIn(evs); len(pauses) != 0 || hasParkedTurn(evs) {
				t.Fatalf("parked on a stopped run: %+v", pauses)
			}
			history := f.agent.HistoryForTest()
			answer := slices.IndexFunc(history, func(m llm.Message) bool { return m.ToolCallID == "G" })
			if answer < 0 || history[answer].Content != tools.ErrRunStopped.Error() {
				t.Fatalf("history = %+v, want G answered %q", history, tools.ErrRunStopped)
			}
			if got := f.log.entries(); len(got) != 0 {
				t.Fatalf("the gated call ran: %v", got)
			}
		})
	}
}

// A Stop in a batch that carries the terminal answers every call, the terminal included, as not
// run, once each: the person ended the turn, so the model is not told to replan (FW2-A m4). The
// terminal never runs and, as on any batch, shows no tool result of its own. The draft drops the
// terminal from the park step, so the gateway reviews G and the Stop lands there (the FW2-A probe).
func TestAStopInABatchWithTheTerminalAnswersEveryCallAsNotRun(t *testing.T) {
	ctx, cancel := context.WithCancel(personCtx())
	defer cancel()
	f := newParkFixture(t, true, callsRound(
		toolCall("S", "calendar__send_email", `{"to":["anna@example.com"],"subject":"Fattura","body":"In allegato."}`),
		toolCall("G", "skill_manage", gatedDeleteArgs),
		toolCall("T", "text_response", `{"text":"the terminal ran"}`),
	))
	f.gated.onDescribe = cancel

	evs := f.run(t, ctx)

	if pauses := pausesIn(evs); len(pauses) != 0 || hasParkedTurn(evs) {
		t.Fatalf("parked on a stopped run: %+v", pauses)
	}
	if len(f.gated.described) != 1 {
		t.Fatalf("described = %v, want the Stop to land in G's review", f.gated.described)
	}
	history := f.agent.HistoryForTest()
	for _, id := range []string{"S", "G", "T"} {
		var answers []string
		for _, m := range history {
			if m.Role == llm.RoleTool && m.ToolCallID == id {
				answers = append(answers, m.Content)
			}
		}
		if !slices.Equal(answers, []string{tools.ErrRunStopped.Error()}) {
			t.Fatalf("%s's answers = %q, want one %q", id, answers, tools.ErrRunStopped)
		}
	}
	for _, id := range []string{"S", "G"} {
		if end := endOf(t, evs, id); !end.Held || end.Refused || end.ResultPreview != tools.ErrRunStopped.Error() {
			t.Fatalf("%s's result = %+v, want a held %q", id, end, tools.ErrRunStopped)
		}
	}
	for _, ev := range evs {
		if ti := ev.Actions.ToolInvocation; ti != nil && ti.ToolCallID == "T" {
			t.Fatalf("the terminal surfaced as a tool: %+v", ti)
		}
		if ev.LLMResponse != nil && strings.Contains(ev.LLMResponse.Content, "the terminal ran") {
			t.Fatalf("the terminal ran: %+v", ev.LLMResponse)
		}
	}
	if got := f.log.entries(); len(got) != 0 || f.send.calls != 0 {
		t.Fatalf("a call ran: %v, send %d", got, f.send.calls)
	}
}
