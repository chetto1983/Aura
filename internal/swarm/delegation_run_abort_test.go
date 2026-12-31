package swarm

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/documents"
	"go.uber.org/goleak"
)

// A claimed job run as somebody else stops at setup: the setup error is the one returned, and the
// lease heartbeat is gone when it returns.
func TestRunWithHeartbeatStopsTheHeartbeatOnASetupError(t *testing.T) {
	defer goleak.VerifyNone(t)
	const identityID = "11111111-1111-4111-8111-111111111111"
	rc := testRunConfig(t, newRouter(), 25)
	l := &DelegationClaimLoop{Store: &fakeDelegationStore{}, IdentityID: identityID, Worker: rc, LeaseDuration: time.Minute}
	job := documents.IngestionJob{ID: "job-1", IdentityID: identityID, JobType: JobTypeSwarmDelegation, MaxAttempts: 3}

	report, history, err := l.runWithHeartbeat(withToolCtx(context.Background(), t), job,
		DelegationPayload{Goal: "a goal", ConversationID: "conv-1"})
	if err == nil || !strings.Contains(err.Error(), "operation identity") {
		t.Fatalf("err = %v, want the identity refused", err)
	}
	if report.ChildID != "" || report.Status != "" || history != nil {
		t.Fatalf("report = %+v, history = %v, want none for a job that never started", report, history)
	}
}
