//go:build db_integration

package runner

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// foreignTaskID is a task another conversation scheduled, in uuid form like a real row.
const foreignTaskID = "019f9349-e0e5-77cc-9639-804bcf88b968"

// cancelStore holds the foreign task and records which tasks were cancelled or fired.
type cancelStore struct {
	mu        sync.Mutex
	task      tools.ScheduledTask
	cancelled []string
	fired     int
}

func (*cancelStore) CreateScheduledTask(context.Context, tools.CreateTaskInput) (tools.ScheduledTask, error) {
	return tools.ScheduledTask{}, nil
}
func (*cancelStore) ListScheduledTasks(context.Context) ([]tools.ScheduledTask, error) {
	return nil, nil
}

// CancelTarget knows only the task it holds, so a task_id swapped between the card and the run
// finds no task instead of the bound one.
func (s *cancelStore) CancelTarget(_ context.Context, id string) (tools.ScheduledTask, error) {
	if id != s.task.ID {
		return tools.ScheduledTask{}, fmt.Errorf("task %s not found", id)
	}
	return s.task, nil
}
func (s *cancelStore) CancelScheduledTask(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelled = append(s.cancelled, id)
	return nil
}
func (s *cancelStore) RunScheduledTaskNow(context.Context, string) error {
	s.fired++
	return nil
}
func (*cancelStore) PauseScheduledTask(context.Context, string) error { return nil }
func (s *cancelStore) ResumeScheduledTask(context.Context, string) (time.Time, error) {
	s.fired++
	return time.Time{}, nil
}
func (*cancelStore) ListTaskRuns(context.Context, string, int) ([]tools.TaskRun, error) {
	return nil, nil
}

// eagerTask is the real task tool with its schema in the manifest, so the park round can park a
// call the model makes without loading it first. Its review and Execute are the tool's own.
type eagerTask struct{ *tools.TaskTool }

func (e eagerTask) Spec() tools.Spec {
	spec := e.TaskTool.Spec()
	spec.Deferred = false
	return spec
}

// Minor-2 (Task 14 review): a foreign cancel parks with the task's digest as its binding, the
// binding survives the durable record, and the operator's accept cancels exactly that task once.
// A second continuation runs nothing.
func TestAcceptedForeignCancelRunsOnceThroughTheRecord(t *testing.T) {
	store := &cancelStore{task: tools.ScheduledTask{
		ID: foreignTaskID, Kind: "reminder", ScheduleKind: "at", Status: "active",
		Payload: `{"text":"call Monica"}`, OriginConversationID: "019f9349-0000-7000-8000-000000000000",
	}}
	call := agenttest.MakeToolCall("C", "task", `{"action":"cancel","task_id":"`+foreignTaskID+`"}`)
	c := newContinuation(t, migratedRunnerPool(t), []tools.Tool{eagerTask{&tools.TaskTool{Store: store}}}, []llm.ToolCall{call},
		agenttest.TextChunks("stop", "cancelled"), agenttest.TextChunks("stop", "still cancelled"))
	tokens := c.park()

	records, err := c.store.Open(ownerCtx(), localIdentityID, c.convID)
	if err != nil || len(records) != 1 {
		t.Fatalf("open records = %+v, %v; want the cancel's", records, err)
	}
	if rec := records[0]; rec.Source != toolapprovals.SourceTool || rec.ToolName != "task" || len(rec.Binding) != 64 {
		t.Fatalf("record = %+v, want the tool's card bound to the task's digest", rec)
	}
	if len(store.cancelled) != 0 {
		t.Fatalf("the park cancelled %v", store.cancelled)
	}

	c.answer(c.r, tokens["C"], askuser.ActionAccept)
	_, reqs := c.next(c.r)
	if len(reqs) != 1 || !strings.Contains(lastToolMessage(reqs[0], "C"), "cancelled task "+foreignTaskID) {
		t.Fatalf("model calls %+v, want one call reading the cancel", reqs)
	}
	if len(store.cancelled) != 1 || store.cancelled[0] != foreignTaskID || store.fired != 0 ||
		c.status(tokens["C"]) != string(toolapprovals.StatusDone) {
		t.Fatalf("cancelled %v, fired %d, record %s; want the bound task cancelled once, done", store.cancelled, store.fired, c.status(tokens["C"]))
	}
	c.next(c.r)
	if len(store.cancelled) != 1 || len(toolAnswers(t, c.pool, c.convID, "C")) != 1 {
		t.Fatalf("after a second continuation: cancelled %v, C's tool turns %d; want 1 and 1", store.cancelled, len(toolAnswers(t, c.pool, c.convID, "C")))
	}
}
