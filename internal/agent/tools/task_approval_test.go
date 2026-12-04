package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// approvalTool is a task tool whose store keys rows by originating call, as migration 0155 does.
func approvalTool() (*TaskTool, *messageTaskStore) {
	store := &messageTaskStore{}
	return &TaskTool{Store: store, Destinations: &fakeDestinations{}}, store
}

func scheduleArgs(kind, schedule, payload string) string {
	return fmt.Sprintf(`{"action":"schedule","kind":%q,%s,"payload":%s,"notify":"stdout"}`, kind, schedule, payload)
}

func inTwoHours() string {
	return fmt.Sprintf(`"schedule_kind":"at","at":%q`, time.Now().Add(2*time.Hour).UTC().Format(time.RFC3339))
}

// Decision 19: the gate before the call is the gate inside it. An agent_job has left both since
// 2026-12-01: it is created only from its consent card (task_consent.go), so HostReview parks
// none and Execute refuses one with no accepted card, creating nothing. Every other kind but a
// message is created active, whatever its payload says.
func TestTheGateBeforeTheCallIsTheGateInsideIt(t *testing.T) {
	t.Parallel()
	every30 := `"schedule_kind":"every","every_minutes":30`
	cases := map[string]string{
		"a reminder":              scheduleArgs("reminder", inTwoHours(), `{"text":"Buy bread"}`),
		"a destructive agent_job": scheduleArgs("agent_job", inTwoHours(), `{"goal":"drop table users"}`),
		"an ordinary agent_job":   scheduleArgs("agent_job", inTwoHours(), `{"goal":"Riassumi la posta"}`),
		"a database backup":       scheduleArgs("backup_postgres", inTwoHours(), `{}`),
		"a reminder every 30m":    scheduleArgs("reminder", every30, `{"text":"Stretch"}`),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			var a taskArgs
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				t.Fatal(err)
			}
			reviewer, reviewed := approvalTool()
			if pause, parked := reviewer.HostReview(context.Background(), "conv-1", "call-1", json.RawMessage(raw)); parked || pause != nil || reviewed.creates != 0 {
				t.Fatalf("HostReview parked %+v", pause)
			}
			executor, executed := approvalTool()
			_, err := executor.Execute(context.Background(), json.RawMessage(raw))
			if a.Kind == "agent_job" {
				if !isOperatorRequired(err) || executed.creates != 0 {
					t.Fatalf("a headless agent_job = %v, %d created; want refused, none", err, executed.creates)
				}
				return
			}
			if err != nil || executed.creates != 1 || executed.inputs[0].Status != "active" {
				t.Fatalf("execute = %v, inputs %+v; want one active task", err, executed.inputs)
			}
		})
	}
}

func TestTheCardNamesEachCadence(t *testing.T) {
	t.Parallel()
	for spec, want := range map[resolvedSpec]string{
		{ScheduleKind: "at"}:                             "once",
		{ScheduleKind: "every", EveryMinutes: 30}:        "every 30m",
		{ScheduleKind: "cron", CronExpr: "30 7 * * 1-5"}: `cron "30 7 * * 1-5"`,
	} {
		if got := approvalSchedule(spec); got != want {
			t.Errorf("schedule %+v = %q, want %q", spec, got, want)
		}
	}
}

func TestTheSweepReminderNamesKindAndShortID(t *testing.T) {
	t.Parallel()
	got := ApprovalReminderQuestion("message", "01a23212-abe3-7999-98a0-cede24d006b7")
	if want := "Scheduled message task 01a23212 needs your approval. Approve or reject it below."; got != want {
		t.Fatalf("reminder = %q, want %q", got, want)
	}
}

func TestAHarmlessTaskIsNotParked(t *testing.T) {
	t.Parallel()
	tool, store := approvalTool()
	raw := json.RawMessage(scheduleArgs("reminder", inTwoHours(), `{"text":"Buy bread"}`))
	if pause, ok := tool.HostReview(context.Background(), "conv-1", "call-1", raw); ok || pause != nil {
		t.Fatalf("parked a harmless reminder: %+v", pause)
	}
	if _, err := tool.Execute(context.Background(), raw); err != nil || store.inputs[0].Status != "active" {
		t.Fatalf("execute = %v, status %q", err, store.inputs[0].Status)
	}
}

// Decision 32: an agent_job with no goal is refused, never parked.
func TestAnAgentJobWithoutAGoalIsNeverParked(t *testing.T) {
	t.Parallel()
	tool, store := approvalTool()
	raw := json.RawMessage(scheduleArgs("agent_job", inTwoHours(), `{}`))
	if pause, ok := tool.HostReview(context.Background(), "conv-1", "call-1", raw); ok || pause != nil {
		t.Fatalf("parked a job with no goal: %+v", pause)
	}
	if _, err := tool.Execute(context.Background(), raw); err == nil || !strings.Contains(err.Error(), "payload.goal") {
		t.Fatalf("execute = %v, want the payload.goal refusal", err)
	}
	if store.creates != 0 {
		t.Fatal("a task was created")
	}
}

// Re-review 2: a payload jsonb cannot store would fail the scheduler_tasks insert, so the review
// parks nothing and Execute refuses it with what to change; neither path creates a task.
func TestAPayloadJSONBCannotStoreCreatesNoTask(t *testing.T) {
	t.Parallel()
	nul := string(rune(92)) + "u0000"
	for name, tc := range map[string]struct{ kind, payload, want string }{
		"a NUL escape in a gated job": {"agent_job", `{"goal":"drop table users` + nul + `"}`,
			"task schedule: the payload holds a " + nul + " escape, which cannot be stored. Call it again and leave that escape out. No task was created"},
		"a number numeric cannot hold": {"reminder", `{"text":"Buy bread","n":1e131072}`,
			"task schedule: the payload holds a number with more than 131072 digits before the decimal point or 16383 after it, " +
				"which cannot be stored. Call it again and write the number with fewer digits, or as a string. No task was created"},
	} {
		t.Run(name, func(t *testing.T) {
			tool, store := approvalTool()
			raw := json.RawMessage(scheduleArgs(tc.kind, inTwoHours(), tc.payload))
			if pause, ok := tool.HostReview(context.Background(), "conv-1", "call-1", raw); ok || pause != nil {
				t.Fatalf("parked an unstorable payload: %+v", pause)
			}
			if _, err := tool.Execute(context.Background(), raw); err == nil || err.Error() != tc.want {
				t.Fatalf("execute = %v\nwant      %s", err, tc.want)
			}
			if store.creates != 0 {
				t.Fatal("a task was created")
			}
		})
	}
}
