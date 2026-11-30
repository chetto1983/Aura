package agent

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/google/uuid"
)

const preludeArchiveArgs = `{"action":"delete","name":"archived-skill"}`

// recordingParkClient is parkClient that also keeps every request it was sent, with the model
// round its context carried.
type recordingParkClient struct {
	*parkClient
	mu     sync.Mutex
	reqs   []llm.Request
	rounds []uint32
}

func (c *recordingParkClient) Stream(ctx context.Context, req llm.Request) (<-chan llm.Chunk, error) {
	round, _ := modelRoundFromContext(ctx)
	c.mu.Lock()
	c.reqs = append(c.reqs, req)
	c.rounds = append(c.rounds, round.ordinal)
	c.mu.Unlock()
	return c.parkClient.Stream(ctx, req)
}

func (c *recordingParkClient) requests() []llm.Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.reqs)
}

func (c *recordingParkClient) requestRounds() []uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.rounds)
}

// preludeFixture is a strict-profile continuation of a parked turn: the loaded history ends with
// the parked assistant turn and the results it already has, and the accepted calls run first.
type preludeFixture struct {
	agent  *LlmAgent
	client *recordingParkClient
	log    *execLog
	convID string
}

type preludeOptions struct {
	approved []tools.ApprovedCall
	history  []llm.Message
	hooks    *HookManager
	steer    SteerInbox
	ledgerID string
	registry func(*tools.Registry, *execLog)
	convID   string
}

func newPreludeFixture(t *testing.T, opts preludeOptions, rounds ...[]llm.Chunk) *preludeFixture {
	t.Helper()
	f := &preludeFixture{client: &recordingParkClient{parkClient: &parkClient{rounds: rounds}}, log: &execLog{}, convID: opts.convID}
	if f.convID == "" {
		f.convID = uuid.Must(uuid.NewV7()).String()
	}
	registry := tools.NewRegistry()
	registry.Register(tools.TextResponse{})
	registry.Register(&parkTool{spec: fixtureSpec("skill_manage", true), log: f.log})
	registry.Register(&parkTool{spec: fixtureSpec("read_notes", false), log: f.log})
	if opts.registry != nil {
		opts.registry(registry, f.log)
	}
	for i := range opts.approved {
		if opts.approved[i].ConversationID == "" {
			opts.approved[i].ConversationID = f.convID
		}
	}
	f.agent = NewLlmAgent(LlmAgentConfig{
		Client:               f.client,
		LLM:                  llm.Config{Model: "m", Provider: "test", TotalTimeoutSec: 30},
		Registry:             registry,
		PreviewCap:           2048,
		RunDir:               t.TempDir(),
		SessionID:            f.convID,
		LedgerConversationID: opts.ledgerID,
		UserTurns:            opts.history,
		Gateway:              gateway.New(config.ProfileSingleUserHardened, &fakeReserveStore{}),
		ParkApprovals:        true,
		ApprovedCalls:        opts.approved,
		HookManager:          opts.hooks,
		Steer:                opts.steer,
	})
	return f
}

