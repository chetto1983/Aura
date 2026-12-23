package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/toolinvocations"
	"github.com/google/uuid"
)

// fakeReserveStore satisfies the gateway's (unexported) reservationStore seam so the
// agent tier can drive a real gateway.Decide without the live PG ledger: Reserve
// acquires by default (rows==1 → Allow → Execute), and Insert/GetEnd are inert.
type fakeReserveStore struct {
	reserveErr error
}

func (f *fakeReserveStore) Insert(context.Context, toolinvocations.Event) error { return nil }

func (f *fakeReserveStore) Reserve(_ context.Context, _ toolinvocations.Event) (bool, *toolinvocations.Event, error) {
	if f.reserveErr != nil {
		return false, nil, f.reserveErr
	}
	return true, nil, nil
}

func (f *fakeReserveStore) GetEnd(context.Context, string, string, string) (*toolinvocations.Event, error) {
	return nil, nil
}

// spyMutatingTool is a mutating tool that counts Execute calls so a test can assert the
// side effect is WITHHELD until approval. Driven as skill/delete — Destructive, the one
// tier that stops the turn (internal/gateway.gated). A Risky or Normal call would be
// allowed outright and these tests would assert nothing.
type spyMutatingTool struct {
	name  string
	count int
}

func (s *spyMutatingTool) Spec() tools.Spec {
	return tools.Spec{
		Name: s.name, Mutating: true,
		OperationScope: tools.OperationScopeAgent, OperationNormalizer: tools.OperationNormalizerCanonical,
		ReplayPolicy: tools.ReplayToolResult,
	}
}

func (s *spyMutatingTool) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	s.count++
	return tools.ToolResult{Preview: "executed"}, nil
}

// P14: a gated call the park round did not hold (here, parking is off) is refused at its
// dispatch with a result the model reads. It does not pause the turn, and the tool never runs.
func TestGatedCallThatWasNotParkedReadsTheRefusal(t *testing.T) {
	f := newParkFixture(t, false, callsRound(toolCall("G", "skill_manage", gatedDeleteArgs)))
	evs := f.run(t, personCtx())

	if pauses := pausesIn(evs); len(pauses) != 0 || hasParkedTurn(evs) {
		t.Fatalf("an unparked call paused the turn: %+v", pauses)
	}
	answer, ok := answerOf(f.agent.HistoryForTest(), "G")
	if !ok || !strings.Contains(answer, "approval_not_parked: ") {
		t.Fatalf("answer = %q (found %v), want the approval_not_parked refusal", answer, ok)
	}
	if got := f.log.entries(); len(got) != 0 {
		t.Fatalf("the unparked call ran: %v", got)
	}
}

// TestExecToolGatewayNoApprovalRequiredPaths proves the arms that ask nobody: a dev-profile
// gateway and a read-only tool both dispatch normally (Execute runs); a hardened+mutating
// call with NO responder DENIES (fail-closed, Execute 0) — the model cannot manufacture a
// responder.
func TestExecToolGatewayNoApprovalRequiredPaths(t *testing.T) {
	args := json.RawMessage(`{"action":"delete","name":"x"}`)

	t.Run("dev profile executes", func(t *testing.T) {
		a := &LlmAgent{gateway: gateway.New(config.ProfileDev, &fakeReserveStore{}), ledgerConvID: "c"}
		spy := &spyMutatingTool{name: "skill_manage"}
		res, err := a.execTool(gateway.WithResponder(context.Background()), spy, true, args)
		if err != nil || spy.count != 1 {
			t.Fatalf("dev profile: (count=%d, err=%v), want executed once", spy.count, err)
		}
		if res.Preview != "executed" {
			t.Fatalf("dev profile preview = %q, want the tool's own output", res.Preview)
		}
	})

	t.Run("read-only executes", func(t *testing.T) {
		a := &LlmAgent{gateway: gateway.New(config.ProfileSingleUserHardened, &fakeReserveStore{}), ledgerConvID: "c"}
		spy := &spyReadOnlyTool{name: "read_file"}
		_, err := a.execTool(gateway.WithResponder(context.Background()), spy, false, json.RawMessage(`{}`))
		if err != nil || spy.count != 1 {
			t.Fatalf("read-only: (count=%d, err=%v), want executed once", spy.count, err)
		}
	})

	t.Run("no responder denies fail-closed", func(t *testing.T) {
		a := &LlmAgent{gateway: gateway.New(config.ProfileSingleUserHardened, &fakeReserveStore{}), ledgerConvID: "c"}
		spy := &spyMutatingTool{name: "skill_manage"}
		_, err := a.execTool(context.Background(), spy, true, args) // no WithResponder
		if _, ok := errors.AsType[*gateway.ErrDenied](err); !ok {
			t.Fatalf("err = %v, want *gateway.ErrDenied (fail-closed deny)", err)
		}
		if spy.count != 0 {
			t.Fatalf("Execute count = %d, want 0 (fail-closed deny)", spy.count)
		}
	})
}

