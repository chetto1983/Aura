package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/documents"
	"go.uber.org/goleak"
)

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

// TestDelegationRetriesOnlyAWorkerThatChangedNothing: a retry runs the whole worker again, so
// after a call that changes state a failure is reported instead (prd.md §5, same rule as
// agent_job). The report keeps the worker's failure, which is what the operator reads.
func TestDelegationRetriesOnlyAWorkerThatChangedNothing(t *testing.T) {
	const identityID = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name        string
		tool        string
		wantRetries int
	}{
		{name: "read only", tool: "echo", wantRetries: 1},
		{name: "changes state", tool: "send_note", wantRetries: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer goleak.VerifyNone(t)
			client := agenttest.NewFakeClient(
				agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", tc.tool, `{}`)),
				agenttest.FakeTurn{Err: errors.New("scripted model failure")},
			)
			rc := testRunConfig(t, client, 25)
			registry := stubWorkerRegistry()
			registry.Register(changingTool{})
			rc.ParentRegistry = registry
			store := &fakeDelegationStore{claimJobs: []documents.IngestionJob{{
				ID: "job-1", IdentityID: identityID, JobType: JobTypeSwarmDelegation,
				AttemptCount: 1, MaxAttempts: 3,
				Payload: map[string]any{"goal": "send the note", "conversation_id": "conv1", "fanout_key": "f1"},
			}}}
			recorder := &fakeConversationRecorder{}
			loop := &DelegationClaimLoop{
				Store: store,
				Delivery: &DelegationDelivery{
					Recorder: recorder, Steer: &fakeSteerPublisher{}, Archiver: successfulReportArchiver(),
				},
				IdentityID: identityID, Worker: rc, LeaseDuration: time.Minute,
			}

			if _, err := loop.ProcessOnce(withToolCtx(context.Background(), t)); err != nil {
				t.Fatalf("ProcessOnce: %v", err)
			}
			loop.Wait()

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
			for _, want := range []string{"Not retried", "scripted model failure"} {
				if !strings.Contains(staged.Report.Error, want) {
					t.Fatalf("report error = %q, want it to contain %q", staged.Report.Error, want)
				}
			}
		})
	}
}