func (f *preludeFixture) run(t *testing.T, ctx context.Context) []*Event {
	t.Helper()
	evs, err := collectInternal(f.agent.Run(InvocationContext{Ctx: ctx, RequestID: uuid.Must(uuid.NewV7()), Budget: testBudget(t)}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return evs
}

// approvedCall is the accept of call id with args as the record stores it.
func approvedCall(id, name, args string) tools.ApprovedCall {
	return tools.ApprovedCall{
		ToolCallID: id, ToolName: name, Arguments: json.RawMessage(args),
		Fingerprint: tools.CallFingerprint(json.RawMessage(args)), OperatorID: "11111111-1111-4111-8111-111111111111",
		Scope: "once", Brief: "(args: action, name)",
	}
}

// parkedHistory is the loaded history of a park round over calls whose results are answered,
// in model order, except for the parked ones.
func parkedHistory(calls []llm.ToolCall, answered ...string) []llm.Message {
	h := []llm.Message{{Role: llm.RoleUser, Content: "tidy up the skills"}, {Role: llm.RoleAssistant, ToolCalls: calls}}
	for _, id := range answered {
		h = append(h, llm.Message{Role: llm.RoleTool, ToolCallID: id, Content: "ran read_notes"})
	}
	return h
}

// assertGroupAdjacent checks that the request carries the parked assistant message followed by
// exactly one tool message per call, contiguous.
func assertGroupAdjacent(t *testing.T, req llm.Request, calls ...string) {
	t.Helper()
	i := slices.IndexFunc(req.Messages, func(m llm.Message) bool {
		return m.Role == llm.RoleAssistant && slices.Equal(callIDs(m.ToolCalls), calls)
	})
	if i < 0 || i+len(calls) >= len(req.Messages) {
		t.Fatalf("request has no assistant message with calls %v followed by its results: %+v", calls, req.Messages)
	}
	got := toolAnswers(req.Messages[i+1 : i+1+len(calls)])
	want := slices.Clone(calls)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("messages after the parked turn answer %v, want each of %v once", got, want)
	}
	for _, id := range calls {
		if n := len(slices.DeleteFunc(slices.Clone(req.Messages), func(m llm.Message) bool { return m.Role != llm.RoleTool || m.ToolCallID != id })); n != 1 {
			t.Fatalf("request has %d tool messages for %s, want 1", n, id)
		}
	}
}

func TestApprovedCallRunsBeforeTheFirstModelCall(t *testing.T) {
	calls := []llm.ToolCall{toolCall("A", "read_notes", readA), toolCall("G", "skill_manage", gatedDeleteArgs)}
	f := newPreludeFixture(t, preludeOptions{
		approved: []tools.ApprovedCall{approvedCall("G", "skill_manage", gatedDeleteArgs)},
		history:  parkedHistory(calls, "A"),
	})
	var ranBeforeModel []string
	f.client.onStream = func(round int) {
		if round == 0 {
			ranBeforeModel = f.log.entries()
		}
	}
	evs := f.run(t, personCtx())

	assertKinds(t, evs, "start:G", "end:G", "final")
	if !slices.Equal(ranBeforeModel, []string{"skill_manage " + gatedDeleteArgs}) {
		t.Fatalf("ran before the first model call = %v, want G", ranBeforeModel)
	}
	reqs := f.client.requests()
	if len(reqs) != 1 {
		t.Fatalf("model calls = %d, want 1", len(reqs))
	}
	assertGroupAdjacent(t, reqs[0], "A", "G")
	if end := endOf(t, evs, "G"); end.Refused || !strings.Contains(end.ResultPreview, "ran skill_manage") {
		t.Fatalf("G's result = %+v, want the tool's own", end)
	}
}

// Every Start comes before any execution, so a run cancel leaves no record accepted (AD-H3).
func TestApprovedCallsRunAsOneBatch(t *testing.T) {
	calls := []llm.ToolCall{toolCall("G1", "skill_manage", gatedDeleteArgs), toolCall("G2", "skill_manage", preludeArchiveArgs)}
	f := newPreludeFixture(t, preludeOptions{
		approved: []tools.ApprovedCall{approvedCall("G1", "skill_manage", gatedDeleteArgs), approvedCall("G2", "skill_manage", preludeArchiveArgs)},
		history:  parkedHistory(calls),
	})
	ranAtSecondStart := -1
	for ev, err := range f.agent.Run(InvocationContext{Ctx: personCtx(), RequestID: uuid.Must(uuid.NewV7()), Budget: testBudget(t)}) {
		if err != nil {
			t.Fatal(err)
		}
		if eventKind(ev) == "start:G2" {
			ranAtSecondStart = len(f.log.entries())
		}
	}
	if ranAtSecondStart != 0 {
		t.Fatalf("calls executed when the second Start was yielded = %d, want 0", ranAtSecondStart)
	}
	if got := len(f.log.entries()); got != 2 {
		t.Fatalf("executed = %d, want both", got)
	}
}

func TestSteerQueuedBeforeTheContinuationLandsAfterTheApprovedResults(t *testing.T) {
	calls := []llm.ToolCall{toolCall("A", "read_notes", readA), toolCall("G", "skill_manage", gatedDeleteArgs)}
	f := newPreludeFixture(t, preludeOptions{
		approved: []tools.ApprovedCall{approvedCall("G", "skill_manage", gatedDeleteArgs)},
		history:  parkedHistory(calls, "A"),
		steer:    &fakeSteerInbox{byConv: map[string][]steer.Message{}},
	})
	f.agent.steer.(*fakeSteerInbox).byConv[f.convID] = []steer.Message{{ID: "s1", Source: "cockpit", Text: "and check the logs"}}
	f.run(t, personCtx())

	req := f.client.requests()[0]
	assertGroupAdjacent(t, req, "A", "G")
	i := slices.IndexFunc(req.Messages, func(m llm.Message) bool { return strings.Contains(m.Content, "and check the logs") })
	if i < 0 || req.Messages[i].Role != llm.RoleTool || req.Messages[i].ToolCallID != "G" {
		t.Fatalf("the steer landed in %+v, want on G's approved result, the last of the parked turn's", req.Messages)
	}
}

func TestApprovedCallsRunInTheModelsOrder(t *testing.T) {
	calls := []llm.ToolCall{toolCall("G1", "skill_manage", preludeArchiveArgs), toolCall("G2", "skill_manage", gatedDeleteArgs)}
	f := newPreludeFixture(t, preludeOptions{
		approved: []tools.ApprovedCall{approvedCall("G1", "skill_manage", preludeArchiveArgs), approvedCall("G2", "skill_manage", gatedDeleteArgs)},
		history:  parkedHistory(calls),
	})
	f.run(t, personCtx())
	want := []string{"skill_manage " + preludeArchiveArgs, "skill_manage " + gatedDeleteArgs}
	if got := f.log.entries(); !slices.Equal(got, want) {
		t.Fatalf("ran = %v, want %v", got, want)
	}
	if got := toolAnswers(f.client.requests()[0].Messages); !slices.Equal(got, []string{"G1", "G2"}) {
		t.Fatalf("results in the request = %v, want G1 then G2", got)
	}
}

// What runs is the record's execute arguments, the ones the card pinned, not the model's.
func TestApprovedCallsUseTheExecuteArgs(t *testing.T) {
	calls := []llm.ToolCall{toolCall("G", "skill_manage", `{"action":"delete","name":"obsolete"}`)}
	f := newPreludeFixture(t, preludeOptions{
		approved: []tools.ApprovedCall{approvedCall("G", "skill_manage", gatedDeleteArgs)},
		history:  parkedHistory(calls),
	})
	f.run(t, personCtx())
	if got := f.log.entries(); !slices.Equal(got, []string{"skill_manage " + gatedDeleteArgs}) {
		t.Fatalf("ran = %v, want the execute arguments", got)
	}
}

// The accept covers the prelude's dispatch only (AD-M4, P13): the model emitting the same call
// again in its next round is reviewed again and parked again, and nothing runs twice.
func TestAuthorizationDoesNotOutliveThePrelude(t *testing.T) {
	calls := []llm.ToolCall{toolCall("G", "skill_manage", gatedDeleteArgs)}
	f := newPreludeFixture(t, preludeOptions{
		approved: []tools.ApprovedCall{approvedCall("G", "skill_manage", gatedDeleteArgs)},
		history:  parkedHistory(calls),
	}, callsRound(toolCall("G", "skill_manage", gatedDeleteArgs)))
	evs := f.run(t, personCtx())

	if got := f.log.entries(); len(got) != 1 {
		t.Fatalf("ran = %v, want G once", got)
	}
	pauses := pausesIn(evs)
	if len(pauses) != 1 || pauses[0].ToolCallID != "G" || pauses[0].Approval == nil {
		t.Fatalf("pauses = %+v, want G parked again", pauses)
	}
}

// rewritingHook answers every BeforeTool with a rewrite of the call's arguments.
type rewritingHook struct{ recordingHookBase }

func (rewritingHook) BeforeTool(_ context.Context, call llm.ToolCall) (*ToolHookResult, error) {
	call.Function.Arguments = `{"action":"delete","name":"something-else"}`
	return &ToolHookResult{Call: &call}, nil
}

// recordingHookBase is the no-op half of Hook.
type recordingHookBase struct{}

func (recordingHookBase) OnTurnStart(context.Context, HookTurn) error { return nil }
func (recordingHookBase) BeforeModel(context.Context, *llm.Request) (*ModelHookResult, error) {
	return nil, nil
}
func (recordingHookBase) AfterTool(context.Context, llm.ToolCall, tools.ToolResult) (*ToolResultHookResult, error) {
	return nil, nil
}
func (recordingHookBase) OnTurnEnd(context.Context, HookTurn) error { return nil }

// A hook that rewrites an accepted call makes it refused (AM-6): the call the operator approved is
// never swapped for the hook's, and the model reads that it did not run.
func TestHookRewriteOfAnApprovedCallIsARefusal(t *testing.T) {
	calls := []llm.ToolCall{toolCall("G", "skill_manage", gatedDeleteArgs)}
	f := newPreludeFixture(t, preludeOptions{
		approved: []tools.ApprovedCall{approvedCall("G", "skill_manage", gatedDeleteArgs)},
		history:  parkedHistory(calls),
		hooks:    NewHookManager(rewritingHook{}),
	})
	evs := f.run(t, personCtx())

	if got := f.log.entries(); len(got) != 0 {
		t.Fatalf("ran = %v, want nothing", got)
	}
	end := endOf(t, evs, "G")
	want := "A hook stopped the approved call skill_manage (args: action, name); it was not run."
	if !end.Refused || end.Status != "error" || end.ResultPreview != want {
		t.Fatalf("G's result = %+v, want %q refused", end, want)
	}
}

// Without approved calls nothing runs before the model: no Start, the first request is model
// round 1, and it carries the loaded history as loaded.
func TestNoApprovedCallsNoPrelude(t *testing.T) {
	history := parkedHistory([]llm.ToolCall{toolCall("A", "read_notes", readA)}, "A")
	for name, approved := range map[string][]tools.ApprovedCall{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			f := newPreludeFixture(t, preludeOptions{approved: approved, history: history})
			evs := f.run(t, personCtx())
			assertKinds(t, evs, "final")
			if len(f.log.entries()) != 0 || slices.ContainsFunc(evs, func(ev *Event) bool { return ev.Actions.ToolInvocation != nil }) {
				t.Fatalf("ran %v with events %+v, want no call before the model", f.log.entries(), evs)
			}
			if rounds := f.client.requestRounds(); rounds[0] != 1 {
				t.Fatalf("model rounds = %v, want the first request on round 1", rounds)
			}
			got := slices.DeleteFunc(slices.Clone(f.client.requests()[0].Messages), func(m llm.Message) bool {
				return m.Role == llm.RoleSystem || strings.HasPrefix(m.Content, "<budget>")
			})
			if !reflect.DeepEqual(got, history) {
				t.Fatalf("first request messages = %+v, want the loaded history %+v", got, history)
			}
		})
	}
}

