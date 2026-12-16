package swarm

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/documents"
	"go.uber.org/goleak"
)

type unusedWorkerRuntime struct{}

func (unusedWorkerRuntime) StartWorker(context.Context, agent.WorkerControlParams) (agent.WorkerControlSession, error) {
	return agent.WorkerControlSession{}, errors.New("a job that stops at setup starts no worker")
}

// A claimed job whose worker has controls, on a store that cannot record a cancellation, stops at
// setup: the setup error is the one returned, and the lease heartbeat is gone when it returns.
func TestRunWithHeartbeatStopsTheHeartbeatOnASetupError(t *testing.T) {
	defer goleak.VerifyNone(t)
	const identityID = "11111111-1111-4111-8111-111111111111"
	rc := testRunConfig(t, newRouter(), 25)
	rc.Controls = unusedWorkerRuntime{}
	l := &DelegationClaimLoop{Store: &fakeDelegationStore{}, IdentityID: identityID, Worker: rc, LeaseDuration: time.Minute}
	job := documents.IngestionJob{ID: "job-1", IdentityID: identityID, JobType: JobTypeSwarmDelegation, MaxAttempts: 3}

	report, history, err := l.runWithHeartbeat(withToolCtx(context.Background(), t), job,
		DelegationPayload{Goal: "a goal", ConversationID: "conv-1"})
	if err == nil || !strings.Contains(err.Error(), "durable cancellation support") {
		t.Fatalf("err = %v, want the missing cancellation support named", err)
	}
	if report.ChildID != "" || report.Status != "" || history != nil {
		t.Fatalf("report = %+v, history = %v, want none for a job that never started", report, history)
	}
}
