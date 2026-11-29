//go:build db_integration

package runner

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// archiveArgs is a second gated skill_manage delete, for a parked turn with two cards.
const archiveArgs = `{"action":"delete","name":"archived-skill"}`

// continuation is a conversation whose first round parked calls on the real stores, the runner
// wired as chat_boot wires it; the client's later rounds answer the continuation's model calls.
// ran counts the gated skill_manage's executions, and during runs inside each of them.
type continuation struct {
	t      *testing.T
	pool   *pgxpool.Pool
	r      *Runner
	conv   *conversations.Store
	store  *toolapprovals.Store
	client *agenttest.FakeClient
	convID string
	ran    atomic.Int32
	during func()
}

func newContinuation(t *testing.T, pool *pgxpool.Pool, extra []tools.Tool, calls []llm.ToolCall, rounds ...agenttest.FakeTurn) *continuation {
	t.Helper()
	client := agenttest.NewFakeClient(append([]agenttest.FakeTurn{agenttest.ToolCallTurn(calls...)}, rounds...)...)
	r, conv, convID := newParkIntegrationRunnerFor(t, pool, client, extra)
	c := &continuation{t: t, pool: pool, r: r, conv: conv, store: toolapprovals.NewStore(pool), client: client, convID: convID}
	r.toolApprovals = c.store
	c.count(r)
	return c
}

// count makes r's gated skill_manage report its executions to c.
func (c *continuation) count(r *Runner) {
	tool, _ := r.registry.Get("skill_manage")
	tool.(*parkFixtureTool).onRun = func() {
		c.ran.Add(1)
		if c.during != nil {
			c.during()
		}
	}
}

// park runs the first round and returns the pause token of each parked call.
func (c *continuation) park() map[string]string {
	c.t.Helper()
	if _, err := drain(c.r.Turn(ownerCtx(), c.convID, new("tidy up"))); err != nil {
		c.t.Fatalf("park round: %v", err)
	}
	records, err := c.store.Open(ownerCtx(), localIdentityID, c.convID)
	if err != nil || len(records) == 0 {
		c.t.Fatalf("open records = %+v, %v; want the parked calls", records, err)
	}
	tokens := make(map[string]string, len(records))
	for _, rec := range records {
		tokens[rec.ToolCallID] = rec.PauseToken
	}
	return tokens
}

func (c *continuation) answer(r *Runner, token, action string) ResolveDirective {
	c.t.Helper()
	// An accept names a stored option, as every surface does (T12-C4).
	content := "yes"
	if action == askuser.ActionAccept {
		if pending, err := r.pause.GetByToken(ownerCtx(), token); err == nil && approvaltext.IsToolApproval(pending.ResumeContext) {
			content = optionValueAs(c.t, ownerCtx(), r.pause, token, gateway.ScopeOnce)
		}
	}
	directive, err := r.SubmitAnswer(ownerCtx(), token, ResponseInput{Action: action, Content: content})
	if err != nil {
		c.t.Fatalf("%s %s: %v", action, token, err)
	}
	return directive
}

// next runs a continuation turn without a message and returns its events and model requests.
func (c *continuation) next(r *Runner) ([]*agent.Event, []llm.Request) {
	c.t.Helper()
	before := len(c.client.RecordedRequests())
	evs, err := drain(r.Turn(ownerCtx(), c.convID, nil))
	if err != nil {
		c.t.Fatalf("continuation: %v", err)
	}
	return evs, c.client.RecordedRequests()[before:]
}

func (c *continuation) status(token string) string {
	c.t.Helper()
	return readRecord(c.t, c.pool, token).status
}

// assertRequestValid is assertWireValid over a model request that also carries no crash stand-in.
func assertRequestValid(t *testing.T, req llm.Request) {
	t.Helper()
	assertWireValid(t, req.Messages)
	for _, m := range req.Messages {
		if strings.Contains(m.Content, "crash recovery") {
			t.Fatalf("the model read a crash stand-in: %+v", m)
		}
	}
}

