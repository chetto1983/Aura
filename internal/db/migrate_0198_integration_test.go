//go:build db_integration

package db

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const ingestionJobsChannel = "aura_ingestion_jobs"

// 0198 notifies aura_ingestion_jobs with the owning identity when a job is created, when its
// status changes and when a worker's pause is answered; a heartbeat, a pause answered for a
// turn, and a transaction rolled back send nothing. Down leaves nothing that notifies.
//
// Notifications of different transactions arrive in commit order (NOTIFY, "Description"), so
// each "nothing" is proved by a sentinel job created for another identity after the write: the
// next notification is the sentinel's, or the write notified.
func TestMigrate0198NotifiesTheJobsChannelFromTriggers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0198_jobs_notify")
	migrateToVersion(t, ctx, migrateURL, admin, 198)
	person, sentinel := uuid.NewString(), uuid.NewString()
	for _, id := range []string{person, sentinel} {
		if _, err := admin.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user')`, id, "jobs-notify-"+id); err != nil {
			t.Fatal(err)
		}
	}
	notified := listenForJobs(t, ctx, admin)
	newJob := func(q interface {
		QueryRow(context.Context, string, ...any) pgx.Row
	}, identityID string) string {
		t.Helper()
		var id string
		if err := q.QueryRow(ctx, `INSERT INTO aura.ingestion_jobs (identity_id, job_type, status, idempotency_key, payload)
VALUES ($1, 'swarm_delegation', 'queued', $2, '{"fanout_key": "f-0198"}') RETURNING id`, identityID, uuid.NewString()).Scan(&id); err != nil {
			t.Fatalf("create a job: %v", err)
		}
		return id
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	next := func(want, what string) {
		t.Helper()
		select {
		case got := <-notified:
			if got != want {
				t.Fatalf("%s: notified %q, want %q", what, got, want)
			}
		case <-ctx.Done():
			t.Fatalf("%s: no notification", what)
		}
	}
	nothing := func(what string) {
		t.Helper()
		newJob(admin, sentinel)
		next(sentinel, what+" notified")
	}

	job := newJob(admin, person)
	next(person, "a job created")
	exec(`UPDATE aura.ingestion_jobs SET locked_until = now(), updated_at = now() WHERE id = $1`, job)
	exec(`UPDATE aura.ingestion_jobs SET status = status, updated_at = now() WHERE id = $1`, job)
	nothing("a heartbeat")
	exec(`UPDATE aura.ingestion_jobs SET status = 'running', locked_by = 'w', locked_until = now() + interval '1 minute' WHERE id = $1`, job)
	next(person, "a status changed")

	err := pgx.BeginFunc(ctx, admin, func(tx pgx.Tx) error {
		newJob(tx, person)
		newJob(tx, person)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	next(person, "two jobs of one transaction")
	nothing("the second job of the same transaction")
	err = pgx.BeginFunc(ctx, admin, func(tx pgx.Tx) error {
		newJob(tx, person)
		return errors.New("roll back")
	})
	if err == nil {
		t.Fatal("the transaction committed")
	}
	nothing("a job rolled back")

	conversation := uuid.NewString()
	exec(`INSERT INTO aura.conversations (id, identity_id) VALUES ($1, $2)`, conversation, person)
	pause := func(worker any) string {
		t.Helper()
		token := uuid.NewString()
		exec(`INSERT INTO aura.paused_states (token, conversation_id, kind, question, tool_call_id, identity_id, owning_worker_id)
VALUES ($1, $2, 'clarification', 'Lunch on Friday?', 'call-0198', $3, $4)`, token, conversation, person, worker)
		return token
	}
	answer := func(token string) {
		t.Helper()
		exec(`UPDATE aura.paused_states SET resumed_at = now() WHERE token = $1`, token)
	}
	answer(pause(nil))
	nothing("a turn's pause answered")
	workerPause := pause(job)
	nothing("a worker's pause opened")
	answer(workerPause)
	next(person, "a worker's pause answered")
	answer(workerPause)
	nothing("a worker's pause answered again")

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down: %v", err)
	}
	newJob(admin, person)
	if n := count(t, ctx, admin, `SELECT count(*) FROM pg_proc WHERE proname = 'notify_ingestion_jobs'`); n != 0 {
		t.Errorf("%d notify functions survived the down", n)
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again: %v", err)
	}
	newJob(admin, sentinel)
	next(sentinel, "a job created after the down")
}

// listenForJobs returns the payloads notified on the jobs channel, once the listener listens.
func listenForJobs(t *testing.T, ctx context.Context, pool *pgxpool.Pool) <-chan string {
	t.Helper()
	notified := make(chan string, 16)
	ready := make(chan struct{})
	listenCtx, stop := context.WithCancel(ctx)
	stopped := make(chan error, 1)
	go func() {
		stopped <- Listen(listenCtx, pool, []string{ingestionJobsChannel}, sync.OnceFunc(func() { close(ready) }), func(_, payload string) {
			notified <- payload
		})
	}()
	t.Cleanup(func() {
		stop()
		if err := <-stopped; !errors.Is(err, context.Canceled) {
			t.Errorf("Listen returned %v, want context.Canceled", err)
		}
	})
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("the listener never listened")
	}
	return notified
}
