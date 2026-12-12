package agui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/cron"
)

const schedTaskID = "11111111-1111-1111-1111-111111111111"

// scriptedSchedulerBoard is the shared SchedulerBoardProvider fake (used by BOTH the
// read-board tests in governance_api_test.go and the write-verb tests here): canned tasks +
// run history with recorded pagination args (proving the default limit/offset + that a
// non-UUID id never reaches the store), plus mutation scripting — the task GetTask returns,
// per-verb errors, and the id/params each verb was called with.
type scriptedSchedulerBoard struct {
	tasks       []cron.Task
	tasksErr    error
	runs        []cron.Run
	runsErr     error
	gotLimit    int
	gotOffset   int
	runsReached bool

	getTask     cron.Task
	getErr      error
	runErr      error
	cancelErr   error
	updateErr   error
	pauseErr    error
	resumeErr   error
	resumeNext  time.Time
	ranID       string
	pausedID    string
	resumedID   string
	cancelledID string
	updatedID   string
	updated     cron.UpdateTaskParams
}

func (b *scriptedSchedulerBoard) ListManageableTasks(context.Context) ([]cron.Task, error) {
	return b.tasks, b.tasksErr
}

func (b *scriptedSchedulerBoard) GetTask(context.Context, string) (cron.Task, error) {
	return b.getTask, b.getErr
}

func (b *scriptedSchedulerBoard) RunTaskNow(_ context.Context, id string) error {
	b.ranID = id
	return b.runErr
}

func (b *scriptedSchedulerBoard) PauseTask(_ context.Context, id string) error {
	b.pausedID = id
	return b.pauseErr
}

func (b *scriptedSchedulerBoard) ResumeTask(_ context.Context, id string, _ time.Time) (time.Time, error) {
	b.resumedID = id
	return b.resumeNext, b.resumeErr
}

func (b *scriptedSchedulerBoard) CancelTask(_ context.Context, id string) error {
	b.cancelledID = id
	return b.cancelErr
}

func (b *scriptedSchedulerBoard) UpdateTask(_ context.Context, id string, p cron.UpdateTaskParams) error {
	b.updatedID = id
	b.updated = p
	return b.updateErr
}

func (b *scriptedSchedulerBoard) ListRunsForTask(_ context.Context, _ string, limit, offset int) ([]cron.Run, error) {
	b.runsReached = true
	b.gotLimit = limit
	b.gotOffset = offset
	return b.runs, b.runsErr
}

// doGovBody issues a governance request with a body (the PATCH edit path doGov cannot cover).
func doGovBody(t *testing.T, s *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := withPrincipal(httptest.NewRequest(method, target, strings.NewReader(body)), govOperator)
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req)
	return rec
}

// The board has no approve verb: a message is approved from its draft card and an agent_job
// from its consent card. An older cockpit build that still posts it gets 404 or 405 and
// touches nothing.
func TestTheSchedulerHasNoApproveVerb(t *testing.T) {
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindMessage, Status: "pending_approval"}}
	rec := doGov(t, govServer(GovernanceProviders{Scheduler: board}), http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/approve")
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("approve = %d %s, want 404 or 405", rec.Code, rec.Body.String())
	}
	if board.ranID+board.pausedID+board.resumedID+board.cancelledID+board.updatedID != "" {
		t.Fatalf("approve reached the store: %+v", board)
	}
}

// fakeMessageCanceller records the drafts a message cancel declined.
type fakeMessageCanceller struct {
	declined []string
	err      error
}

func (f *fakeMessageCanceller) DeclineForTask(_ context.Context, ownerID, taskID string) error {
	f.declined = append(f.declined, ownerID+"/"+taskID)
	return f.err
}