func lastToolMessage(req llm.Request, callID string) string {
	for _, m := range slices.Backward(req.Messages) {
		if m.Role == llm.RoleTool && m.ToolCallID == callID {
			return m.Content
		}
	}
	return ""
}

var (
	callA  = agenttest.MakeToolCall("A", "read_notes", `{}`)
	callG  = agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs)
	callG2 = agenttest.MakeToolCall("G2", "skill_manage", archiveArgs)
)

// AM-1: the model reads exactly one tool message per call of the parked turn, the accepted call
// runs once, and a second continuation runs nothing.
func TestAcceptRunsOnceAndTheModelSeesOneResult(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callA, callG},
		agenttest.TextChunks("stop", "done"), agenttest.TextChunks("stop", "still done"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)

	_, reqs := c.next(c.r)
	if len(reqs) != 1 {
		t.Fatalf("model calls = %d, want 1", len(reqs))
	}
	assertRequestValid(t, reqs[0])
	if !strings.Contains(lastToolMessage(reqs[0], "G"), "ran skill_manage") {
		t.Fatalf("G's message = %q, want its result", lastToolMessage(reqs[0], "G"))
	}
	if c.ran.Load() != 1 || c.status(tokens["G"]) != string(toolapprovals.StatusDone) {
		t.Fatalf("ran = %d, record = %s; want once, done", c.ran.Load(), c.status(tokens["G"]))
	}
	c.next(c.r)
	if c.ran.Load() != 1 || len(toolAnswers(t, c.pool, c.convID, "G")) != 1 {
		t.Fatalf("after a second continuation: ran = %d, G's tool turns = %d; want 1 and 1", c.ran.Load(), len(toolAnswers(t, c.pool, c.convID, "G")))
	}
}

func TestOneAcceptedOneDeclined(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2}, agenttest.TextChunks("stop", "done"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	c.answer(c.r, tokens["G2"], askuser.ActionDecline)

	_, reqs := c.next(c.r)
	assertRequestValid(t, reqs[0])
	if c.ran.Load() != 1 || !strings.Contains(lastToolMessage(reqs[0], "G2"), "The operator declined skill_manage") {
		t.Fatalf("ran = %d, G2 = %q; want G alone run and G2 declined", c.ran.Load(), lastToolMessage(reqs[0], "G2"))
	}
}

func TestDeclineRunsNothingAndTheModelSeesIt(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "ok"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionDecline)
	_, reqs := c.next(c.r)
	assertRequestValid(t, reqs[0])
	if c.ran.Load() != 0 || !strings.Contains(lastToolMessage(reqs[0], "G"), "Do not retry this call unless the operator asks again.") {
		t.Fatalf("ran = %d, G = %q; want nothing run and the decline read", c.ran.Load(), lastToolMessage(reqs[0], "G"))
	}
}

func TestExpiryRunsNothing(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "ok"))
	tokens := c.park()
	if n, err := c.r.ExpirePendingApprovals(ownerCtx(), time.Now().Add(time.Hour), 10); err != nil || n != 1 {
		t.Fatalf("ExpirePendingApprovals = %d, %v", n, err)
	}
	_, reqs := c.next(c.r)
	if c.ran.Load() != 0 || c.status(tokens["G"]) != string(toolapprovals.StatusExpired) ||
		!strings.Contains(lastToolMessage(reqs[0], "G"), "expired before the operator decided") {
		t.Fatalf("ran = %d, record = %s, G = %q", c.ran.Load(), c.status(tokens["G"]), lastToolMessage(reqs[0], "G"))
	}
}

// bigPurge is a gated tool whose result is larger than a turn holds inline.
type bigPurge struct{ ran atomic.Int32 }

func (*bigPurge) Spec() tools.Spec {
	spec := parkFixtureSpec("purge_archive", true)
	spec.Destructive = true
	return spec
}

func (b *bigPurge) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	b.ran.Add(1)
	preview := strings.Repeat("purged row\n", 8000)
	return tools.ToolResult{Preview: preview, Bytes: len(preview)}, nil
}