// spyReadOnlyTool is a non-mutating tool (classify → Safe, not GateRecommended).
type spyReadOnlyTool struct {
	name  string
	count int
}

func (s *spyReadOnlyTool) Spec() tools.Spec { return tools.Spec{Name: s.name, Mutating: false} }

func (s *spyReadOnlyTool) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	s.count++
	return tools.ToolResult{Preview: "read"}, nil
}

type replayingOperationRegistry struct {
	begins      []idempotency.BeginRequest
	completed   *idempotency.ReplayResult
	completeErr error
	marked      int
	rejected    *idempotency.ReplayResult
}

func (r *replayingOperationRegistry) Begin(_ context.Context, request idempotency.BeginRequest) (idempotency.BeginDecision, error) {
	r.begins = append(r.begins, request)
	if r.completed != nil {
		return idempotency.BeginDecision{Decision: idempotency.DecisionReplay, Replay: r.completed}, nil
	}
	if r.rejected != nil {
		return idempotency.BeginDecision{
			Decision: idempotency.DecisionRejected, Replay: r.rejected,
		}, nil
	}
	return idempotency.BeginDecision{
		Decision: idempotency.DecisionAcquired, ClaimToken: 1,
	}, nil
}

func (r *replayingOperationRegistry) Complete(_ context.Context, request idempotency.CompleteRequest) error {
	if r.completeErr != nil {
		return r.completeErr
	}
	result := request.Result
	r.completed = &result
	return nil
}

func (r *replayingOperationRegistry) MarkIndeterminate(
	context.Context,
	idempotency.OperationKey,
	[32]byte,
	idempotency.ClaimToken,
) error {
	r.marked++
	return nil
}

func (r *replayingOperationRegistry) MarkRejected(
	_ context.Context,
	request idempotency.RejectRequest,
) error {
	result := request.Result
	r.rejected = &result
	return nil
}

type rejectingMutatingTool struct {
	count int
}

func (t *rejectingMutatingTool) Spec() tools.Spec {
	return tools.Spec{
		Name: "skill_manage", Mutating: true,
		OperationScope:      tools.OperationScopeAgent,
		OperationNormalizer: tools.OperationNormalizerCanonical,
		ReplayPolicy:        tools.ReplayToolResult,
	}
}

func (t *rejectingMutatingTool) Execute(
	context.Context,
	json.RawMessage,
) (tools.ToolResult, error) {
	t.count++
	return tools.ToolResult{}, &mcp.ToolCallError{
		Server: "memory", Tool: "memory_add_fact",
		Outcome: mcp.ToolOutcomeRejected, Code: "invalid_argument",
		Message: "subject is required", Effect: mcp.ToolEffectNone,
	}
}

