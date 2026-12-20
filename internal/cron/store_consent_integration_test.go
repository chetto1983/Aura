//go:build db_integration

package cron

import (
	"cmp"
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
		{Tool: "memory_forget"},
		{Tool: "mail__send_message", Recipients: []string{"a@x.it"}},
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

// dropTaskAfter deletes the task at cleanup and fails the test if the delete is refused: the
// cascade through its consent rows and its append-only events must go through.
func dropTaskAfter(t *testing.T, pool *pgxpool.Pool, call string) {
	t.Helper()
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM aura.scheduler_tasks WHERE origin_tool_call_id = $1`, call); err != nil {
			t.Errorf("delete task of %s: %v", call, err)
		}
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
		if !slices.Equal(got.Recipients, want.Recipients) {
			t.Errorf("stored %+v, want %+v", got, want)
		}
	}
	if foreign, _ := readConsent(t, pool, uuid.NewString(), ids[0]); len(foreign) != 0 {
		t.Fatalf("another identity reads %d consent rows, want 0", len(foreign))
	}
}

// A consent needs a uuid owner (the RLS of 0165), a source and its origin call.
func TestCreateTaskWithConsentRefusesAnIncompleteConsent(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	for name, mutate := range map[string]func(*CreateTaskParams, *[]consent.Subject, *string){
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

// A task whose runs take no destructive action is created with an empty consent: active, with no
// consent row but one `granted` event with no tool, so the accepted card leaves a row in the log,
// and its runs then load an empty consent.
func TestATaskWithNoDestructiveActionHasAnEmptyConsent(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	call := "call-" + uuid.NewString()
	dropTaskAfter(t, pool, call)
	params := consentTaskParams(call)
	task, err := s.CreateTaskWithConsent(consentCtx(t), params, []consent.Subject{}, "pause-token-1")
	if err != nil || task.ID == "" || task.Status != "active" {
		t.Fatalf("CreateTaskWithConsent = %+v, %v; want an active task", task, err)
	}
	if rows, events := readConsent(t, pool, params.IdentityID, task.ID); len(rows) != 0 || events != 1 {
		t.Fatalf("%d consent rows and %d granted events, want none and one", len(rows), events)
	}
	subjects, err := s.TaskConsent(consentCtx(t), task.ID)
	if err != nil || len(subjects) != 0 {
		t.Fatalf("TaskConsent = %+v, %v; want an empty consent", subjects, err)
	}
	var bare int
	err = pgx.BeginFunc(consentCtx(t), pool, func(tx pgx.Tx) error {
		if err := db.SetTxIdentity(consentCtx(t), tx, params.IdentityID); err != nil {
			return err
		}
		return tx.QueryRow(consentCtx(t), `SELECT count(*) FROM aura.scheduler_task_consent_events
			WHERE task_id = $1 AND kind = 'granted' AND tool = '' AND action = '' AND recipients IS NULL
			AND run_id IS NULL AND code IS NULL`, task.ID).Scan(&bare)
	})
	if err != nil || bare != 1 {
		t.Fatalf("subject-less granted events = %d, %v; want exactly one", bare, err)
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

// A run reads its task's consent as aura_app, in the task owner's identity: the round trip keeps
// every subject as the card granted it, a task with no rows reads an empty consent, and a task no
// identity owns is an error, never an empty read.
func TestTaskConsentReadsInTheOwnersIdentity(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	call := "call-" + uuid.NewString()
	dropTaskAfter(t, pool, call)
	task, err := s.CreateTaskWithConsent(consentCtx(t), consentTaskParams(call), consentSubjects(), "pause-token-1")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := s.TaskConsent(consentCtx(t), task.ID)
	if err != nil || len(got) != len(consentSubjects()) {
		t.Fatalf("TaskConsent = %+v, %v; want the three subjects", got, err)
	}
	for _, want := range consentSubjects() {
		i := slices.IndexFunc(got, func(s consent.Subject) bool { return s.Tool == want.Tool && s.Action == want.Action })
		if i < 0 || !slices.Equal(got[i].Recipients, want.Recipients) {
			t.Errorf("subject %s %s read back as %+v", want.Tool, want.Action, got)
		}
	}

	bare := "call-" + uuid.NewString()
	dropTaskAfter(t, pool, bare)
	empty, err := s.CreateTask(consentCtx(t), consentTaskParams(bare))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.TaskConsent(consentCtx(t), empty.ID); err != nil || len(got) != 0 {
		t.Fatalf("TaskConsent of a task with no consent = %+v, %v; want empty", got, err)
	}

	local := "call-" + uuid.NewString()
	dropTaskAfter(t, pool, local)
	params := consentTaskParams(local)
	params.IdentityID = "local"
	unowned, err := s.CreateTask(consentCtx(t), params)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.TaskConsent(consentCtx(t), unowned.ID); err == nil {
		t.Fatalf("TaskConsent of a task no identity owns = %+v, want an error", got)
	}
	if _, err := s.TaskConsent(consentCtx(t), uuid.NewString()); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("TaskConsent of a missing task = %v, want ErrTaskNotFound", err)
	}
}

// A run's refusals land in its task's consent log, named by the run, in the owner's identity.
func TestRecordConsentEventsWritesTheRunsRefusals(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	call := "call-" + uuid.NewString()
	dropTaskAfter(t, pool, call)
	params := consentTaskParams(call)
	task, err := s.CreateTaskWithConsent(consentCtx(t), params, consentSubjects(), "pause-token-1")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	runID := uuid.NewString()
	if _, err := pool.Exec(consentCtx(t), `INSERT INTO aura.agent_job_runs (id, task_id, status, identity_id, task_kind) SELECT $1::uuid, id, 'running', identity_id, kind FROM aura.scheduler_tasks WHERE id = $2`, runID, task.ID); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	refused := []ConsentEvent{
		{Kind: ConsentRefused, Tool: "calendar__list_events"},
		{Kind: ConsentRefused, Tool: "task", Action: "cancel"},
	}
	if err := s.RecordConsentEvents(consentCtx(t), task.ID, runID, refused); err != nil {
		t.Fatalf("RecordConsentEvents: %v", err)
	}
	if err := s.RecordConsentEvents(consentCtx(t), task.ID, runID, nil); err != nil {
		t.Fatalf("no events: %v", err)
	}
	var rows [][2]string
	err = pgx.BeginFunc(consentCtx(t), pool, func(tx pgx.Tx) error {
		if err := db.SetTxIdentity(consentCtx(t), tx, params.IdentityID); err != nil {
			return err
		}
		found, err := tx.Query(consentCtx(t), `SELECT tool, action FROM aura.scheduler_task_consent_events
			WHERE task_id = $1 AND kind = 'refused' AND run_id = $2 AND source = 'run' AND actor = 'run' ORDER BY at, tool`, task.ID, runID)
		if err != nil {
			return err
		}
		defer found.Close()
		for found.Next() {
			var row [2]string
			if err := found.Scan(&row[0], &row[1]); err != nil {
				return err
			}
			rows = append(rows, row)
		}
		return found.Err()
	})
	if err != nil || len(rows) != 2 {
		t.Fatalf("refused events = %v, %v; want the run's two", rows, err)
	}
	if err := s.RecordConsentEvents(consentCtx(t), task.ID, "not-a-run", refused); err == nil {
		t.Fatal("an event with no run id was recorded")
	}
}

// A refused event's code and recipients come back as the run wrote them: values with
// the characters an array literal quotes stay whole, nil is NULL, empty is an empty array, never
// NULL, and a recipient refusal that named nobody still carries its code.
func TestARefusedEventRoundTripsItsRecipients(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	call := "call-" + uuid.NewString()
	dropTaskAfter(t, pool, call)
	params := consentTaskParams(call)
	task, err := s.CreateTaskWithConsent(consentCtx(t), params, consentSubjects(), "pause-token-1")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	runID := uuid.NewString()
	if _, err := pool.Exec(consentCtx(t), `INSERT INTO aura.agent_job_runs (id, task_id, status, identity_id, task_kind) SELECT $1::uuid, id, 'running', identity_id, kind FROM aura.scheduler_tasks WHERE id = $2`, runID, task.ID); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	refused := []ConsentEvent{
		{Kind: ConsentRefused, Code: "recipient", Tool: "a_send", Recipients: []string{"393331234567", `a"b@x.it`, "{c}@x.it", "d,e@x.it", "NULL", "ü@x.it"}},
		{Kind: ConsentRefused, Code: "outside_consent", Tool: "b_delete"},
		{Kind: ConsentRefused, Code: "recipient", Tool: "c_nil"},
		{Kind: ConsentRefused, Tool: "d_empty", Recipients: []string{}},
	}
	if err := s.RecordConsentEvents(consentCtx(t), task.ID, runID, refused); err != nil {
		t.Fatalf("RecordConsentEvents: %v", err)
	}
	type row struct {
		tool, code      string
		recipients      []string
		recipientsNull  bool
		recipientsCount int
	}
	var got []row
	err = pgx.BeginFunc(consentCtx(t), pool, func(tx pgx.Tx) error {
		if err := db.SetTxIdentity(consentCtx(t), tx, params.IdentityID); err != nil {
			return err
		}
		found, err := tx.Query(consentCtx(t), `SELECT tool, COALESCE(code, '<null>'), recipients, recipients IS NULL, COALESCE(cardinality(recipients), -1)
			FROM aura.scheduler_task_consent_events WHERE task_id = $1 AND run_id = $2 ORDER BY tool`, task.ID, runID)
		if err != nil {
			return err
		}
		defer found.Close()
		for found.Next() {
			var r row
			if err := found.Scan(&r.tool, &r.code, &r.recipients, &r.recipientsNull, &r.recipientsCount); err != nil {
				return err
			}
			got = append(got, r)
		}
		return found.Err()
	})
	if err != nil || len(got) != len(refused) {
		t.Fatalf("refused events = %+v, %v; want %d", got, err, len(refused))
	}
	for i, want := range refused {
		r := got[i]
		if r.tool != want.Tool || !slices.Equal(r.recipients, want.Recipients) {
			t.Errorf("%s: read back %q, want %q", want.Tool, r.recipients, want.Recipients)
		}
		if wantCode := cmp.Or(want.Code, "<null>"); r.code != wantCode {
			t.Errorf("%s: code %q, want %q", want.Tool, r.code, wantCode)
		}
		if r.recipientsNull != (want.Recipients == nil) {
			t.Errorf("%s: NULL recipients %v; want NULL exactly where the run wrote nil", want.Tool, r.recipientsNull)
		}
		if want.Recipients != nil && r.recipientsCount != len(want.Recipients) {
			t.Errorf("%s: cardinality %d, want %d", want.Tool, r.recipientsCount, len(want.Recipients))
		}
	}
	if got[2].recipients != nil {
		t.Errorf("nil read back as %#v, want nil", got[2].recipients)
	}
	bogus := []ConsentEvent{{Kind: ConsentRefused, Code: "recipient"}, {Kind: ConsentRefused, Code: "refused", Tool: "x"}}
	var pgErr *pgconn.PgError
	if err := s.RecordConsentEvents(consentCtx(t), task.ID, runID, bogus); !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Errorf("a refusal code the table does not know: error %v, want the CHECK violation 23514", err)
	}
}
