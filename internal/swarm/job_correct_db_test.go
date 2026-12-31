//go:build db_integration

package swarm

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/steer"
)

// correctAs is one correction under an operation of its own, by whoever asks and wherever.
func (r *jobRig) correctAs(owner, conv, job, operation, text string) ([]documents.DelegationWorker, error) {
	r.t.Helper()
	fingerprint, err := idempotency.FingerprintTyped(operation)
	if err != nil {
		r.t.Fatal(err)
	}
	ctx, err := idempotency.WithOperation(identityctx.WithIdentityID(r.t.Context(), owner), idempotency.Operation{
		Key: idempotency.OperationKey{IdentityID: owner, Scope: idempotency.ScopeHTTPMutation, Key: operation}, Fingerprint: fingerprint,
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return r.controls.CorrectJob(ctx, owner, conv, job, text)
}

func (r *jobRig) correct(job, text string) {
	r.t.Helper()
	if _, err := r.correctAs(r.owner, r.conv, job, uuid.NewString(), text); err != nil {
		r.t.Fatal(err)
	}
}

// kept are the corrections in the rows of a job's workers, in goal order, one worker's joined by "|".
func (r *jobRig) kept(job string) (kept []string) {
	r.t.Helper()
	if err := db.WithIdentityTxRaw(r.t.Context(), r.pool, r.owner, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.t.Context(), `SELECT COALESCE((SELECT string_agg(c->>'text', '|' ORDER BY n)
			FROM jsonb_array_elements(payload->'corrections') WITH ORDINALITY e(c, n)), '')
			FROM aura.ingestion_jobs WHERE payload->>'fanout_key' = $1 ORDER BY COALESCE((payload->>'goal_index')::int, 0)`, job)
		if err != nil {
			return err
		}
		kept, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}); err != nil {
		r.t.Fatal(err)
	}
	return kept
}

func (r *jobRig) retry(job documents.IngestionJob) {
	r.t.Helper()
	if _, err := r.store.Retry(r.t.Context(), documents.RetryIngestionJobRequest{IdentityID: r.owner, JobID: job.ID, WorkerID: "w",
		LeaseGeneration: job.LeaseGeneration, ErrorCode: "x", ErrorMessage: "x", EventMessage: "x", NextAttemptAt: time.Now()}); err != nil {
		r.t.Fatal(err)
	}
}

// answerCard accepts the one open card, and lets its worker go on. meanwhile happens after the row was
// read and before it is written back.
func (r *jobRig) answerCard(meanwhile func()) {
	r.t.Helper()
	var token, fence string
	if err := db.WithIdentityTxRaw(r.t.Context(), r.pool, r.owner, func(tx pgx.Tx) error {
		return tx.QueryRow(r.t.Context(), "SELECT token::text, pending_action_id FROM aura.paused_states WHERE resumed_at IS NULL").Scan(&token, &fence)
	}); err != nil {
		r.t.Fatal(err)
	}
	if err := db.WithIdentityTx(r.t.Context(), r.pool, r.owner, func(q *sqlc.Queries) error {
		return r.controls.Pauses.MarkResumedFencedTx(r.t.Context(), q, token, askuser.ResumeAnswer{Action: askuser.ActionAccept, Content: "questo"}, fence)
	}); err != nil {
		r.t.Fatal(err)
	}
	answered, err := r.store.ListAnsweredAwaitingInput(r.t.Context(), r.owner, 10)
	if err != nil || len(answered) != 1 {
		r.t.Fatalf("%d workers were answered, %v", len(answered), err)
	}
	meanwhile()
	if ok, err := NewDelegationResumeObserver(r.store).unparkOne(r.t.Context(), answered[0]); err != nil || !ok {
		r.t.Fatalf("the worker did not go on: %v", err)
	}
}

// noDelivery makes the reports of the rig's workers stay on their rows. It returns what mends it.
func (r *jobRig) noDelivery() (mend func()) {
	whole := r.loop.Delivery
	r.loop.Delivery, r.loop.RetryBackoff = &DelegationDelivery{Results: &fakeJobResults{err: errors.New("no database")}}, time.Millisecond
	return func() { r.loop.Delivery = whole }
}

