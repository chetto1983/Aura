//go:build db_integration

package steer

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

func pushResult(t *testing.T, store *PostgresStore, owner, conv, job, key, body string) {
	t.Helper()
	if err := store.PushJobResult(t.Context(), JobResult{
		IdentityID: owner, ConversationID: conv, FanoutKey: job, DeliveryKey: key, Body: body,
	}); err != nil {
		t.Fatalf("PushJobResult(%s): %v", body, err)
	}
}

func settleJob(t *testing.T, pool *pgxpool.Pool, owner, conv, job string) bool {
	t.Helper()
	identity, err := db.ParseUUID("owner", owner)
	if err != nil {
		t.Fatal(err)
	}
	var took bool
	if err := db.WithIdentityTx(t.Context(), pool, owner, func(q *sqlc.Queries) error {
		var err error
		took, err = SettleJobTx(t.Context(), q, identity, conv, job)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return took
}

func setWorker(t *testing.T, pool *pgxpool.Pool, owner, job, worker, status string) {
	t.Helper()
	if err := db.WithIdentityTxRaw(t.Context(), pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `INSERT INTO aura.ingestion_jobs (job_type, status, idempotency_key, payload, identity_id)
			VALUES ('swarm_delegation', $2, $3, jsonb_build_object('fanout_key', $4::text), $1)
			ON CONFLICT (identity_id, job_type, idempotency_key) DO UPDATE SET status = EXCLUDED.status`, owner, status, worker, job)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRunningAnswerLeavesAJobsResult(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, conv := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384})
	pushResult(t, store, owner, conv, "f-a", "a1:terminal", "the report")
	if err := store.Push(conv, "cockpit", "and in red"); err != nil {
		t.Fatal(err)
	}
	if got := store.Drain(conv); len(got) != 1 || got[0].Text != "and in red" {
		t.Fatalf("a running answer drained %+v, want the person's words alone", got)
	}
	if got, err := store.JobResults(t.Context(), owner, conv, "f-a"); err != nil || len(got) != 1 || got[0] != "the report" {
		t.Fatalf("results = %v, %v, want the report still there", got, err)
	}
}

func TestEndedJobsWaitForEveryWorkerAndSettleOnce(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, conv := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384})
	setWorker(t, pool, owner, "f-a", "a1", "succeeded")
	pushResult(t, store, owner, conv, "f-a", "a1:terminal", "a")
	setWorker(t, pool, owner, "f-b", "b1", "succeeded")
	pushResult(t, store, owner, conv, "f-b", "b1:terminal", "b")
	for _, unfinished := range []string{"queued", "running", "awaiting_input"} {
		setWorker(t, pool, owner, "f-b", "b2", unfinished)
		if jobs, err := store.EndedJobs(t.Context(), owner, 10); err != nil || len(jobs) != 1 || jobs[0] != (EndedJob{conv, "f-a"}) {
			t.Fatalf("with a worker %s the ended jobs are %v, %v, want f-a alone", unfinished, jobs, err)
		}
	}
	setWorker(t, pool, owner, "f-b", "b2", "dead_letter")
	if jobs, err := store.EndedJobs(t.Context(), owner, 10); err != nil || len(jobs) != 2 || jobs[0].FanoutKey != "f-a" {
		t.Fatalf("ended jobs = %v, %v, want f-a then f-b", jobs, err)
	}
	if !settleJob(t, pool, owner, conv, "f-a") || settleJob(t, pool, owner, conv, "f-a") {
		t.Fatal("want the first settle to take the job's results and the second to take nothing")
	}
	if jobs, err := store.EndedJobs(t.Context(), owner, 10); err != nil || len(jobs) != 1 || jobs[0].FanoutKey != "f-b" {
		t.Fatalf("after settling f-a the ended jobs are %v, %v, want f-b", jobs, err)
	}
}

// Forty workers of one job take the places of twenty jobs behind them when the list counts reports.
func TestEndedJobsCountsJobsNotReports(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, conv := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 2, MaxBytes: 16384})
	for i := range 40 {
		pushResult(t, store, owner, conv, "f-many", fmt.Sprintf("m%d:terminal", i), "part")
	}
	pushResult(t, store, owner, conv, "f-next", "n1:terminal", "next")
	if jobs, err := store.EndedJobs(t.Context(), owner, 2); err != nil || len(jobs) != 2 {
		t.Fatalf("ended jobs = %v, %v, want both", jobs, err)
	}
	if err := store.Push(conv, "cockpit", "still there?"); err != nil {
		t.Fatalf("waiting results refused the person's steer: %v", err)
	}
}

func TestAJobResultHasNoSizeNoExpiryAndNoSecondCopy(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, conv := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 1, MaxBytes: 16, SteerTTL: time.Millisecond})
	long := strings.Repeat("è lungo ", 4000)
	pushResult(t, store, owner, conv, "f-a", "a1:terminal", long)
	pushResult(t, store, owner, conv, "f-a", "a1:terminal", "a second copy")
	var expires pgtype.Timestamptz
	if err := pool.QueryRow(t.Context(), `SELECT expires_at FROM aura.steer_queue WHERE conversation_id = $1`, conv).Scan(&expires); err != nil || expires.Valid {
		t.Fatalf("expires_at = %v, %v, want none", expires, err)
	}
	if got, err := store.JobResults(t.Context(), owner, conv, "f-a"); err != nil || len(got) != 1 || got[0] != long {
		t.Fatalf("%d results, %v, want the first one whole", len(got), err)
	}
}

// The chat is a column without a foreign key: a deleted chat keeps its job's result, for the wake to
// decide about.
func TestAJobResultOutlivesItsChat(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, _ := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{})
	const gone = "00000000-0000-4000-8000-00000000dead"
	pushResult(t, store, owner, gone, "f-a", "a1:terminal", "report")
	if jobs, err := store.EndedJobs(t.Context(), owner, 10); err != nil || len(jobs) != 1 || jobs[0].ConversationID != gone {
		t.Fatalf("ended jobs = %v, %v", jobs, err)
	}
}

func TestAnotherPersonsJobIsNotRead(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, conv := seedIdentityAndConversation(t, pool)
	other, _ := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{})
	pushResult(t, store, owner, conv, "f-a", "a1:terminal", "private")
	if jobs, err := store.EndedJobs(t.Context(), other, 10); err != nil || len(jobs) != 0 {
		t.Fatalf("another person's jobs = %v, %v", jobs, err)
	}
	if got, err := store.JobResults(t.Context(), other, conv, "f-a"); err != nil || len(got) != 0 {
		t.Fatalf("another person's results = %v, %v", got, err)
	}
	if settleJob(t, pool, other, conv, "f-a") {
		t.Fatal("another person settled the job")
	}
}
