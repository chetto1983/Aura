package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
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

func TestTheApprovalQuestionNamesKindTimeAndGoal(t *testing.T) {
	t.Parallel()
	spec := resolvedSpec{ScheduleKind: "at", TZ: "Europe/Rome"}
	next := time.Date(2026, 11, 6, 7, 25, 0, 0, time.UTC)
	got := approvalQuestion("agent_job", "01a19af5-0000-7000-8000-000000000000", spec, next, json.RawMessage(`{"goal":"Riassumi la posta"}`))
	want := "Approve scheduled agent_job task 01a19af5 (once), first run 06/11 08:25 (Europe/Rome)? It runs: Riassumi la posta. It will not run until you approve."
	if got != want {
		t.Fatalf("question = %q\nwant       %q", got, want)
	}
}

func TestARecurringQuestionNamesItsCadence(t *testing.T) {
	t.Parallel()
	next := time.Date(2026, 11, 6, 7, 30, 0, 0, time.UTC)
	for spec, want := range map[resolvedSpec]string{
		{ScheduleKind: "every", EveryMinutes: 30, TZ: "UTC"}:        "(every 30m)",
		{ScheduleKind: "cron", CronExpr: "30 7 * * 1-5", TZ: "UTC"}: `(cron "30 7 * * 1-5")`,
	} {
		if got := approvalQuestion("agent_job", "id", spec, next, json.RawMessage(`{"goal":"g"}`)); !strings.Contains(got, want) {
			t.Errorf("question %q lacks %q", got, want)
		}
	}
}

// The runner and the sweep rebuild the question from the stored row, so every column it reads must
// reach the text: kind, id, schedule kind, cron expression, interval and zone.
func TestTheQuestionIsRebuiltFromTheTaskRow(t *testing.T) {
	t.Parallel()
	next := time.Date(2026, 12, 2, 6, 30, 0, 0, time.UTC)
	got := ApprovalQuestion("agent_job", "01a23212-abe3-7999-98a0-cede24d006b7", "cron", "30 7 * * *", 0, "Europe/Rome",
		next, json.RawMessage(`{"goal":"Leggi go.dev"}`))
	want := `Approve scheduled agent_job task 01a23212 (cron "30 7 * * *"), first run 02/12 07:30 (Europe/Rome)? ` +
		"It runs: Leggi go.dev. It will not run until you approve."
	if got != want {
		t.Fatalf("question = %q\nwant       %q", got, want)
	}
	every := ApprovalQuestion("reminder", "r1", "every", "", 15, "UTC", next, json.RawMessage(`{"text":"Stretch"}`))
	if !strings.Contains(every, "task r1 (every 15m), first run 02/12 06:30 (UTC)") || !strings.HasSuffix(every, "It runs: Stretch. It will not run until you approve.") {
		t.Fatalf("interval question = %q", every)
	}
}

func TestTheSweepReminderNamesKindAndShortID(t *testing.T) {
	t.Parallel()
	got := ApprovalReminderQuestion("message", "01a23212-abe3-7999-98a0-cede24d006b7")
	if want := "Scheduled message task 01a23212 needs your approval. Approve or reject it below."; got != want {
		t.Fatalf("reminder = %q, want %q", got, want)
	}
}

func TestAnUnreadablePayloadSummarisesAsNoGoal(t *testing.T) {
	t.Parallel()
	if got := taskSummary("reminder", json.RawMessage(`not json`)); got != "(no goal)" {
		t.Fatalf("summary = %q, want (no goal)", got)
	}
}

func TestTheSummaryIsOneBoundedLine(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("riga\n", 60)
	got := taskSummary("agent_job", json.RawMessage(`{"goal":`+fmt.Sprintf("%q", long)+`}`))
	if utf8.RuneCountInString(got) != taskSummaryMaxRunes+1 || !strings.HasSuffix(got, "…") || strings.Contains(got, "\n") {
		t.Fatalf("summary = %q (%d runes)", got, utf8.RuneCountInString(got))
	}
	for kind, want := range map[string]string{"agent_job": "(no goal)", "reminder": "Buy bread", "backup_postgres": "backup_postgres"} {
		payload := `{}`
		if kind == "reminder" {
			payload = `{"text":"Buy  bread"}`
		}
		if got := taskSummary(kind, json.RawMessage(payload)); got != want {
			t.Errorf("%s summary = %q, want %q", kind, got, want)
		}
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