// Decision 15: the board declines a message's draft before it cancels the task, and a failed
// decline cancels nothing.
func TestCancellingAMessageTaskOnTheBoardDeclinesItsDraft(t *testing.T) {
	canceller := &fakeMessageCanceller{}
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindMessage, Status: "active", IdentityID: "owner-1"}}
	s := govServer(GovernanceProviders{Scheduler: board})
	s.SetScheduledMessageCanceller(canceller)
	if rec := doGov(t, s, http.MethodDelete, "/api/governance/scheduler/"+schedTaskID); rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	if len(canceller.declined) != 1 || canceller.declined[0] != "owner-1/"+schedTaskID || board.cancelledID != schedTaskID {
		t.Fatalf("declined %v, cancelled %q", canceller.declined, board.cancelledID)
	}

	canceller.err = fmt.Errorf("database unavailable")
	board.cancelledID = ""
	if rec := doGov(t, s, http.MethodDelete, "/api/governance/scheduler/"+schedTaskID); rec.Code != http.StatusBadGateway || board.cancelledID != "" {
		t.Fatalf("failed decline: status %d, cancelled %q", rec.Code, board.cancelledID)
	}

	reminder := &fakeMessageCanceller{}
	board = &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindReminder, Status: "active"}}
	s = govServer(GovernanceProviders{Scheduler: board})
	s.SetScheduledMessageCanceller(reminder)
	if rec := doGov(t, s, http.MethodDelete, "/api/governance/scheduler/"+schedTaskID); rec.Code != http.StatusOK || len(reminder.declined) != 0 {
		t.Fatalf("reminder cancel: status %d, declined %v", rec.Code, reminder.declined)
	}
}

// Decision 14: once reviewed, a message is only ever cancelled.
func TestAMessageTaskCannotBeRunPausedOrEdited(t *testing.T) {
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindMessage, Status: "active"}}
	s := govServer(GovernanceProviders{Scheduler: board})
	const refusal = "a scheduled message cannot be run now or edited; cancel it and schedule a new one"
	if rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/run"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), refusal) {
		t.Fatalf("run: %d %s", rec.Code, rec.Body.String())
	}
	edit := `{"schedule_kind":"at","at":"2099-01-01T09:00:00Z","notify":"none"}`
	if rec := doGovBody(t, s, http.MethodPatch, "/api/governance/scheduler/"+schedTaskID, edit); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), refusal) {
		t.Fatalf("edit: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/pause"); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "this task cannot be paused") {
		t.Fatalf("pause: %d %s", rec.Code, rec.Body.String())
	}
	if board.ranID != "" || board.updatedID != "" || board.pausedID != "" {
		t.Fatalf("a refused change reached the store: run %q edit %q pause %q", board.ranID, board.updatedID, board.pausedID)
	}
}

// A system-seeded sweep is never operator-mutable: the guard returns 403 BEFORE any mutate.
func TestSchedulerRunSystemKindForbidden(t *testing.T) {
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindIdentityPurge, Status: "active"}}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/run")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if board.ranID != "" {
		t.Fatal("a system task must not reach RunTaskNow")
	}
}

func TestSchedulerRunNotFound(t *testing.T) {
	board := &scriptedSchedulerBoard{getErr: cron.ErrTaskNotFound}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/run")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestSchedulerRunBadUUID(t *testing.T) {
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindReminder}}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/not-a-uuid/run")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (non-uuid never reaches the store)", rec.Code)
	}
	if board.ranID != "" {
		t.Fatal("a non-uuid id must not reach RunTaskNow")
	}
}

func TestSchedulerRunNow(t *testing.T) {
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindAgentJob, Status: "active"}}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/run")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if board.ranID != schedTaskID {
		t.Fatalf("RunTaskNow id = %q, want %q", board.ranID, schedTaskID)
	}
}

func TestSchedulerCancel(t *testing.T) {
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindReminder, Status: "active"}}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGov(t, s, http.MethodDelete, "/api/governance/scheduler/"+schedTaskID)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if board.cancelledID != schedTaskID {
		t.Fatalf("CancelTask id = %q, want %q", board.cancelledID, schedTaskID)
	}
}

// A backup may be run or edited but never cancelled: 403 before the store is touched, in words
// that fit the object backup as well as the database one.
func TestSchedulerCancelBackupForbidden(t *testing.T) {
	for _, kind := range []cron.TaskKind{cron.KindBackupPostgres, cron.KindBackupObjects} {
		board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: kind, Status: "active"}}
		s := govServer(GovernanceProviders{Scheduler: board})
		rec := doGov(t, s, http.MethodDelete, "/api/governance/scheduler/"+schedTaskID)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "a backup cannot be cancelled") {
			t.Fatalf("%s: status = %d, want 403 naming a backup: %s", kind, rec.Code, rec.Body.String())
		}
		if board.cancelledID != "" {
			t.Fatalf("%s must not reach CancelTask", kind)
		}
	}
}

