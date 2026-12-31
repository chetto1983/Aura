//go:build db_integration

package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/steer"
)

// jobRig is a person's chat on a real database, with the claim loop and the controls of its jobs.
type jobRig struct {
	t           *testing.T
	pool        *pgxpool.Pool
	owner, conv string
	store       *documents.PostgresIngestionJobStore
	queue       *steer.PostgresStore
	loop        *DelegationClaimLoop
	controls    JobControls
}

func newJobRig(t *testing.T) *jobRig {
	t.Helper()
	pool := delegationDisposablePool(t)
	owner, conv := seedOwnerAndConversation(t, pool)
	store, queue, pauses := documents.NewPostgresIngestionJobStore(pool), steer.NewPostgresStore(pool, steer.Config{Max: 8, MaxBytes: 4096}), askuser.New(pool)
	return &jobRig{
		t: t, pool: pool, owner: owner, conv: conv, store: store, queue: queue,
		loop: &DelegationClaimLoop{
			Store: store, IdentityID: owner, WorkerID: "w", LeaseDuration: time.Minute,
			Delivery: &DelegationDelivery{Results: queue}, PauseParker: &testPauseAndPark{pool: pool, pause: pauses, jobs: store},
		},
		controls: JobControls{Pool: pool, Jobs: store, Pauses: pauses, Steer: queue},
	}
}

// sendOut is a job of its own at every call, whatever its goals.
func (r *jobRig) sendOut(conv string, goals ...string) string {
	r.t.Helper()
	out, err := EnqueueDelegation(r.t.Context(), &DelegationEnqueuer{Store: r.store}, r.owner, goals,
		DelegationPayload{Title: "Prezzi", ConversationID: conv, ParentRunID: uuid.NewString()})
	if err != nil {
		r.t.Fatal(err)
	}
	var queued delegationQueuedResult
	if err := json.Unmarshal([]byte(out), &queued); err != nil {
		r.t.Fatal(err)
	}
	return queued.Job
}

// claim takes up to n workers, by their goal.
func (r *jobRig) claim(n int) map[string]documents.IngestionJob {
	r.t.Helper()
	jobs, err := r.loop.claimBatch(r.t.Context(), n)
	if err != nil {
		r.t.Fatal(err)
	}
	byGoal := map[string]documents.IngestionJob{}
	for _, job := range jobs {
		goal, _ := job.Payload["goal"].(string)
		byGoal[goal] = job
	}
	return byGoal
}

func (r *jobRig) finish(job documents.IngestionJob) error {
	payload, err := delegationPayloadFromJob(job)
	if err != nil {
		return err
	}
	return r.loop.deliverSuccess(r.t.Context(), job, payload, ChildReport{ChildID: payload.ChildID, Status: StatusOK, Summary: "ecco " + payload.Goal})
}

func (r *jobRig) ask(job documents.IngestionJob) {
	r.t.Helper()
	payload, err := delegationPayloadFromJob(job)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.loop.openPauseAndPark(r.t.Context(), job, payload, ChildReport{Question: "quale?", ToolCallID: "c"}, nil); err != nil {
		r.t.Fatal(err)
	}
}

func (r *jobRig) stop(job string) int {
	r.t.Helper()
	_, stopped, err := r.controls.StopJob(r.t.Context(), r.owner, r.conv, job)
	if err != nil {
		r.t.Fatal(err)
	}
	return stopped
}

// states are the workers of a job of the rig's chat, in goal order.
func (r *jobRig) states(job string) []string {
	r.t.Helper()
	workers, err := r.controls.ChatDelegationWorkers(r.t.Context(), r.owner, r.conv, job)
	if err != nil {
		r.t.Fatal(err)
	}
	states := make([]string, len(workers))
	for i, worker := range workers {
		states[i] = worker.Status
	}
	return states
}

