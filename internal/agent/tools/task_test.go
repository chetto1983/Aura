package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTaskStore records calls so the action tests assert routing without a DB.
type fakeTaskStore struct {
	created   CreateTaskInput
	createErr error
	createID  string
	listRows  []ScheduledTask
	listErr   error
	// targets are the rows CancelTarget reads, by id; an unknown id reads as a task with no origin.
	targets   map[string]ScheduledTask
	targetErr error
	cancelled string
	cancels   int
	cancelErr error
	ranNow    string
	runNowErr error
	paused    string
	pauseErr  error
	resumed   string
	resumeAt  time.Time
	resumeErr error
	runs      []TaskRun
	runsID    string
	runsLimit int
}

func (f *fakeTaskStore) CreateScheduledTask(_ context.Context, in CreateTaskInput) (ScheduledTask, error) {
	f.created = in
	if f.createErr != nil {
		return ScheduledTask{}, f.createErr
	}
	id := f.createID
	if id == "" {
		id = "task-1"
	}
	return ScheduledTask{ID: id, Kind: in.Kind, ScheduleKind: in.ScheduleKind, Status: in.Status, NextRunAt: in.NextRunAt}, nil
}
func (f *fakeTaskStore) ListScheduledTasks(context.Context) ([]ScheduledTask, error) {
	return f.listRows, f.listErr
}
func (f *fakeTaskStore) CancelTarget(_ context.Context, id string) (ScheduledTask, error) {
	if task, ok := f.targets[id]; ok {
		return task, f.targetErr
	}
	return ScheduledTask{ID: id, Kind: "reminder", ScheduleKind: "at", Status: "active"}, f.targetErr
}
func (f *fakeTaskStore) CancelScheduledTask(_ context.Context, id string) error {
	f.cancelled = id
	f.cancels++
	return f.cancelErr
}
func (f *fakeTaskStore) RunScheduledTaskNow(_ context.Context, id string) error {
	f.ranNow = id
	return f.runNowErr
}
func (f *fakeTaskStore) ListTaskRuns(_ context.Context, id string, limit int) ([]TaskRun, error) {
	f.runsID, f.runsLimit = id, limit
	return f.runs, nil
}
func (f *fakeTaskStore) PauseScheduledTask(_ context.Context, id string) error {
	f.paused = id
	return f.pauseErr
}
func (f *fakeTaskStore) ResumeScheduledTask(_ context.Context, id string) (time.Time, error) {
	f.resumed = id
	return f.resumeAt, f.resumeErr
}

// TestTaskSchema is the load-bearing D-10 gate (nanobot regression #3113): the
// task tool's Parameters root must have required==["action"] EXACTLY and carry NO
// root-level oneOf/anyOf/enum, so the schema never 400s an OpenAI-compat provider.
func TestTaskSchema(t *testing.T) {
	spec := (&TaskTool{}).Spec()

	if spec.Name != "task" {
		t.Errorf("Name = %q, want %q", spec.Name, "task")
	}

	var root map[string]json.RawMessage
	if err := json.Unmarshal(spec.Parameters, &root); err != nil {
		t.Fatalf("Parameters is not a JSON object: %v", err)
	}

	// required must be exactly ["action"].
	var required []string
	if err := json.Unmarshal(root["required"], &required); err != nil {
		t.Fatalf("required is not a string array: %v", err)
	}
	if len(required) != 1 || required[0] != "action" {
		t.Fatalf("root required = %v, want exactly [\"action\"] (D-10)", required)
	}

	// No root-level oneOf/anyOf/enum (any of these break OpenAI-wire).
	for _, banned := range []string{"oneOf", "anyOf", "enum"} {
		if _, present := root[banned]; present {
			t.Errorf("root schema must NOT contain %q (breaks DeepSeek/OpenAI-compat, D-10)", banned)
		}
	}

	var props map[string]json.RawMessage
	if err := json.Unmarshal(root["properties"], &props); err != nil {
		t.Fatalf("properties is not an object: %v", err)
	}
	var action struct {
		Enum []string `json:"enum"`
	}
	if err := json.Unmarshal(props["action"], &action); err != nil {
		t.Fatalf("action property is not an object: %v", err)
	}
	wantActions := []string{"schedule", "list", "cancel", "run_now", "pause", "resume", "history"}
	if len(action.Enum) != len(wantActions) {
		t.Fatalf("action enum = %v, want %v", action.Enum, wantActions)
	}
	for i := range wantActions {
		if action.Enum[i] != wantActions[i] {
			t.Fatalf("action enum = %v, want %v", action.Enum, wantActions)
		}
	}
}