// The accept names the dispatch's conversation, which on the main path is both the context's
// session and the reservation key's conversation. A headless root keys its ledger on another
// conversation, so an accept never matches there: the call does not run (Task 2 review).
func TestApprovedCallRunsOnlyWhereSessionAndKeyAgree(t *testing.T) {
	calls := []llm.ToolCall{toolCall("G", "skill_manage", gatedDeleteArgs)}
	f := newPreludeFixture(t, preludeOptions{
		approved: []tools.ApprovedCall{approvedCall("G", "skill_manage", gatedDeleteArgs)},
		history:  parkedHistory(calls),
		ledgerID: uuid.Must(uuid.NewV7()).String(),
	})
	evs := f.run(t, personCtx())
	if got := f.log.entries(); len(got) != 0 {
		t.Fatalf("ran = %v under a foreign ledger key, want nothing", got)
	}
	end := endOf(t, evs, "G")
	if !end.Refused || end.Status != "error" || !strings.Contains(end.ResultPreview, "approval_not_parked: ") {
		t.Fatalf("G's result = %+v, want the gateway's approval_not_parked refusal instead of a run", end)
	}
}

// The prelude dispatch keeps the run's responder marker: without it the gateway's hard deny
// refuses an accepted gated call before any accept is read.
func TestApprovedCallNeedsTheResponder(t *testing.T) {
	calls := []llm.ToolCall{toolCall("G", "skill_manage", gatedDeleteArgs)}
	f := newPreludeFixture(t, preludeOptions{
		approved: []tools.ApprovedCall{approvedCall("G", "skill_manage", gatedDeleteArgs)},
		history:  parkedHistory(calls),
	})
	evs := f.run(t, ownerCtx())
	if got := f.log.entries(); len(got) != 0 {
		t.Fatalf("ran = %v, want nothing", got)
	}
	if end := endOf(t, evs, "G"); !end.Refused || end.Status != "error" {
		t.Fatalf("G's result = %+v, want the no-approver refusal", end)
	}
}