// owed are the answers the person is still owed, by job.
func (r *jobRig) owed() map[string]JobAnswer {
	r.t.Helper()
	ended, err := r.queue.EndedJobs(r.t.Context(), r.owner, 50)
	if err != nil {
		r.t.Fatal(err)
	}
	answers := map[string]JobAnswer{}
	for _, job := range ended {
		bodies, err := r.queue.JobResults(r.t.Context(), r.owner, job.ConversationID, job.FanoutKey)
		if err != nil {
			r.t.Fatal(err)
		}
		if answers[job.FanoutKey], err = AnswerJob(bodies, locale.LangIT); err != nil {
			r.t.Fatal(err)
		}
	}
	return answers
}

func (r *jobRig) openCards() (n int) {
	r.t.Helper()
	if err := db.WithIdentityTxRaw(r.t.Context(), r.pool, r.owner, func(tx pgx.Tx) error {
		return tx.QueryRow(r.t.Context(), "SELECT count(*) FROM aura.paused_states WHERE resumed_at IS NULL").Scan(&n)
	}); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// One worker is done, one works, one waits for an answer and one has not started: the stop ends the
// last three, and nothing any of them does afterwards counts.
func TestAStopEndsEveryWorkerThatHasNotEnded(t *testing.T) {
	r := newJobRig(t)
	job := r.sendOut(r.conv, "fatto", "lavora", "chiede", "aspetta")
	claimed := r.claim(4)
	if err := r.finish(claimed["fatto"]); err != nil {
		t.Fatal(err)
	}
	r.ask(claimed["chiede"])
	waits := claimed["aspetta"]
	if _, err := r.store.Retry(t.Context(), documents.RetryIngestionJobRequest{IdentityID: r.owner, JobID: waits.ID, WorkerID: "w",
		LeaseGeneration: waits.LeaseGeneration, ErrorCode: "x", ErrorMessage: "x", EventMessage: "x", NextAttemptAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if before := r.states(job); r.openCards() != 1 || !slices.Equal(before, []string{"succeeded", "running", "awaiting_input", "queued"}) {
		t.Fatalf("before the stop: %v, %d cards", before, r.openCards())
	}
	want := []string{"succeeded", "canceled", "canceled", "canceled"}
	if stopped := r.stop(job); stopped != 3 || !slices.Equal(r.states(job), want) || r.openCards() != 0 {
		t.Fatalf("stopped %d, workers %v, %d cards open", stopped, r.states(job), r.openCards())
	}
	if err := r.finish(claimed["lavora"]); !errors.Is(err, documents.ErrIngestionJobLeaseLost) {
		t.Fatalf("a stopped worker still delivered: %v", err)
	}
	if n, err := NewDelegationResumeObserver(r.store).ProcessOnce(t.Context(), r.owner, 10); err != nil || n != 0 {
		t.Fatalf("a stopped worker was resumed: %d, %v", n, err)
	}
	if again := r.claim(4); len(again) != 0 {
		t.Fatalf("%d stopped workers were claimed again", len(again))
	}
	if stopped := r.stop(job); stopped != 0 || !slices.Equal(r.states(job), want) {
		t.Fatalf("a second stop stopped %d, workers %v", stopped, r.states(job))
	}
	answers := r.owed()
	if len(answers) != 1 {
		t.Fatalf("%d answers owed, want the finished part's", len(answers))
	}
	wants(t, "record", answers[job].Record, []string{"Asked: fatto\nOutcome: done", "ecco fatto", "Asked: lavora\nOutcome: stopped", "Asked: chiede\nOutcome: stopped", "Asked: aspetta\nOutcome: stopped"}, nil)
	wants(t, "line", answers[job].Line, []string{"Give the person what arrived"}, nil)
}

func TestAJobStoppedWithNothingDoneOwesOnlyItsRecord(t *testing.T) {
	r := newJobRig(t)
	job := r.sendOut(r.conv, "uno")
	other := r.sendOut(r.conv, "uno") // the same title and goal
	if stopped := r.stop(job); stopped != 1 || !slices.Equal(r.states(other), []string{"queued"}) {
		t.Fatalf("stopped %d, the other job's workers %v", stopped, r.states(other))
	}
	if answer, owed := r.owed()[job]; !owed || answer.Line != "" || answer.Record == "" {
		t.Fatalf("owed %v %+v, want the record alone", owed, answer)
	}
}

func TestAStopLeavesWhatIsNotItsOwn(t *testing.T) {
	r := newJobRig(t)
	ended := r.sendOut(r.conv, "uno")
	if err := r.finish(r.claim(1)["uno"]); err != nil {
		t.Fatal(err)
	}
	if stopped := r.stop(ended); stopped != 0 || !slices.Equal(r.states(ended), []string{"succeeded"}) || r.owed()[ended].Line == "" {
		t.Fatalf("an ended job: stopped %d, workers %v, owed %+v", stopped, r.states(ended), r.owed()[ended])
	}

	job := r.sendOut(r.conv, "due")
	stranger, _ := seedOwnerAndConversation(t, r.pool)
	for name, at := range map[string][2]string{
		"another person's": {stranger, r.conv},
		"another chat's":   {r.owner, seedSwarmConversation(t, t.Context(), r.pool, r.owner)},
		"no chat's":        {r.owner, uuid.NewString()},
	} {
		workers, stopped, err := r.controls.StopJob(t.Context(), at[0], at[1], job)
		if err != nil || stopped != 0 || len(workers) != 0 {
			t.Errorf("%s job: %+v, stopped %d, %v; want nothing of it", name, workers, stopped, err)
		}
	}
	if !slices.Equal(r.states(job), []string{"queued"}) {
		t.Fatalf("workers %v, want the job untouched", r.states(job))
	}
	if _, _, err := r.controls.StopJob(t.Context(), r.owner, r.conv, ""); err == nil {
		t.Fatal("a stop that names no job was taken for all of them")
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := r.controls.StopJob(gone, r.owner, r.conv, job); err == nil || !slices.Equal(r.states(job), []string{"queued"}) {
		t.Fatalf("a stop that could not be stored was reported as done: %v, %v", err, r.states(job))
	}
}

// The stop and the worker's last word at the same moment: one of the two, whole.
func TestAStopRacingTheEndHasOneOutcome(t *testing.T) {
	r := newJobRig(t)
	seen := map[string]int{}
	for i := range 24 {
		job := r.sendOut(r.conv, "uno")
		claimed := r.claim(1)["uno"]
		var stopped int
		var stopErr, endErr error
		var both sync.WaitGroup
		both.Go(func() {
			time.Sleep(time.Duration(i%6) * 500 * time.Microsecond)
			_, stopped, stopErr = r.controls.StopJob(t.Context(), r.owner, r.conv, job)
		})
		both.Go(func() { endErr = r.finish(claimed) })
		both.Wait()
		if stopErr != nil {
			t.Fatal(stopErr)
		}
		state := r.states(job)[0]
		answer, owed := r.owed()[job]
		switch {
		case !owed:
			t.Fatalf("%s: nothing is owed of the job", state)
		case state == "canceled" && stopped == 1 && answer.Line == "" && errors.Is(endErr, documents.ErrIngestionJobLeaseLost):
		case state == "succeeded" && stopped == 0 && answer.Line != "" && endErr == nil:
		default:
			t.Fatalf("%s, stopped %d, line %q, the worker's end %v: two outcomes at once", state, stopped, answer.Line, endErr)
		}
		seen[state]++
	}
	t.Logf("outcomes %v", seen)
}

// The person answers the card and stops the job: the worker is stopped wherever its return stands.
func TestAStopWhileAWorkerIsResumed(t *testing.T) {
	r := newJobRig(t)
	for range 8 {
		job := r.sendOut(r.conv, "uno")
		claimed := r.claim(1)["uno"]
		r.ask(claimed)
		var token, fence string
		if err := db.WithIdentityTxRaw(t.Context(), r.pool, r.owner, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), "SELECT token::text, pending_action_id FROM aura.paused_states WHERE resumed_at IS NULL").Scan(&token, &fence)
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.WithIdentityTx(t.Context(), r.pool, r.owner, func(q *sqlc.Queries) error {
			return r.controls.Pauses.MarkResumedFencedTx(t.Context(), q, token, askuser.ResumeAnswer{Action: askuser.ActionAccept, Content: "questo"}, fence)
		}); err != nil {
			t.Fatal(err)
		}
		var stopped int
		var stopErr, resumeErr error
		var both sync.WaitGroup
		both.Go(func() { _, stopped, stopErr = r.controls.StopJob(t.Context(), r.owner, r.conv, job) })
		both.Go(func() { _, resumeErr = NewDelegationResumeObserver(r.store).ProcessOnce(t.Context(), r.owner, 10) })
		both.Wait()
		if stopErr != nil || resumeErr != nil || stopped != 1 || !slices.Equal(r.states(job), []string{"canceled"}) {
			t.Fatalf("stopped %d (%v), resumed (%v), workers %v", stopped, stopErr, resumeErr, r.states(job))
		}
		if again := r.claim(1); len(again) != 0 {
			t.Fatal("the stopped worker went on")
		}
	}
}

func TestTwoStopsAtOnceStopItOnce(t *testing.T) {
	r := newJobRig(t)
	job := r.sendOut(r.conv, "uno", "due", "tre")
	r.claim(2)
	counts, errs := make([]int, 4), make([]error, 4)
	var all sync.WaitGroup
	for i := range counts {
		all.Go(func() { _, counts[i], errs[i] = r.controls.StopJob(t.Context(), r.owner, r.conv, job) })
	}
	all.Wait()
	total := 0
	for _, count := range counts {
		total += count
	}
	if err := errors.Join(errs...); err != nil || total != 3 {
		t.Fatalf("the stops ended %v workers, %v, want three in all", counts, err)
	}
	if bodies, err := r.queue.JobResults(t.Context(), r.owner, r.conv, job); err != nil || len(bodies) != 3 {
		t.Fatalf("%d reports, %v, want one a worker", len(bodies), err)
	}
}

// The chat is gone: nothing goes on for it, and nothing it had already brought comes back.
func TestADeletedChatStopsItsJobsAndIsOwedNothing(t *testing.T) {
	r := newJobRig(t)
	other := seedSwarmConversation(t, t.Context(), r.pool, r.owner)
	first, second := r.sendOut(r.conv, "uno", "due"), r.sendOut(r.conv, "tre")
	claimed := r.claim(3)
	kept := r.sendOut(other, "quattro")
	if err := r.finish(claimed["uno"]); err != nil {
		t.Fatal(err)
	}
	r.ask(claimed["tre"])
	children, err := r.controls.StopChat(t.Context(), r.owner, r.conv)
	if err != nil || len(children) != 2 || slices.Contains(children, "") {
		t.Fatalf("stopped %v, %v, want the two that had not ended", children, err)
	}
	if !slices.Equal(r.states(first), []string{"succeeded", "canceled"}) || !slices.Equal(r.states(second), []string{"canceled"}) {
		t.Fatalf("workers %v and %v", r.states(first), r.states(second))
	}
	if owed := r.owed(); len(owed) != 0 || r.openCards() != 0 {
		t.Fatalf("owed %v with %d cards open, want nothing", owed, r.openCards())
	}
	workers, err := r.controls.ChatDelegationWorkers(t.Context(), r.owner, other, "")
	if err != nil || len(workers) != 1 || workers[0].FanoutKey != kept || workers[0].Status != "queued" {
		t.Fatalf("the other chat's workers %+v, %v", workers, err)
	}
}
