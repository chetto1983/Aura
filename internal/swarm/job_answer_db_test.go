//go:build db_integration

package swarm

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/steer"
)

func seedOwnerAndConversation(t *testing.T, pool *pgxpool.Pool) (owner, conv string) {
	t.Helper()
	owner = seedSwarmTestIdentity(t, t.Context(), pool)
	return owner, seedSwarmConversation(t, t.Context(), pool, owner)
}

// Three workers of one job, one of which failed: nothing is owed until the last has ended, and then
// one answer holds the three, whatever bytes they relayed on their way through jsonb.
func TestAJobOfThreeIsOneAnswerWhenItsLastWorkerEnds(t *testing.T) {
	pool := delegationDisposablePool(t)
	owner, conv := seedOwnerAndConversation(t, pool)
	store, queue := documents.NewPostgresIngestionJobStore(pool), steer.NewPostgresStore(pool, steer.Config{Max: 1, MaxBytes: 8})
	if _, err := EnqueueDelegation(t.Context(), &DelegationEnqueuer{Store: store}, owner, []string{"uno", "due", "tre"},
		DelegationPayload{Title: "Prezzi", ConversationID: conv}); err != nil {
		t.Fatal(err)
	}
	l := &DelegationClaimLoop{Store: store, IdentityID: owner, WorkerID: "w", LeaseDuration: time.Minute, Delivery: &DelegationDelivery{Results: queue}}
	jobs, err := l.claimBatch(t.Context(), 3)
	if err != nil || len(jobs) != 3 {
		t.Fatalf("claimed %d jobs, %v", len(jobs), err)
	}
	owed := func() []steer.EndedJob {
		t.Helper()
		ended, err := queue.EndedJobs(t.Context(), owner, 10)
		if err != nil {
			t.Fatal(err)
		}
		return ended
	}
	for _, job := range jobs {
		if ended := owed(); len(ended) != 0 {
			t.Fatalf("an answer is owed with workers still at work: %v", ended)
		}
		payload, err := delegationPayloadFromJob(job)
		if err != nil {
			t.Fatal(err)
		}
		if payload.GoalIndex == 1 {
			job.AttemptCount = job.MaxAttempts
			err = l.recordFailure(t.Context(), job, ChildReport{Summary: "metà"}, errors.New("the page broke \x00"))
		} else {
			err = l.deliverSuccess(t.Context(), job, payload, ChildReport{
				ChildID: payload.ChildID, Status: StatusOK, Summary: "ecco \x00 «" + payload.Goal + "» \xff",
				Files: []ReportFile{{AssetID: jobAssetID, FileName: payload.Goal + ".xlsx"}},
			})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	ended := owed()
	if len(ended) != 1 || ended[0].ConversationID != conv {
		t.Fatalf("ended jobs = %v, want this one", ended)
	}
	bodies, err := queue.JobResults(t.Context(), owner, conv, ended[0].FanoutKey)
	if err != nil || len(bodies) != 3 {
		t.Fatalf("%d results, %v, want three", len(bodies), err)
	}
	answer, err := AnswerJob(bodies, locale.LangIT)
	if err != nil {
		t.Fatal(err)
	}
	wants(t, "record", answer.Record, []string{
		`[Background job "Prezzi"]`, "Part 1 of 3\nAsked: uno\nOutcome: done", "«uno»", "- uno.xlsx (asset_id: " + jobAssetID + ")",
		"Part 2 of 3\nAsked: due\nOutcome: did not work\nWhy: the page broke", "metà", "Part 3 of 3\nAsked: tre\nOutcome: done", "«tre»",
	}, []string{"\x00"})
	wants(t, "line", answer.Line, []string{"1 of its 3 parts"}, nil)
}