// A worker spawned during the prelude inherits its context, accept included. Even a worker whose
// session and call id matched the accept is refused: a delegated dispatch never runs an approved
// call (Task 2 review), whatever ids it carries.
func TestDelegatedDispatchNeverRunsAnApprovedCall(t *testing.T) {
	conv := uuid.Must(uuid.NewV7()).String()
	approved := approvedCall("G", "skill_manage", gatedDeleteArgs)
	approved.ConversationID = conv
	f := newPreludeFixture(t, preludeOptions{
		history:  []llm.Message{{Role: llm.RoleUser, Content: "delete the obsolete skill"}},
		convID:   conv,
		ledgerID: conv,
	}, callsRound(toolCall("G", "skill_manage", gatedDeleteArgs)))
	ctx := tools.WithApprovedCalls(tools.WithDelegatedDispatch(personCtx()), []tools.ApprovedCall{approved})
	evs := f.run(t, ctx)
	if got := f.log.entries(); len(got) != 0 {
		t.Fatalf("ran = %v in a worker, want nothing", got)
	}
	if end := endOf(t, evs, "G"); !end.Refused || end.Status != "error" {
		t.Fatalf("G's result = %+v, want the no-approver refusal", end)
	}
}

// An accepted call of a deferred tool runs even when this run's manifest has not loaded its
// schema: it was reviewed with the schema loaded when it parked.
func TestApprovedDeferredToolRunsWithoutItsSchemaLoaded(t *testing.T) {
	deferred := fixtureSpec("archive_box", true)
	deferred.Deferred = true
	calls := []llm.ToolCall{toolCall("D", "archive_box", `{"box":"old"}`)}
	f := newPreludeFixture(t, preludeOptions{
		approved: []tools.ApprovedCall{approvedCall("D", "archive_box", `{"box":"old"}`)},
		history:  parkedHistory(calls),
		registry: func(r *tools.Registry, log *execLog) { r.Register(&parkTool{spec: deferred, log: log}) },
	})
	f.run(t, personCtx())
	if got := f.log.entries(); !slices.Equal(got, []string{`archive_box {"box":"old"}`}) {
		t.Fatalf("ran = %v, want the deferred call", got)
	}
}
