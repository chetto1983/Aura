//go:build db_integration

package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// emptyConsent is a job approved with no destructive action.
type emptyConsent struct{}

func (emptyConsent) TaskConsent(context.Context, string) ([]consent.Subject, error) { return nil, nil }
func (emptyConsent) RecordRefusals(context.Context, string, string, []handlers.ConsentRefusal) error {
	return nil
}

// cancellingJob is the real agent_job handler, task tool, gateway and ledger, under a model that
// cancels the task id and says so.
func cancellingJob(t *testing.T, homes conversationRecorder, tasks *cronTaskStore, id string) cron.Handler {
	t.Helper()
	reg := tools.NewRegistry()
	reg.Register(&tools.TaskTool{Store: tasks})
	reg.Register(&tools.ToolSearch{Registry: reg})
	reg.Register(tools.TextResponse{})
	return handlerAdapter{inner: handlers.AgentJobHandler{Deps: handlers.AgentDeps{
		Client: agenttest.NewFakeClient(
			agenttest.ToolCallTurn(agenttest.MakeToolCall("find", "tool_search", `{"query":"select:task"}`)),
			agenttest.ToolCallTurn(agenttest.MakeToolCall("stop", "task", fmt.Sprintf(`{"action":"cancel","task_id":%q}`, id))),
			agenttest.TextChunks("stop", "È tornato disponibile, ho smesso di guardare."),
		),
		Registry: reg, RunDir: t.TempDir(), Consents: emptyConsent{},
		Gateway: gateway.New(config.ProfileSingleUserHardened, toolinvocations.New(tasks.pool)),
	}}}
}

// "Look every hour, tell me and then stop": the job stops itself with no card, which nobody would
// answer, in the chat it was asked for in and on the very run that moves it to the main one.
func TestAJobStopsItself(t *testing.T) {
	for name, gone := range map[string]func(ctx context.Context, homes conversationRecorder, convID string) error{
		"asked for in a secondary chat": func(context.Context, conversationRecorder, string) error { return nil },
		"in one deleted since": func(ctx context.Context, homes conversationRecorder, convID string) error {
			return homes.store.Delete(ctx, convID)
		},
		"in one archived since": func(ctx context.Context, homes conversationRecorder, convID string) error {
			return homes.store.UpdateStatus(ctx, convID, "archived")
		},
	} {
		t.Run(name, func(t *testing.T) {
			homes, pool, owner, convID := taskHomes(t)
			task := scheduleTask(t, pool, owner, convID, cron.KindAgentJob)
			if err := gone(identityctx.WithIdentityID(t.Context(), owner), homes, convID); err != nil {
				t.Fatal(err)
			}
			after, run, err := runTaskOnce(t, homes, pool, task, cancellingJob(t, homes, newCronTaskStore(pool, homes.store), task.ID))
			if err != nil || after.Status != "cancelled" || run.Status != "completed" {
				t.Fatalf("the task is %s and its run %s, %v; want it stopped by a run that ends well", after.Status, run.Status, err)
			}
			if told := turnsOf(t, homes, owner, run.OriginConversationID); len(told) != 1 || !strings.Contains(told[0], "ho smesso di guardare") {
				t.Errorf("its chat holds %q", told)
			}
		})
	}
}

// A job of one chat stops no task of another: that takes the person's card.
func TestAJobDoesNotStopATaskOfTheMainChat(t *testing.T) {
	homes, pool, owner, convID := taskHomes(t)
	main, err := homes.MainConversation(t.Context(), owner)
	if err != nil {
		t.Fatal(err)
	}
	other := scheduleTask(t, pool, owner, main, cron.KindReminder)
	tasks := newCronTaskStore(pool, homes.store)
	_, run, err := runTaskOnce(t, homes, pool, scheduleTask(t, pool, owner, convID, cron.KindAgentJob), cancellingJob(t, homes, tasks, other.ID))
	if err == nil || !strings.Contains(err.Error(), "refused") || run.Status != "failed" {
		t.Errorf("the run is %s, %v; want the cancel refused", run.Status, err)
	}
	if kept, err := tasks.store.GetTask(t.Context(), other.ID); err != nil || kept.Status != "active" {
		t.Errorf("the main chat's task is %s, %v", kept.Status, err)
	}
}