// One worker is done, one works, one waits for an answer and one is between two attempts: the last
// three keep the change, once however often the call is repeated.
func TestACorrectionIsKeptWithEveryWorkerThatHasNotEnded(t *testing.T) {
	r := newJobRig(t)
	job := r.sendOut(r.conv, "fatto", "lavora", "chiede", "aspetta")
	claimed := r.claim(4)
	if err := r.finish(claimed["fatto"]); err != nil {
		t.Fatal(err)
	}
	r.ask(claimed["chiede"])
	r.retry(claimed["aspetta"])
	const text = `solo sotto i 400 €, "grazie" \ 🙂`
	for range 2 {
		workers, err := r.correctAs(r.owner, r.conv, job, "one", text)
		if err != nil || len(workers) != 4 || workers[0].Goal != "fatto" || !workers[0].Worked || workers[2].Status != "awaiting_input" {
			t.Fatalf("workers %+v, %v", workers, err)
		}
	}
	if kept := r.kept(job); !slices.Equal(kept, []string{"", text, text, text}) {
		t.Fatalf("kept %q", kept)
	}
	stranger, _ := seedOwnerAndConversation(t, r.pool)
	for name, at := range map[string][2]string{
		"another person's": {stranger, r.conv},
		"another chat's":   {r.owner, seedSwarmConversation(t, t.Context(), r.pool, r.owner)},
	} {
		if workers, err := r.correctAs(at[0], at[1], job, "two", "x"); err != nil || len(workers) != 0 {
			t.Errorf("%s job: %+v, %v; want nothing of it", name, workers, err)
		}
	}
	if _, err := r.correctAs(r.owner, r.conv, "", "three", "x"); err == nil {
		t.Error("a correction that names no job was taken")
	}
	if _, err := r.controls.CorrectJob(t.Context(), r.owner, r.conv, job, "x"); err == nil {
		t.Error("a correction outside an operation was taken: repeated, it would be another")
	}
	r.stop(job)
	if workers, err := r.correctAs(r.owner, r.conv, job, "four", "x"); err != nil || len(workers) != 4 || workers[1].Status != "canceled" {
		t.Fatalf("a stopped job: %+v, %v", workers, err)
	}
	if kept := r.kept(job); !slices.Equal(kept, []string{"", text, text, text}) {
		t.Fatalf("kept %q after corrections that were not to be taken", kept)
	}
}

// A worker writes its row back from what it was claimed with, three times in its life: the changes
// that came meanwhile stay.
func TestCorrectionsSurviveWhatTheWorkerWritesOfItself(t *testing.T) {
	r := newJobRig(t)
	job := r.sendOut(r.conv, "chiede")
	claimed := r.claim(1)["chiede"]
	r.correct(job, "uno")
	r.ask(claimed)
	if kept := r.kept(job); !slices.Equal(kept, []string{"uno"}) {
		t.Fatalf("parked, it keeps %q", kept)
	}
	r.correct(job, "due")
	r.answerCard(func() { r.correct(job, "tre") })
	if kept := r.kept(job); !slices.Equal(kept, []string{"uno|due|tre"}) {
		t.Fatalf("answered, it keeps %q", kept)
	}
	claimed = r.claim(1)["chiede"]
	r.correct(job, "quattro")
	if err := r.finish(claimed); err != nil {
		t.Fatal(err)
	}
	if kept := r.kept(job); !slices.Equal(kept, []string{"uno|due|tre|quattro"}) {
		t.Fatalf("ended, it keeps %q", kept)
	}
}

func TestAJobKeepsEightCorrectionsOfABoundedLength(t *testing.T) {
	r := newJobRig(t)
	job := r.sendOut(r.conv, "uno", "due")
	for i := range steer.MaxCorrections {
		r.correct(job, strconv.Itoa(i+1))
	}
	if _, err := r.correctAs(r.owner, r.conv, job, "ninth", "9"); !errors.Is(err, steer.ErrTooManyCorrections) {
		t.Fatalf("the ninth: %v", err)
	}
	other := r.sendOut(r.conv, "tre")
	if _, err := r.correctAs(r.owner, r.conv, other, "long", strings.Repeat("è", 2049)); !errors.Is(err, steer.ErrTooLarge) {
		t.Fatalf("a text over the limit: %v", err)
	}
	if kept := r.kept(job); !slices.Equal(kept, []string{"1|2|3|4|5|6|7|8", "1|2|3|4|5|6|7|8"}) || r.kept(other)[0] != "" {
		t.Fatalf("kept %q and %q", kept, r.kept(other))
	}
}