func TestTaskScheduleCronGoesActive(t *testing.T) {
	store := &fakeTaskStore{createID: "abc"}
	tool := &TaskTool{Store: store}

	args := json.RawMessage(`{"action":"schedule","schedule_kind":"cron","cron":"30 9 * * 1-5","kind":"reminder","payload":{"text":"standup"},"notify":"stdout"}`)
	res, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("schedule cron: %v", err)
	}
	if store.created.Status != "active" {
		t.Errorf("a benign reminder must be active, got status %q", store.created.Status)
	}
	if store.created.CronExpr != "30 9 * * 1-5" {
		t.Errorf("CronExpr not persisted: %q", store.created.CronExpr)
	}
	if store.created.NextRunAt.IsZero() {
		t.Error("NextRunAt must be computed for a cron schedule")
	}
	if store.created.NotifyRoute != "stdout" {
		t.Errorf("NotifyRoute = %q, want explicit stdout", store.created.NotifyRoute)
	}
	if !strings.Contains(res.Preview, "abc") {
		t.Errorf("preview should name the created id, got %q", res.Preview)
	}
}

func TestTaskScheduleMissingNotifyRequiresChoiceBeforePersist(t *testing.T) {
	store := &fakeTaskStore{}
	tool := &TaskTool{Store: store}

	res, err := tool.Execute(context.Background(), json.RawMessage(`{"action":"schedule","schedule_kind":"every","every_minutes":10,"kind":"reminder","payload":{"text":"standup"}}`))
	if err != nil {
		t.Fatalf("schedule without notify: %v", err)
	}
	if store.created.Kind != "" {
		t.Fatal("missing notify must persist nothing before the operator chooses")
	}
	var got struct {
		Status  string `json:"status"`
		Options []struct {
			Label string `json:"label"`
			Value string `json:"value"`
		} `json:"options"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(res.Preview), &got); err != nil {
		t.Fatalf("choice directive is not JSON: %v; preview=%q", err, res.Preview)
	}
	if got.Status != "delivery_choice_required" || len(got.Options) != 5 {
		t.Fatalf("directive = status %q options %d, want delivery_choice_required/5", got.Status, len(got.Options))
	}
	want := map[string]string{"No notification": "none", "This conversation": "stdout", "Telegram": "telegram", "WhatsApp": "whatsapp", "Email": "email"}
	for _, option := range got.Options {
		if want[option.Label] != option.Value {
			t.Errorf("option %q=%q is not in %v", option.Label, option.Value, want)
		}
		delete(want, option.Label)
	}
	if len(want) != 0 {
		t.Errorf("missing options: %v", want)
	}
	for _, needle := range []string{"ask_user", "kind=\"choice\"", "No task was created"} {
		if !strings.Contains(got.Message, needle) {
			t.Errorf("directive message missing %q: %q", needle, got.Message)
		}
	}
}

func TestTaskScheduleDestructivePayloadGated(t *testing.T) {
	store := &fakeTaskStore{}
	tool := &TaskTool{Store: store}

	// An agent_job whose payload matches a destructive keyword jumps to Destructive,
	// so scoring.GateRecommended routes it to pending_approval (T-10-12 / D-27).
	args := json.RawMessage(`{"action":"schedule","schedule_kind":"every","every_minutes":10,"kind":"agent_job","payload":{"goal":"drop the staging database"},"notify":"stdout"}`)
	res, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("schedule destructive: %v", err)
	}
	if store.created.Status != "pending_approval" {
		t.Fatalf("destructive payload must be pending_approval, got %q", store.created.Status)
	}
	if !strings.Contains(res.Preview, "approval") {
		t.Errorf("preview must mention approval, got %q", res.Preview)
	}
}

// TestTaskScheduleApprovalDirective: with nobody in the chat (the agent parks the call in-turn
// otherwise), a gated task waits pending_approval and the tool says so. It no longer hands the
// model an ask_user relay: the host owns the question (spec 2026-11-05 Part 3, item 4).
func TestTaskScheduleApprovalDirective(t *testing.T) {
	const fullID = "019f9349-e0e5-77cc-9639-804bcf88b968" // a real 36-char UUID
	store := &fakeTaskStore{createID: fullID}
	tool := &TaskTool{Store: store}

	// Every agent_job is gated to pending_approval (AG-016), independent of risk.
	args := json.RawMessage(`{"action":"schedule","schedule_kind":"cron","cron":"30 9 * * *","kind":"agent_job","payload":{"goal":"summarize the news"},"notify":"telegram"}`)
	res, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("schedule agent_job: %v", err)
	}
	if store.created.Status != "pending_approval" || store.created.NotifyRoute != "telegram" {
		t.Fatalf("created %+v, want pending_approval on telegram", store.created)
	}
	if !strings.HasPrefix(res.Preview, "scheduled task "+fullID+" (kind=agent_job, ") ||
		!strings.Contains(res.Preview, "status=pending_approval). It needs the operator's approval and will not fire until they approve it; they are reminded on their channel. Do not call ask_user for it.") {
		t.Fatalf("preview = %q", res.Preview)
	}
	for _, gone := range []string{"resume_context", "Call ask_user"} {
		if strings.Contains(res.Preview, gone) {
			t.Errorf("preview still holds %q", gone)
		}
	}
}

func TestTaskScheduleInvalidCronRejectedBeforePersist(t *testing.T) {
	store := &fakeTaskStore{}
	tool := &TaskTool{Store: store}

	args := json.RawMessage(`{"action":"schedule","schedule_kind":"cron","cron":"not a cron","kind":"reminder","notify":"stdout"}`)
	if _, err := tool.Execute(context.Background(), args); err == nil {
		t.Fatal("an invalid cron expression must be rejected (gronx.IsValid, T-10-14)")
	}
	if store.created.Kind != "" {
		t.Error("nothing must be persisted when the cron expr is invalid (validate-before-persist)")
	}
}

func TestTaskList(t *testing.T) {
	store := &fakeTaskStore{listRows: []ScheduledTask{
		{ID: "t1", Kind: "reminder", ScheduleKind: "cron", Status: "active", NextRunAt: time.Date(2030, 1, 1, 9, 30, 0, 0, time.UTC), Payload: `{"text":"renew passport"}`, NotifyRoute: "telegram"},
		{ID: "t2", Kind: "agent_job", ScheduleKind: "every", Status: "pending_approval", Payload: `{"goal":"review stale preferences"}`},
		// active with a zero (NULL) next_run_at → unschedulable (WR-01).
		{ID: "t3", Kind: "reminder", ScheduleKind: "at", Status: "active"},
	}}
	tool := &TaskTool{Store: store}

	res, err := tool.Execute(context.Background(), json.RawMessage(`{"action":"list"}`))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(res.Preview, "t1") || !strings.Contains(res.Preview, "t2") {
		t.Errorf("list must render both tasks, got %q", res.Preview)
	}
	if !strings.Contains(res.Preview, "[awaiting approval]") {
		t.Errorf("list must flag the pending_approval row, got %q", res.Preview)
	}
	if !strings.Contains(res.Preview, "[unschedulable]") {
		t.Errorf("list must flag the active NULL-next_run_at row as unschedulable, got %q", res.Preview)
	}
	if !strings.Contains(res.Preview, "2030-01-01T09:30:00Z") {
		t.Errorf("list must show next_run_at, got %q", res.Preview)
	}
	if !strings.Contains(res.Preview, `payload={"text":"renew passport"}`) ||
		!strings.Contains(res.Preview, "notify=telegram") ||
		!strings.Contains(res.Preview, `payload={"goal":"review stale preferences"}`) {
		t.Errorf("list must expose enough semantic detail to correlate memories and tasks, got %q", res.Preview)
	}
}

// The list, the cancel card and the approval summary flatten text the same way: one line, no
// control or format rune (a bidi override would reorder what the operator reads), one ellipsis.
func TestTaskPayloadPreviewIsSingleLineAndBounded(t *testing.T) {
	t.Parallel()

	bidi := string(rune(0x202e))
	got := taskPayloadPreview(bidi + strings.Repeat("x", taskPayloadPreviewRunes+20) + "\nsecret")
	if strings.ContainsAny(got, "\n"+bidi) {
		t.Fatalf("task payload preview holds a newline or a format rune: %q", got)
	}
	if len([]rune(got)) != taskPayloadPreviewRunes+1 || !strings.HasSuffix(got, "…") {
		t.Fatalf("task payload preview length/suffix = %d/%q", len([]rune(got)), string([]rune(got)[len([]rune(got))-1:]))
	}
	if summary := taskSummary("reminder", json.RawMessage(`{"text":"a`+bidi+`b"}`)); summary != "ab" {
		t.Fatalf("approval summary = %q, want the format rune dropped", summary)
	}
}

// The cancel half cancels a task its own conversation scheduled: any other one needs the
// operator's accept (task_cancel_test.go).
func TestTaskCancelRunNow(t *testing.T) {
	store := &fakeTaskStore{targets: map[string]ScheduledTask{"c1": {ID: "c1", OriginConversationID: "conv-C"}}}
	tool := &TaskTool{Store: store}
	ctx := WithToolCallContext(context.Background(), "conv-C", "call-1", t.TempDir(), 2048)

	if _, err := tool.Execute(ctx, json.RawMessage(`{"action":"cancel","task_id":"c1"}`)); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if store.cancelled != "c1" {
		t.Errorf("cancel routed id %q, want c1", store.cancelled)
	}
	if _, err := tool.Execute(context.Background(), json.RawMessage(`{"action":"run_now","task_id":"r1"}`)); err != nil {
		t.Fatalf("run_now: %v", err)
	}
	if store.ranNow != "r1" {
		t.Errorf("run_now routed id %q, want r1", store.ranNow)
	}
}

func TestTaskMissingTaskID(t *testing.T) {
	tool := &TaskTool{Store: &fakeTaskStore{}}
	for _, action := range []string{"cancel", "run_now"} {
		raw := json.RawMessage(`{"action":"` + action + `"}`)
		if _, err := tool.Execute(context.Background(), raw); err == nil {
			t.Errorf("action=%s without task_id must error", action)
		}
	}
}

func TestTaskApproveIsNotModelRoutable(t *testing.T) {
	tool := &TaskTool{Store: &fakeTaskStore{}}

	_, err := tool.Execute(context.Background(), json.RawMessage(`{"action":"approve","task_id":"a1"}`))
	if err == nil || !strings.Contains(err.Error(), "unknown action") {
		t.Fatalf("approve must be rejected by the model-facing router, got %v", err)
	}
}

func TestTaskUnknownActionStructuredError(t *testing.T) {
	tool := &TaskTool{Store: &fakeTaskStore{}}
	_, err := tool.Execute(context.Background(), json.RawMessage(`{"action":"explode"}`))
	if err == nil {
		t.Fatal("unknown action must return an error")
	}
	if !strings.Contains(err.Error(), "explode") {
		t.Errorf("error must name the bad action, got %q", err.Error())
	}
}

func TestTaskToolConcurrentExecuteInitializesRouterOnce(t *testing.T) {
	tool := &TaskTool{Store: &fakeTaskStore{}}
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			_, _ = tool.Execute(context.Background(), json.RawMessage(`{"action":"explode"}`))
		})
	}
	wg.Wait()
}

func TestTaskMissingAction(t *testing.T) {
	tool := &TaskTool{Store: &fakeTaskStore{}}
	if _, err := tool.Execute(context.Background(), json.RawMessage(`{}`)); err == nil {
		t.Fatal("missing action must error")
	}
}

func TestTaskStoreErrorPropagates(t *testing.T) {
	sentinel := errors.New("db down")
	store := &fakeTaskStore{createErr: sentinel}
	tool := &TaskTool{Store: store}
	_, err := tool.Execute(context.Background(), json.RawMessage(`{"action":"schedule","schedule_kind":"every","every_minutes":5,"kind":"reminder","payload":{"text":"drink water"},"notify":"stdout"}`))
	if !errors.Is(err, sentinel) {
		t.Errorf("store error must propagate, got %v", err)
	}
}

// TestActionScheduleCapturesOrigin asserts actionSchedule forwards the scheduling
// conversation id (the tool-call ctx sessionID, set at llm_agent.go:470) as
// CreateTaskInput.OriginConversationID, and that a bare ctx (CLI / unit test) yields
// "" with no panic (Pitfall 5 — the two-value toolCallCtx read must be bare-ctx-safe).
func TestActionScheduleCapturesOrigin(t *testing.T) {
	scheduleArgs := json.RawMessage(`{"action":"schedule","schedule_kind":"every","every_minutes":10,"kind":"reminder","payload":{"text":"standup"},"notify":"stdout"}`)

	tests := []struct {
		name      string
		withCtx   bool
		wantOrign string
	}{
		{name: "tool-call ctx forwards the conversation id", withCtx: true, wantOrign: "conv-C"},
		{name: "bare ctx yields empty origin, no panic", withCtx: false, wantOrign: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeTaskStore{}
			tool := &TaskTool{Store: store}

			ctx := context.Background()
			if tt.withCtx {
				ctx = WithToolCallContext(ctx, "conv-C", "call-1", t.TempDir(), 2048)
			}

			if _, err := tool.Execute(ctx, scheduleArgs); err != nil {
				t.Fatalf("schedule: %v", err)
			}
			if store.created.OriginConversationID != tt.wantOrign {
				t.Errorf("OriginConversationID = %q, want %q", store.created.OriginConversationID, tt.wantOrign)
			}
		})
	}
}

// TestRegistryValidatesWithTaskTool mirrors the Phase 9 ValidatesWithSwarmSpawn
// precedent. task is deferred now (its 795 tokens buy a capability that matters in a
// fraction of turns), so the registry needs a real always-active tool to satisfy
// Validate: text_response, which is the one no turn can end without.
func TestRegistryValidatesWithTaskTool(t *testing.T) {
	reg := NewRegistry()
	reg.Register(&TaskTool{Store: &fakeTaskStore{}})
	reg.Register(&TextResponse{})
	reg.Register(&ToolSearch{Registry: reg})
	if err := reg.Validate(); err != nil {
		t.Fatalf("registry with the non-deferred task tool must validate: %v", err)
	}
}