func TestLargeResultSpills(t *testing.T) {
	pool := migratedRunnerPool(t)
	purge := &bigPurge{}
	c := newContinuation(t, pool, []tools.Tool{purge},
		[]llm.ToolCall{agenttest.MakeToolCall("P", "purge_archive", `{"archive":"2025"}`)}, agenttest.TextChunks("stop", "done"))
	tokens := c.park()
	c.answer(c.r, tokens["P"], askuser.ActionAccept)
	c.next(c.r)
	if purge.ran.Load() != 1 {
		t.Fatalf("ran = %d, want once", purge.ran.Load())
	}
	if n := countRows(t, pool, `SELECT count(*) FROM aura.conversation_turns WHERE conversation_id=$1
		AND tool_call_id='P' AND content_sidecar_path IS NOT NULL`, c.convID); n != 1 {
		t.Fatalf("spilled tool turns of P = %d, want 1", n)
	}
}

// AD-L3: the strict ledger holds one start, written by the gateway's reservation with the
// resolving operator, and one end, written by the runner.
func TestStrictLedgerHasOneStartOneEndWithTheResolver(t *testing.T) {
	pool := migratedRunnerPool(t)
	c := newContinuation(t, pool, nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "done"))
	c.answer(c.r, c.park()["G"], askuser.ActionAccept)
	c.next(c.r)
	var starts, ends int
	var operator string
	asOwner(t, pool, localIdentityID, func(tx pgx.Tx) error {
		return tx.QueryRow(ownerCtx(), `SELECT count(*) FILTER (WHERE event_kind='start'), count(*) FILTER (WHERE event_kind='end'),
			coalesce(max(meta->>'operator_id') FILTER (WHERE event_kind='start'), '')
			FROM aura.tool_invocations WHERE conversation_id=$1 AND tool_call_id='G'`, c.convID).Scan(&starts, &ends, &operator)
	})
	if starts != 1 || ends != 1 || operator != localIdentityID {
		t.Fatalf("ledger of G: starts = %d, ends = %d, operator = %q; want 1, 1, the resolver", starts, ends, operator)
	}
}

// A restart between the park and the accept loses nothing: a fresh runner over the same stores
// accepts and runs the call once.
func TestRestartBetweenParkAndAcceptRunsOnce(t *testing.T) {
	pool := migratedRunnerPool(t)
	c := newContinuation(t, pool, nil, []llm.ToolCall{callG})
	tokens := c.park()

	restarted, _, _ := newParkIntegrationRunnerFor(t, pool, agenttest.NewFakeClient(agenttest.TextChunks("stop", "done")), nil)
	restarted.toolApprovals = toolapprovals.NewStore(pool)
	c.count(restarted)
	c.answer(restarted, tokens["G"], askuser.ActionAccept)
	if _, err := drain(restarted.Turn(ownerCtx(), c.convID, nil)); err != nil {
		t.Fatal(err)
	}
	if c.ran.Load() != 1 || c.status(tokens["G"]) != string(toolapprovals.StatusDone) {
		t.Fatalf("ran = %d, record = %s; want once, done", c.ran.Load(), c.status(tokens["G"]))
	}
}

