//go:build db_integration

package cron

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/dbtest"
	"github.com/chetto1983/aura/internal/testenv"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func consentSubjects() []consent.Subject {
	return []consent.Subject{
		{Tool: "web_fetch", Domains: []string{"go.dev"}, Tried: true},
		{Tool: "calendar__send_email", Recipients: []string{"a@x.it"}, Tried: true},
		{Tool: "task", Action: "list"},
	}
}

func consentTaskParams(call string) CreateTaskParams {
	return CreateTaskParams{
		Kind:                 KindAgentJob,
		Spec:                 ScheduleSpec{Kind: KindCron, CronExpr: "30 7 * * *", TZ: "Europe/Rome"},
		Payload:              []byte(`{"goal":"[aura-misura] summarise go.dev"}`),
		NextRunAt:            time.Now().Add(time.Hour),
		NotifyRoute:          string(RouteNone),
		Status:               "active",
		IdentityID:           uuid.NewString(),
		OriginConversationID: uuid.NewString(),
		OriginToolCallID:     call,
		GrantedBy:            "operator-1",
	}
}

func consentCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func dropTaskAfter(t *testing.T, pool *pgxpool.Pool, call string) {
	t.Helper()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM aura.scheduler_tasks WHERE origin_tool_call_id = $1`, call)
	})
}

// readConsent reads a task's consent rows and event count in its owner's identity transaction.
func readConsent(t *testing.T, pool *pgxpool.Pool, identity, taskID string) ([]sqlc.ListTaskConsentRow, int) {
	t.Helper()
	var rows []sqlc.ListTaskConsentRow
	err := db.WithIdentityTx(consentCtx(t), pool, identity, func(q *sqlc.Queries) error {
		id, err := db.ParseUUID("task", taskID)
		if err != nil {
			return err
		}
		rows, err = q.ListTaskConsent(context.Background(), id)
		return err
	})
	if err != nil {
		t.Fatalf("read consent: %v", err)
	}
	return rows, countEvents(t, pool, identity, taskID)
}

func countEvents(t *testing.T, pool *pgxpool.Pool, identity, taskID string) int {
	t.Helper()
	tx, err := pool.Begin(consentCtx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := db.SetTxIdentity(consentCtx(t), tx, identity); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRow(consentCtx(t), `SELECT count(*) FROM aura.scheduler_task_consent_events
		WHERE task_id = $1 AND kind = 'granted' AND source = 'pause-token-1' AND actor = 'operator-1'`, taskID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// One subject the table refuses rolls back the task and the subjects written before it.
func TestCreateTaskWithConsentWritesAllOrNothing(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	call := "call-" + uuid.NewString()
	dropTaskAfter(t, pool, call)
	subjects := consentSubjects()
	subjects[1].Tool = strings.Repeat("x", 200)
	if _, err := s.CreateTaskWithConsent(consentCtx(t), consentTaskParams(call), subjects, "pause-token-1"); err == nil {
		t.Fatal("a consent the table refuses created the task")
	}
	var tasks int
	if err := pool.QueryRow(consentCtx(t), `SELECT count(*) FROM aura.scheduler_tasks WHERE origin_tool_call_id = $1`, call).Scan(&tasks); err != nil {
		t.Fatal(err)
	}
	if tasks != 0 {
		t.Fatalf("%d task rows survived a failed consent write, want 0", tasks)
	}
}

// A retried turn or a double press delivers the same accept twice, even at once: one task, one
// consent row and one granted event per subject, as the card showed them.
func TestAnAcceptDeliveredTwiceCreatesOneTask(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	call := "call-" + uuid.NewString()
	dropTaskAfter(t, pool, call)
	params := consentTaskParams(call)
	subjects := consentSubjects()

	var wg sync.WaitGroup
	ids := make([]string, 3)
	errs := make([]error, 3)
	for i := range ids {
		wg.Go(func() {
			task, err := s.CreateTaskWithConsent(consentCtx(t), params, subjects, "pause-token-1")
			ids[i], errs[i] = task.ID, err
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatalf("an accept delivered again failed: %v", err)
	}
	if ids[0] == "" || ids[1] != ids[0] || ids[2] != ids[0] {
		t.Fatalf("task ids = %v, want one task", ids)
	}
	again, err := s.CreateTaskWithConsent(consentCtx(t), params, subjects, "pause-token-1")
	if err != nil || again.ID != ids[0] || again.Status != "active" {
		t.Fatalf("a later delivery = %+v, %v; want the first task", again, err)
	}
	rows, events := readConsent(t, pool, params.IdentityID, ids[0])
	if len(rows) != len(subjects) || events != len(subjects) {
		t.Fatalf("%d consent rows and %d granted events, want %d of each", len(rows), events, len(subjects))
	}
	for _, want := range subjects {
		i := slices.IndexFunc(rows, func(r sqlc.ListTaskConsentRow) bool { return r.Tool == want.Tool && r.Action == want.Action })
		if i < 0 {
			t.Fatalf("subject %s %s was not stored", want.Tool, want.Action)
		}
		got := rows[i]
		if got.Tried != want.Tried || !slices.Equal(got.Recipients, want.Recipients) ||
			!slices.Equal(got.Domains, want.Domains) || got.DefinitionDigest.Valid {
			t.Errorf("stored %+v, want %+v", got, want)
		}
	}
	if foreign, _ := readConsent(t, pool, uuid.NewString(), ids[0]); len(foreign) != 0 {
		t.Fatalf("another identity reads %d consent rows, want 0", len(foreign))
	}
}

// A consent needs a uuid owner (the RLS of 0165), subjects, a source and its origin call.
func TestCreateTaskWithConsentRefusesAnIncompleteConsent(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	for name, mutate := range map[string]func(*CreateTaskParams, *[]consent.Subject, *string){
		"no subjects":      func(_ *CreateTaskParams, subjects *[]consent.Subject, _ *string) { *subjects = nil },
		"no source":        func(_ *CreateTaskParams, _ *[]consent.Subject, source *string) { *source = "" },
		"no origin call":   func(p *CreateTaskParams, _ *[]consent.Subject, _ *string) { p.OriginToolCallID = "" },
		"a non-uuid owner": func(p *CreateTaskParams, _ *[]consent.Subject, _ *string) { p.IdentityID = "local" },
	} {
		t.Run(name, func(t *testing.T) {
			call := "call-" + uuid.NewString()
			dropTaskAfter(t, pool, call)
			params, subjects, source := consentTaskParams(call), consentSubjects(), "pause-token-1"
			mutate(&params, &subjects, &source)
			if task, err := s.CreateTaskWithConsent(consentCtx(t), params, subjects, source); err == nil {
				t.Fatalf("created %+v", task)
			}
		})
	}
}

// The consent's audit log refuses UPDATE, DELETE and TRUNCATE even from its owner role, and still
// goes with its task when the task is deleted.
func TestConsentEventsAreAppendOnly(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	call := "call-" + uuid.NewString()
	dropTaskAfter(t, pool, call)
	params := consentTaskParams(call)
	task, err := s.CreateTaskWithConsent(consentCtx(t), params, consentSubjects(), "pause-token-1")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	owner, err := pgxpool.New(consentCtx(t), dbtest.MigrateURL(t, testenv.Require(t, "AURA_DB_MIGRATE_URL")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	for _, statement := range []string{
		`UPDATE aura.scheduler_task_consent_events SET actor = 'someone' WHERE task_id = $1`,
		`DELETE FROM aura.scheduler_task_consent_events WHERE task_id = $1`,
	} {
		for name, p := range map[string]*pgxpool.Pool{"aura_app": pool, "the owner": owner} {
			err := pgx.BeginFunc(consentCtx(t), p, func(tx pgx.Tx) error {
				if err := db.SetTxIdentity(consentCtx(t), tx, params.IdentityID); err != nil {
					return err
				}
				_, err := tx.Exec(consentCtx(t), statement, task.ID)
				return err
			})
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
				t.Errorf("%s as %s: err = %v, want insufficient_privilege", strings.Fields(statement)[0], name, err)
			}
		}
	}
	if _, err := owner.Exec(consentCtx(t), `TRUNCATE aura.scheduler_task_consent_events`); err == nil {
		t.Error("TRUNCATE as the owner succeeded")
	}
	if got := countEvents(t, pool, params.IdentityID, task.ID); got != len(consentSubjects()) {
		t.Fatalf("%d events left after the refused writes, want %d", got, len(consentSubjects()))
	}
	if _, err := pool.Exec(consentCtx(t), `DELETE FROM aura.scheduler_tasks WHERE id = $1`, task.ID); err != nil {
		t.Fatalf("deleting the task with its consent: %v", err)
	}
	var left int
	if err := owner.QueryRow(consentCtx(t), `SELECT count(*) FROM aura.scheduler_task_consent_events WHERE task_id = $1`, task.ID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d events outlived their task (%v), want 0", left, err)
	}
}