func TestExecToolReplaysDeterministicDomainRejectionAsError(t *testing.T) {
	t.Parallel()

	registry := &replayingOperationRegistry{}
	gw := gateway.New(config.ProfileSingleUserHardened, &fakeReserveStore{})
	gw.SetOperationRegistry(registry)
	a := &LlmAgent{
		gateway:      gw,
		ledgerConvID: "11111111-1111-1111-1111-111111111111",
	}
	tool := &rejectingMutatingTool{}
	args := json.RawMessage(`{"action":"restore","name":"calc"}`)
	fingerprint, err := tools.OperationFingerprint(tool.Spec(), args)
	if err != nil {
		t.Fatal(err)
	}
	op := idempotency.Operation{
		Key: idempotency.OperationKey{
			IdentityID: identityctx.LocalOperatorIdentity,
			Scope:      idempotency.ScopeAgentTool, Key: "rejected-operation",
		},
		Fingerprint: fingerprint,
	}
	ctx, err := idempotency.WithOperation(
		identityctx.WithIdentityID(context.Background(), identityctx.LocalOperatorIdentity),
		op,
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx = tools.WithRequestID(ctx, "22222222-2222-2222-2222-222222222222")
	ctx = tools.WithToolCallContext(ctx, "session-1", "call-1", t.TempDir(), 4096)

	var toolCallErr *mcp.ToolCallError
	if _, err := a.execTool(ctx, tool, true, args); !errors.As(err, &toolCallErr) {
		t.Fatalf("first error = %v, want typed MCP ToolCallError", err)
	}
	if registry.rejected == nil || registry.completed != nil || registry.marked != 0 {
		t.Fatalf("terminal state rejected=%t completed=%t indeterminate=%d",
			registry.rejected != nil, registry.completed != nil, registry.marked)
	}

	var replayErr *gateway.ErrOperationRejected
	if _, err := a.execTool(ctx, tool, true, args); !errors.As(err, &replayErr) {
		t.Fatalf("replay error = %v, want terminal rejection", err)
	}
	if tool.count != 1 {
		t.Fatalf("tool effects = %d, want one rejected attempt and no replay", tool.count)
	}
}

func TestExecToolRetryReusesOperationWhileAuditIDsChange(t *testing.T) {
	t.Parallel()

	registry := &replayingOperationRegistry{}
	gw := gateway.New(config.ProfileSingleUserHardened, &fakeReserveStore{})
	gw.SetOperationRegistry(registry)
	a := &LlmAgent{gateway: gw, ledgerConvID: "11111111-1111-1111-1111-111111111111"}
	spy := &spyMutatingTool{name: "skill_manage"}
	args := json.RawMessage(`{"action":"restore","name":"calc"}`)
	fingerprint, err := tools.OperationFingerprint(spy.Spec(), args)
	if err != nil {
		t.Fatal(err)
	}
	op := idempotency.Operation{
		Key: idempotency.OperationKey{
			IdentityID: identityctx.LocalOperatorIdentity,
			Scope:      idempotency.ScopeAgentTool,
			Key:        "stable-public-operation",
		},
		Fingerprint: fingerprint,
	}
	base, err := idempotency.WithOperation(identityctx.WithIdentityID(context.Background(), identityctx.LocalOperatorIdentity), op)
	if err != nil {
		t.Fatal(err)
	}
	firstCtx := tools.WithRequestID(base, "22222222-2222-2222-2222-222222222222")
	firstCtx = tools.WithToolCallContext(firstCtx, "session-1", "call-1", t.TempDir(), 4096)
	first, err := a.execTool(firstCtx, spy, true, args)
	if err != nil {
		t.Fatalf("first exec: %v", err)
	}
	if first.Preview != "executed" || spy.count != 1 {
		t.Fatalf("first result=%+v count=%d", first, spy.count)
	}

	secondCtx := tools.WithRequestID(base, "33333333-3333-3333-3333-333333333333")
	secondCtx = tools.WithToolCallContext(secondCtx, "session-1", "call-2", t.TempDir(), 4096)
	second, err := a.execTool(secondCtx, spy, true, args)
	if err != nil {
		t.Fatalf("replay exec: %v", err)
	}
	// The recorded "executed" content survives the replay verbatim; a replay marker
	// (D-10/HARN-03) is appended after it so the model can tell this apart from a
	// fresh execution — asserted here as "not equal to the fresh preview" rather than
	// pinning the marker's exact bytes, which is gateway package-internal and covered
	// by its own tests.
	if !strings.HasPrefix(second.Preview, "executed") || second.Preview == "executed" || spy.count != 1 {
		t.Fatalf("replay result=%+v count=%d, want recorded result (marked as replayed) and one effect", second, spy.count)
	}
	if len(registry.begins) != 2 {
		t.Fatalf("Begin calls = %d, want 2", len(registry.begins))
	}
	if registry.begins[0].Operation != registry.begins[1].Operation || registry.begins[0].Fingerprint != registry.begins[1].Fingerprint {
		t.Fatal("retry changed public operation identity")
	}
	if registry.begins[0].Audit == nil || registry.begins[1].Audit == nil || registry.begins[0].Audit.RequestID == registry.begins[1].Audit.RequestID || registry.begins[0].Audit.ToolCallID == registry.begins[1].Audit.ToolCallID {
		t.Fatalf("audit IDs did not remain per-attempt: first=%+v second=%+v", registry.begins[0].Audit, registry.begins[1].Audit)
	}
	if registry.completed == nil || registry.completed.ExpiresAt.Before(time.Now()) {
		t.Fatal("first effect did not persist a bounded replay")
	}
}

func TestExecToolDerivesStableChildFromHTTPMutation(t *testing.T) {
	t.Parallel()

	registry := &replayingOperationRegistry{}
	gw := gateway.New(config.ProfileSingleUserHardened, &fakeReserveStore{})
	gw.SetOperationRegistry(registry)
	a := &LlmAgent{gateway: gw, ledgerConvID: "11111111-1111-1111-1111-111111111111"}
	spy := &spyMutatingTool{name: "skill_manage"}
	args := json.RawMessage(`{"action":"restore","name":"calc"}`)
	parentFingerprint, err := idempotency.FingerprintTyped(struct {
		Route string `json:"route"`
	}{Route: "agent_run"})
	if err != nil {
		t.Fatal(err)
	}
	parent := idempotency.Operation{
		Key: idempotency.OperationKey{
			IdentityID: identityctx.LocalOperatorIdentity,
			Scope:      idempotency.ScopeHTTPMutation,
			Key:        "public-agent-run-key",
		},
		Fingerprint: parentFingerprint,
	}
	base, err := idempotency.WithOperation(identityctx.WithIdentityID(context.Background(), identityctx.LocalOperatorIdentity), parent)
	if err != nil {
		t.Fatal(err)
	}
	base = tools.WithRequestID(base, "22222222-2222-2222-2222-222222222222")
	base = tools.WithToolCallContext(base, "session-1", "call-1", t.TempDir(), 4096)
	// D-04: the child key derivation now fails closed without a round on ctx. Both
	// calls below share this SAME base ctx/round on purpose — "identical tool intent
	// derives a stable child operation" is exactly the same-round retry shape D-01/D-02
	// require to collapse onto one execution.
	base = withModelRound(base, modelRound{requestID: uuid.New(), ordinal: 1})

	if _, err := a.execTool(base, spy, true, args); err != nil {
		t.Fatalf("first exec from HTTP parent: %v", err)
	}
	if _, err := a.execTool(base, spy, true, args); err != nil {
		t.Fatalf("replay exec from HTTP parent: %v", err)
	}
	if spy.count != 1 || len(registry.begins) != 2 {
		t.Fatalf("effect calls=%d begins=%d, want 1/2", spy.count, len(registry.begins))
	}
	child := registry.begins[0]
	wantFingerprint, err := tools.OperationFingerprint(spy.Spec(), args)
	if err != nil {
		t.Fatal(err)
	}
	if child.Operation.Scope != idempotency.ScopeAgentTool || child.Fingerprint != wantFingerprint {
		t.Fatalf("child operation = %+v, want agent scope and canonical tool fingerprint", child)
	}
	if child.Operation.Key == parent.Key.Key || strings.Contains(child.Operation.Key, parent.Key.Key) {
		t.Fatal("child key exposed or reused the public parent key")
	}
	if registry.begins[0].Operation != registry.begins[1].Operation {
		t.Fatal("identical tool intent did not derive a stable child operation")
	}
}

// canceledTool returns what shell_exec does when the turn is stopped under it.
type canceledTool struct{ spyMutatingTool }

func (c *canceledTool) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	c.count++
	return tools.ToolResult{Preview: "[command cancelled]", Meta: &tools.ToolResultMeta{tools.MetaCancelled: true}}, nil
}