// What the worker did not read by its end goes out with its report, even when the report is delivered
// by a later attempt.
func TestAPartThatEndedTellsWhatItNeverRead(t *testing.T) {
	r := newJobRig(t)
	for name, late := range map[string]bool{"at once": false, "by a later attempt": true} {
		t.Run(name, func(t *testing.T) {
			job := r.sendOut(r.conv, "voli")
			claimed := r.claim(1)["voli"]
			r.correct(job, "solo diretti")
			row, err := r.store.Heartbeat(t.Context(), documents.HeartbeatIngestionJobRequest{IdentityID: r.owner, JobID: claimed.ID, WorkerID: "w",
				LeaseGeneration: claimed.LeaseGeneration, LeaseDuration: time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			now, err := delegationPayloadFromJob(row)
			if err != nil || len(now.Corrections) != 1 {
				t.Fatalf("the row holds %+v, %v", now.Corrections, err)
			}
			r.correct(job, "solo sotto i 400 €")
			payload, err := delegationPayloadFromJob(claimed)
			if err != nil {
				t.Fatal(err)
			}
			mend := func() {}
			if late {
				mend = r.noDelivery()
			}
			err = r.loop.deliverSuccess(t.Context(), claimed, payload, ChildReport{ChildID: payload.ChildID, Status: StatusOK, Summary: "ecco", read: []string{now.Corrections[0].ID}})
			mend()
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(5 * time.Millisecond)
			for _, again := range r.claim(1) {
				if err := r.loop.processJob(t.Context(), again); err != nil {
					t.Fatal(err)
				}
			}
			answer := r.owed()[job]
			wants(t, "record", answer.Record, []string{"finished before this change reached it: solo sotto i 400 €"}, []string{"solo diretti"})
			wants(t, "line", answer.Line, []string{"offer to do that part again with the change"}, nil)
		})
	}
}

// Its report is stored and not yet delivered: the worker has ended, and a stop leaves it to be told.
func TestAStopLeavesAReportThatIsOnItsWay(t *testing.T) {
	r := newJobRig(t)
	job := r.sendOut(r.conv, "uno", "due")
	claimed := r.claim(2)
	mend := r.noDelivery()
	if err := r.finish(claimed["uno"]); err != nil {
		t.Fatal(err)
	}
	mend()
	if states := r.states(job); !slices.Equal(states, []string{"queued", "running"}) || len(r.owed()) != 0 {
		t.Fatalf("before the stop: %v", states)
	}
	if stopped := r.stop(job); stopped != 1 || !slices.Equal(r.states(job), []string{"queued", "canceled"}) {
		t.Fatalf("stopped %d, workers %v; want the undelivered report left alone", stopped, r.states(job))
	}
	if _, err := r.correctAs(r.owner, r.conv, job, "late", "x"); err != nil || !slices.Equal(r.kept(job), []string{"", ""}) {
		t.Fatalf("a change to a job that has ended was kept: %q, %v", r.kept(job), err)
	}
	time.Sleep(5 * time.Millisecond)
	if err := r.loop.processJob(t.Context(), r.claim(1)["uno"]); err != nil {
		t.Fatal(err)
	}
	wants(t, "record", r.owed()[job].Record, []string{"ecco uno", "Asked: due\nOutcome: stopped"}, nil)
}

// Two changes from two devices, a stop and the workers' own writes, all at once: none waits for
// another for ever, and the job ends.
func TestCorrectionsAndAStopAtOnce(t *testing.T) {
	r := newJobRig(t)
	for range 8 {
		job := r.sendOut(r.conv, "uno", "due", "tre")
		claimed := r.claim(2)
		errs := make([]error, 4)
		var all sync.WaitGroup
		all.Go(func() { _, errs[0] = r.correctAs(r.owner, r.conv, job, "a"+job, "a") })
		all.Go(func() { _, errs[1] = r.correctAs(r.owner, r.conv, job, "b"+job, "b") })
		all.Go(func() { _, _, errs[2] = r.controls.StopJob(t.Context(), r.owner, r.conv, job) })
		all.Go(func() {
			for _, worker := range claimed {
				if err := r.finish(worker); err != nil && !errors.Is(err, documents.ErrIngestionJobLeaseLost) {
					errs[3] = err
				}
			}
		})
		all.Wait()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
		if states := r.states(job); slices.ContainsFunc(states, func(s string) bool { return s != "canceled" && s != "succeeded" }) {
			t.Fatalf("workers %v", states)
		}
	}
}
