package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"go.uber.org/goleak"
)

const retryIdentityID = "11111111-1111-4111-8111-111111111111"

const deleteSkillArgs = `{"action":"delete","name":"obsolete-skill"}`

type changingTool struct{}

func (changingTool) Spec() tools.Spec {
	return tools.Spec{
		Name: "send_note", Summary: "send", Description: "send", Mutating: true,
		OperationScope: tools.OperationScopeAgent, OperationNormalizer: tools.OperationNormalizerCanonical,
		ReplayPolicy: tools.ReplayToolResult,
		Parameters:   json.RawMessage(`{"type":"object"}`),
	}
}

func (changingTool) Execute(ctx context.Context, _ json.RawMessage) (tools.ToolResult, error) {
	return tools.NewResult(ctx, "sent")
}

// stallingClient asks for one call, then emits nothing until the worker's context ends: the
// worker stalls after that call.
type stallingClient struct {
	mu      sync.Mutex
	call    llm.ToolCall
	streams int
}

func (c *stallingClient) Stream(ctx context.Context, _ llm.Request) (<-chan llm.Chunk, error) {
	c.mu.Lock()
	first := c.streams == 0
	c.streams++
	c.mu.Unlock()
	if first {
		return toolChan(c.call), nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// oneGrant is a grant store holding one identity's "always" for one subject.
type oneGrant struct{ identityID, tool, action string }

func (oneGrant) Grant(context.Context, string, string, string, string, string) error { return nil }

func (g oneGrant) Has(_ context.Context, identityID, tool, action string) (bool, error) {
	return identityID == g.identityID && tool == g.tool && action == g.action, nil
}

// runDelegation runs one background delegation job through the claim loop, with the worker's
// model script and setup, and returns its store.
func runDelegation(t *testing.T, client llm.Client, setup func(*RunConfig)) *fakeDelegationStore {
	t.Helper()
	rc := testRunConfig(t, client, 25)
	registry := stubWorkerRegistry()
	registry.Register(changingTool{})
	rc.ParentRegistry = registry
	if setup != nil {
		setup(&rc)
	}
	store := &fakeDelegationStore{claimJobs: []documents.IngestionJob{{
		ID: "job-1", IdentityID: retryIdentityID, JobType: JobTypeSwarmDelegation,
		AttemptCount: 1, MaxAttempts: 3,
		Payload: map[string]any{"goal": "send the note", "conversation_id": "conv1", "fanout_key": "f1"},
	}}}
	loop := &DelegationClaimLoop{
		Store: store,
		Delivery: &DelegationDelivery{
			Recorder: &fakeConversationRecorder{}, Steer: &fakeSteerPublisher{}, Archiver: successfulReportArchiver(),
		},
		IdentityID: retryIdentityID, Worker: rc, LeaseDuration: time.Minute,
	}
	if _, err := loop.ProcessOnce(withToolCtx(context.Background(), t)); err != nil {
		t.Fatalf("ProcessOnce: %v", err)
	}
	loop.Wait()
	return store
}

// hardenedWorker gives the worker the gated delete and the strict gateway, writing its facts to
// facts, with grants when given.
func hardenedWorker(rc *RunConfig, skill *gatedSkill, facts *denyFactStore, grants *oneGrant) {
	rc.ParentRegistry.Register(skill)
	rc.Gateway = gateway.New(config.ProfileSingleUserHardened, facts)
	if grants != nil {
		rc.Gateway.SetGrantStore(*grants)
	}
}

// assertRefusals checks that the gateway refused the gated call n times for want of an approver.
func assertRefusals(t *testing.T, facts *denyFactStore, n int) {
	t.Helper()
	var got int
	for _, reason := range facts.reasons() {
		if reason == "no_approver" {
			got++
		}
	}
	if got != n {
		t.Fatalf("no_approver refusals = %d (facts %v), want %d", got, facts.reasons(), n)
	}
}

// TestDelegationRetriesOnlyAWorkerThatChangedNothing: a retry runs the whole worker again, so
// after a call that may change state a failure is reported instead (prd.md §5, same rule as
// agent_job), and so is one a new run would meet again. A refused call counts, and a stalled worker takes the same arm (FW1 peer review,
// M8). The report keeps the worker's failure, which is what the operator reads.
func TestDelegationRetriesOnlyAWorkerThatChangedNothing(t *testing.T) {
	failingAfter := func(name, args string) llm.Client {
		return agenttest.NewFakeClient(
			agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", name, args)),
			agenttest.FakeTurn{Err: errors.New("scripted model failure")},
		)
	}
	stallingAfter := func(name, args string) llm.Client {
		return &stallingClient{call: agenttest.MakeToolCall("c1", name, args)}
	}
	stalls := func(rc *RunConfig) { rc.Cfg.SwarmChildIdleSec = 1 }
	for _, tc := range []struct {
		name        string
		client      llm.Client
		setup       func(*RunConfig)
		refused     bool
		wantRetries int
		wantCause   string
	}{
		{name: "read only", client: failingAfter("echo", `{}`), wantRetries: 1},
		{name: "changes state", client: failingAfter("send_note", `{}`), wantCause: "scripted model failure"},
		{name: "a refused call", client: failingAfter("skill_manage", deleteSkillArgs), refused: true, wantCause: "scripted model failure"},
		{name: "the window is full", client: agenttest.NewFakeClient(
			agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", "echo", `{}`)),
			agenttest.FakeTurn{Err: fmt.Errorf("request: %w", agent.ErrContextWindowExceeded)},
		), wantCause: agent.ErrContextWindowExceeded.Error()},
		{name: "stalled after a read", client: stallingAfter("echo", `{}`), setup: stalls, wantRetries: 1},
		{name: "stalled after a write", client: stallingAfter("send_note", `{}`), setup: stalls, wantCause: "stalled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer goleak.VerifyNone(t)
			skill, facts := &gatedSkill{}, &denyFactStore{}
			store := runDelegation(t, tc.client, func(rc *RunConfig) {
				if tc.refused {
					hardenedWorker(rc, skill, facts, nil)
				}
				if tc.setup != nil {
					tc.setup(rc)
				}
			})

			if skill.executions != 0 {
				t.Fatalf("the refused call ran %d times", skill.executions)
			}
			if tc.refused {
				assertRefusals(t, facts, 1)
			}
			if got := len(store.retriesSnapshot()); got != tc.wantRetries {
				t.Fatalf("retries = %d, want %d", got, tc.wantRetries)
			}
			if tc.wantRetries > 0 {
				return
			}
			transitions := store.transitionsSnapshot()
			if len(transitions) != 1 || transitions[0].Status != "dead_letter" {
				t.Fatalf("transitions = %+v, want one dead_letter", transitions)
			}
			stages := store.stagesSnapshot()
			if len(stages) == 0 {
				t.Fatal("the failure was not staged for delivery")
			}
			staged, err := pendingDeliveryFromJob(documents.IngestionJob{ID: "job-1", Payload: stages[0].Payload})
			if err != nil || staged == nil {
				t.Fatalf("staged delivery = %+v, %v", staged, err)
			}
			if staged.Report.Status != StatusFailed {
				t.Fatalf("report status = %q, want %q: the card prints the reason only for a failure", staged.Report.Status, StatusFailed)
			}
			for _, want := range []string{"Not retried", tc.wantCause} {
				if !strings.Contains(staged.Report.Error, want) {
					t.Fatalf("report error = %q, want it to contain %q", staged.Report.Error, want)
				}
			}
		})
	}
}

// A background worker has nobody on it, and an identity's "always" holds there as in a
// scheduled job (spec 2026-11-29 approvals without a person, rule 1; FW1 peer review, M7): the
// granted call runs, and the same call with no grant is refused without running.
func TestABackgroundWorkerRunsOnlyAGrantedCall(t *testing.T) {
	for name, tc := range map[string]struct {
		grants   *oneGrant
		wantRuns int
	}{
		"granted":   {grants: &oneGrant{identityID: retryIdentityID, tool: "skill_manage", action: "delete"}, wantRuns: 1},
		"no grant":  {},
		"another's": {grants: &oneGrant{identityID: "11111111-1111-4111-8111-111111111112", tool: "skill_manage", action: "delete"}},
	} {
		t.Run(name, func(t *testing.T) {
			defer goleak.VerifyNone(t)
			skill, facts := &gatedSkill{}, &denyFactStore{}
			client := agenttest.NewFakeClient(
				agenttest.ToolCallTurn(agenttest.MakeToolCall("g1", "skill_manage", deleteSkillArgs)),
				agenttest.TextChunks("stop", "done"),
			)
			runDelegation(t, client, func(rc *RunConfig) { hardenedWorker(rc, skill, facts, tc.grants) })
			if skill.executions != tc.wantRuns {
				t.Fatalf("executions = %d, want %d", skill.executions, tc.wantRuns)
			}
			assertRefusals(t, facts, 1-tc.wantRuns)
		})
	}
}