func TestApprovedCallWhoseToolIsGoneEndsWithAReadableError(t *testing.T) {
	pool := migratedRunnerPool(t)
	c := newContinuation(t, pool, nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "done"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	without := tools.NewRegistry()
	without.Register(tools.TextResponse{})
	c.r.registry = without
	_, reqs := c.next(c.r)
	if got := lastToolMessage(reqs[0], "G"); !strings.Contains(got, `unknown tool "skill_manage"`) {
		t.Fatalf("G = %q, want the readable unknown-tool error", got)
	}
	if c.ran.Load() != 0 || c.status(tokens["G"]) != string(toolapprovals.StatusDone) {
		t.Fatalf("ran = %d, record = %s", c.ran.Load(), c.status(tokens["G"]))
	}
}

// deferredPurge is purge_archive as a deferred tool: its schema is not in the manifest until the
// model loads it.
type deferredPurge struct{ bigPurge }

func (*deferredPurge) Spec() tools.Spec {
	spec := (&bigPurge{}).Spec()
	spec.Deferred = true
	return spec
}

// A call parked while its deferred tool was loaded still runs on a continuation whose manifest
// no longer carries the schema: the accept, not the manifest, grounds it.
func TestApprovedDeferredToolStillRuns(t *testing.T) {
	pool := migratedRunnerPool(t)
	c := newContinuation(t, pool, []tools.Tool{&bigPurge{}},
		[]llm.ToolCall{agenttest.MakeToolCall("P", "purge_archive", `{"archive":"2025"}`)})
	tokens := c.park()
	restarted, _, _ := newParkIntegrationRunnerFor(t, pool, agenttest.NewFakeClient(agenttest.TextChunks("stop", "done")), []tools.Tool{&deferredPurge{}})
	restarted.toolApprovals = toolapprovals.NewStore(pool)
	c.answer(restarted, tokens["P"], askuser.ActionAccept)
	if _, err := drain(restarted.Turn(ownerCtx(), c.convID, nil)); err != nil {
		t.Fatal(err)
	}
	tool, _ := restarted.registry.Get("purge_archive")
	if n := tool.(*deferredPurge).ran.Load(); n != 1 {
		t.Fatalf("deferred tool ran %d times, want once", n)
	}
}

// AD-H3 scenario 4: the run is cancelled while the first of two accepted calls executes, as the
// cockpit stop does. No record is left accepted, the second call never runs and says so, and
// nothing runs twice.
func TestRunCancelDuringThePreludeLeavesNoAcceptedRecord(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2}, agenttest.TextChunks("stop", "done"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	c.answer(c.r, tokens["G2"], askuser.ActionAccept)
	runCtx, cancel := context.WithCancel(ownerCtx())
	c.during = cancel
	_, _ = drain(c.r.Turn(runCtx, c.convID, nil))
	c.during = nil
	for id, token := range tokens {
		if got := c.status(token); got == string(toolapprovals.StatusAccepted) {
			t.Fatalf("%s is still accepted after the cancel", id)
		}
	}
	ranAfterCancel := c.ran.Load()
	c.next(c.r)
	if got := c.status(tokens["G"]); got != string(toolapprovals.StatusDone) && got != string(toolapprovals.StatusUnknown) {
		t.Fatalf("G = %s after the next turn, want done or unknown", got)
	}
	if got := c.status(tokens["G2"]); got != string(toolapprovals.StatusNotRun) {
		t.Fatalf("G2 = %s after the next turn, want not_run", got)
	}
	for id := range tokens {
		if n := len(toolAnswers(t, c.pool, c.convID, id)); n != 1 {
			t.Fatalf("%s has %d tool turns, want 1", id, n)
		}
	}
	if ranAfterCancel != 1 || c.ran.Load() != 1 {
		t.Fatalf("ran %d then %d, want the first call once", ranAfterCancel, c.ran.Load())
	}
}

// The second record moves out of accepted behind the runner's back once the prelude read it: its
// Start fails, dispatch stops before anything executes, and the first record, already running, is
// recovered as unknown on the next turn.
func TestFailedCASMidBatchRunsNothing(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2}, agenttest.TextChunks("stop", "done"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	c.answer(c.r, tokens["G2"], askuser.ActionAccept)
	recordID := map[string]string{}
	records, _ := c.store.Open(ownerCtx(), localIdentityID, c.convID)
	for _, rec := range records {
		recordID[rec.ToolCallID] = rec.ID
	}
	c.r.toolApprovals = &beforeStart{ToolApprovalStore: c.store, run: func(id string) {
		if id == recordID["G"] {
			if err := c.store.Transition(ownerCtx(), localIdentityID, recordID["G2"], toolapprovals.StatusAccepted, toolapprovals.StatusCancelled); err != nil {
				t.Errorf("move G2: %v", err)
			}
		}
	}}
	if _, err := drain(c.r.Turn(ownerCtx(), c.convID, nil)); err == nil {
		t.Fatal("the continuation reported no error for the refused Start")
	}
	if c.ran.Load() != 0 {
		t.Fatalf("ran = %d, want nothing", c.ran.Load())
	}
	c.r.toolApprovals = c.store
	c.next(c.r)
	if got := c.status(tokens["G"]); got != string(toolapprovals.StatusUnknown) || c.ran.Load() != 0 {
		t.Fatalf("G = %s, ran = %d on the next turn; want unknown and nothing run", got, c.ran.Load())
	}
}

// T5 ruling: a cancel racing the prelude's Start. Whichever side moves the record first wins; the
// call runs at most once and gets exactly one tool turn.
func TestCancelRacingTheStartRunsTheCallAtMostOnce(t *testing.T) {
	pool := migratedRunnerPool(t)
	t.Run("the cancel wins", func(t *testing.T) {
		c := newContinuation(t, pool, nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "done"))
		tokens := c.park()
		c.answer(c.r, tokens["G"], askuser.ActionAccept)
		c.r.toolApprovals = &beforeStart{ToolApprovalStore: c.store, run: func(string) {
			if err := c.r.cancelParkedTurn(ownerCtx(), localIdentityID, c.convID); err != nil {
				t.Errorf("cancel: %v", err)
			}
		}}
		_, _ = drain(c.r.Turn(ownerCtx(), c.convID, nil))
		if c.ran.Load() != 0 || c.status(tokens["G"]) != string(toolapprovals.StatusCancelled) || len(toolAnswers(t, pool, c.convID, "G")) != 1 {
			t.Fatalf("ran = %d, record = %s, tool turns = %d; want 0, cancelled, 1", c.ran.Load(), c.status(tokens["G"]), len(toolAnswers(t, pool, c.convID, "G")))
		}
	})
	t.Run("the start wins", func(t *testing.T) {
		c := newContinuation(t, pool, nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "done"))
		tokens := c.park()
		c.answer(c.r, tokens["G"], askuser.ActionAccept)
		stale, _ := c.store.Open(ownerCtx(), localIdentityID, c.convID)
		c.during = func() {
			if err := c.r.closeParkedTurn(ownerCtx(), c.convID, stale, toolapprovals.StatusCancelled); err != nil {
				t.Errorf("cancel after the Start: %v", err)
			}
		}
		c.next(c.r)
		if c.ran.Load() != 1 || c.status(tokens["G"]) != string(toolapprovals.StatusDone) || len(toolAnswers(t, pool, c.convID, "G")) != 1 {
			t.Fatalf("ran = %d, record = %s, tool turns = %d; want 1, done, 1", c.ran.Load(), c.status(tokens["G"]), len(toolAnswers(t, pool, c.convID, "G")))
		}
	})
}