// A stopped call may have acted: a retry of the same operation must not read its cut output as the
// recorded success.
func TestExecToolCanceledCallMarksOperationIndeterminate(t *testing.T) {
	t.Parallel()
	registry := &replayingOperationRegistry{}
	a, ctx := operationAgent(t, registry, "canceled-operation")
	spy := &canceledTool{spyMutatingTool{name: "skill_manage"}}
	res, err := a.execTool(ctx, spy, true, restoreCalc)
	if err != nil || res.Preview != "[command cancelled]" {
		t.Fatalf("result = %+v, %v; want the cut output, for the model to read", res, err)
	}
	if registry.completed != nil || registry.marked != 1 {
		t.Fatalf("completed = %+v, marked = %d; want an indeterminate operation", registry.completed, registry.marked)
	}
}

var restoreCalc = json.RawMessage(`{"action":"restore","name":"calc"}`)

// operationAgent is an agent over registry, with the context of one skill_manage restore.
func operationAgent(t *testing.T, registry *replayingOperationRegistry, key string) (*LlmAgent, context.Context) {
	t.Helper()
	gw := gateway.New(config.ProfileSingleUserHardened, &fakeReserveStore{})
	gw.SetOperationRegistry(registry)
	fingerprint, err := tools.OperationFingerprint((&spyMutatingTool{name: "skill_manage"}).Spec(), restoreCalc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := idempotency.WithOperation(identityctx.WithIdentityID(context.Background(), identityctx.LocalOperatorIdentity), idempotency.Operation{
		Key:         idempotency.OperationKey{IdentityID: identityctx.LocalOperatorIdentity, Scope: idempotency.ScopeAgentTool, Key: key},
		Fingerprint: fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx = tools.WithRequestID(ctx, "22222222-2222-2222-2222-222222222222")
	return &LlmAgent{gateway: gw, ledgerConvID: "11111111-1111-1111-1111-111111111111"},
		tools.WithToolCallContext(ctx, "session-1", "call-1", t.TempDir(), 4096)
}

func TestExecToolCompletionFailureMarksOperationIndeterminate(t *testing.T) {
	t.Parallel()

	registry := &replayingOperationRegistry{completeErr: errors.New("completion write failed")}
	a, ctx := operationAgent(t, registry, "ambiguous-operation")
	spy := &spyMutatingTool{name: "skill_manage"}

	_, err := a.execTool(ctx, spy, true, restoreCalc)
	if err == nil || !strings.Contains(err.Error(), "completion write failed") {
		t.Fatalf("error = %v, want completion failure", err)
	}
	if spy.count != 1 {
		t.Fatalf("effect calls = %d, want 1", spy.count)
	}
	if registry.marked != 1 {
		t.Fatalf("indeterminate marks = %d, want 1", registry.marked)
	}
}