func TestSchedulerEditValid(t *testing.T) {
	board := &scriptedSchedulerBoard{getTask: cron.Task{
		Kind: cron.KindReminder, Status: "active", Payload: []byte(`{"text":"keep me"}`),
	}}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGovBody(t, s, http.MethodPatch, "/api/governance/scheduler/"+schedTaskID,
		`{"schedule_kind":"every","every_minutes":15,"notify":"whatsapp"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if board.updatedID != schedTaskID {
		t.Fatalf("UpdateTask id = %q, want %q", board.updatedID, schedTaskID)
	}
	if board.updated.Spec.EveryMinutes != 15 || board.updated.NotifyRoute != "whatsapp" {
		t.Fatalf("UpdateTask spec = %+v notify=%q, want every=15 notify=whatsapp", board.updated.Spec, board.updated.NotifyRoute)
	}
	// An omitted payload keeps the task's current one (schedule-only edit).
	if string(board.updated.Payload) != `{"text":"keep me"}` {
		t.Fatalf("omitted payload must keep current, got %s", board.updated.Payload)
	}
}

func TestSchedulerEditKeepsTheNextRunOfAnUnchangedInterval(t *testing.T) {
	stored := time.Now().Add(12 * time.Hour).UTC().Truncate(time.Second)
	for body, kept := range map[string]bool{
		`{"schedule_kind":"every","every_minutes":1440,"notify":"stdout","payload":{"text":"x","title":"Nome"}}`: true,
		`{"schedule_kind":"every","every_minutes":60,"notify":"stdout"}`:                                         false,
		`{"schedule_kind":"cron","cron":"0 9 * * *","notify":"stdout"}`:                                          false,
	} {
		board := &scriptedSchedulerBoard{getTask: cron.Task{
			Kind: cron.KindReminder, Status: "active", ScheduleKind: cron.KindEvery, EveryMinutes: 1440,
			NextRunAt: stored, Payload: []byte(`{"text":"x"}`),
		}}
		s := govServer(GovernanceProviders{Scheduler: board})
		rec := doGovBody(t, s, http.MethodPatch, "/api/governance/scheduler/"+schedTaskID, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200: %s", body, rec.Code, rec.Body.String())
		}
		if got := board.updated.NextRunAt.Equal(stored); got != kept {
			t.Errorf("%s: next run %s, stored %s, want kept=%v", body, board.updated.NextRunAt, stored, kept)
		}
	}
}

func TestSchedulerEditBadSchedule(t *testing.T) {
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindReminder, Status: "active"}}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGovBody(t, s, http.MethodPatch, "/api/governance/scheduler/"+schedTaskID,
		`{"schedule_kind":"cron","cron":"not a cron expr"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if board.updatedID != "" {
		t.Fatal("an invalid schedule must not reach UpdateTask")
	}
}

func TestSchedulerEditSystemKindForbidden(t *testing.T) {
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindSandboxReap, Status: "active"}}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGovBody(t, s, http.MethodPatch, "/api/governance/scheduler/"+schedTaskID,
		`{"schedule_kind":"every","every_minutes":15}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if board.updatedID != "" {
		t.Fatal("a system task must not reach UpdateTask")
	}
}

// An unwired scheduler provider answers the write verbs 503 (mirrors the read board).
func TestSchedulerMutateUnwired(t *testing.T) {
	s := govServer(GovernanceProviders{})
	rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/run")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestSchedulerPauseActiveTask(t *testing.T) {
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindAgentJob, Status: "active"}}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/pause")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"paused"`) {
		t.Fatalf("pause = %d %s, want 200 paused", rec.Code, rec.Body.String())
	}
	if board.pausedID != schedTaskID {
		t.Fatalf("PauseTask id = %q, want %q", board.pausedID, schedTaskID)
	}
}

func TestSchedulerPauseRefusesTheBackup(t *testing.T) {
	for _, kind := range []cron.TaskKind{cron.KindBackupPostgres, cron.KindBackupObjects} {
		board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: kind, Status: "active"}}
		s := govServer(GovernanceProviders{Scheduler: board})
		rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/pause")
		if rec.Code != http.StatusForbidden || board.pausedID != "" || !strings.Contains(rec.Body.String(), "this task cannot be paused") {
			t.Fatalf("pause %s = %d (store reached: %q): %s, want 403 and no store call", kind, rec.Code, board.pausedID, rec.Body.String())
		}
	}
}