// beforeStart runs run(record id) just before a prelude's accepted → running move reaches the store.
type beforeStart struct {
	ToolApprovalStore
	run func(id string)
}

func (s *beforeStart) Transition(ctx context.Context, ownerID, id string, from, to toolapprovals.Status) error {
	if from == toolapprovals.StatusAccepted && to == toolapprovals.StatusRunning {
		s.run(id)
	}
	return s.ToolApprovalStore.Transition(ctx, ownerID, id, from, to)
}

// memoryDigest is a memory provider that always has something to say.
type memoryDigest struct{}

func (memoryDigest) Context(context.Context, string) (string, error) {
	return "the operator keeps skills tidy", nil
}
func (memoryDigest) Search(context.Context, string, string) (string, error) {
	return "", nil
}

// P1: on a continuation without a message the memory block sits before the parked turn, so the
// prelude's result still follows its call.
func TestPreludeReadsTheMemoryBeforeTheParkedTurn(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callA, callG}, agenttest.TextChunks("stop", "done"))
	c.r.memoryContext = memoryDigest{}
	c.answer(c.r, c.park()["G"], askuser.ActionAccept)
	_, reqs := c.next(c.r)
	assertRequestValid(t, reqs[0])
	if !strings.Contains(requestText(reqs[0]), "the operator keeps skills tidy") {
		t.Fatal("the continuation's request carries no memory block")
	}
}

func requestText(req llm.Request) string {
	var b strings.Builder
	for _, m := range req.Messages {
		b.WriteString(m.Content)
	}
	return b.String()
}