func TestSchedulerPauseAndResumeRefuseASystemSweep(t *testing.T) {
	for _, verb := range []string{"pause", "resume"} {
		board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.TaskKind("retention_sweep"), Status: "active"}}
		s := govServer(GovernanceProviders{Scheduler: board})
		rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/"+verb)
		if rec.Code != http.StatusForbidden || board.pausedID != "" || board.resumedID != "" {
			t.Fatalf("%s system sweep = %d, want 403 and no store call", verb, rec.Code)
		}
	}
}

func TestSchedulerPauseOfATaskThatIsNotActiveConflicts(t *testing.T) {
	board := &scriptedSchedulerBoard{
		getTask:  cron.Task{Kind: cron.KindReminder, Status: "paused"},
		pauseErr: fmt.Errorf("pause: %w", cron.ErrTaskNotFound),
	}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/pause")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "not active") {
		t.Fatalf("pause of a paused task = %d %s, want 409 not active", rec.Code, rec.Body.String())
	}
}

func TestSchedulerResumeReportsTheNextFire(t *testing.T) {
	next := time.Date(2030, 1, 2, 9, 30, 0, 0, time.UTC)
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindReminder, Status: "paused"}, resumeNext: next}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/resume")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "2030-01-02T09:30:00Z") {
		t.Fatalf("resume = %d %s, want 200 with the next fire", rec.Code, rec.Body.String())
	}
	if board.resumedID != schedTaskID {
		t.Fatalf("ResumeTask id = %q, want %q", board.resumedID, schedTaskID)
	}
}

func TestSchedulerResumeConflicts(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"not paused", fmt.Errorf("resume: %w", cron.ErrTaskNotFound), "not paused"},
		{"one-shot in the past", fmt.Errorf("resume: %w", cron.ErrResumePastOneShot), "edit it to a new time"},
		{"paused for its consent", fmt.Errorf("resume: %w", cron.ErrResumeNeedsReapproval), "cannot be resumed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindReminder, Status: "paused"}, resumeErr: tc.err}
			s := govServer(GovernanceProviders{Scheduler: board})
			rec := doGov(t, s, http.MethodPost, "/api/governance/scheduler/"+schedTaskID+"/resume")
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("resume = %d %s, want 409 containing %q", rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
}

func TestSchedulerBoardCarriesWhyATaskIsPaused(t *testing.T) {
	board := &scriptedSchedulerBoard{tasks: []cron.Task{{
		ID: schedTaskID, Kind: cron.KindAgentJob, Status: "paused",
		PausedReason: cron.PausedByFailures, ConsecutiveFailures: 3,
	}}}
	s := govServer(GovernanceProviders{Scheduler: board})
	rec := doGov(t, s, http.MethodGet, "/api/governance/scheduler")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"PausedReason":"failures"`) || !strings.Contains(body, `"ConsecutiveFailures":3`) {
		t.Fatalf("board = %d %s, want the pause reason and the failure count", rec.Code, body)
	}
}

// fakeApprovalExpirer records the approvals a board cancel closes.
type fakeApprovalExpirer struct{ closed []string }

func (f *fakeApprovalExpirer) ExpireApprovalPause(_ context.Context, conversationID, taskID, _ string) (cron.PauseClosed, error) {
	f.closed = append(f.closed, conversationID+"/"+taskID)
	return cron.PauseClosedNow, nil
}

// Decision 36: cancelling a task that waits for approval closes its approval first.
func TestCancellingAPendingTaskOnTheBoardClosesItsApproval(t *testing.T) {
	expirer := &fakeApprovalExpirer{}
	board := &scriptedSchedulerBoard{getTask: cron.Task{Kind: cron.KindAgentJob, Status: "pending_approval", OriginConversationID: "conv-1", IdentityID: "owner"}}
	s := govServer(GovernanceProviders{Scheduler: board})
	s.SetApprovalPauseExpirer(expirer)
	if rec := doGov(t, s, http.MethodDelete, "/api/governance/scheduler/"+schedTaskID); rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	if len(expirer.closed) != 1 || expirer.closed[0] != "conv-1/"+schedTaskID || board.cancelledID != schedTaskID {
		t.Fatalf("closed %v, cancelled %q", expirer.closed, board.cancelledID)
	}
}
