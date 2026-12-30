package display

import (
	"encoding/json"
	"strings"
	"testing"
)

const (
	cardTaskID = "01a2b809-0ae9-70f3-a2ca-7c2534206164"
	ranNote    = "[Aura ran it with the destructive actions the operator approved on its card]\n"
	editsNote  = "The operator edited your message before approving it. These fields differ from your call: message = \"(task 01a221d9-2502-7170-afd4-b4ae70dbd81c)\".\n\n"
)

func scheduled(kind, rest string) string {
	return "scheduled task " + cardTaskID + " (kind=" + kind + ", " + rest + ", risk=normal, status=active)\nNext run at 2030-01-01T09:30:00Z."
}

func messageApproved() string {
	return "scheduled message approved: it will be sent at 2030-01-01T09:30:00Z, and its outcome reported on the task's notify route (task " + cardTaskID + ")"
}

func card(t *testing.T, args, result string) (ScheduledTask, bool) {
	t.Helper()
	p, ok := NormalizeToolPreview(PreviewInput{
		ToolCallID: "c1", ToolName: "task", Arguments: args, ResultPreview: result,
	}, NewRegistry())
	if !ok || p.Type != KindScheduledTask {
		return ScheduledTask{}, false
	}
	if p.ToolCallID != "c1" || p.ScheduledTask == nil {
		t.Fatalf("payload %+v", p)
	}
	return *p.ScheduledTask, true
}

func TestAScheduleThatMadeATaskHasItsCard(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, args, result string
		want               ScheduledTask
	}{
		{
			name:   "a named reminder, once",
			args:   `{"action":"schedule","schedule_kind":"at","at":"2030-01-01T10:30:00+01:00","kind":"reminder","payload":{"title":"Innaffiare","text":"innaffia il basilico"}}`,
			result: scheduled("reminder", "at 2030-01-01T09:30:00Z"),
			want:   ScheduledTask{TaskID: cardTaskID, Kind: "reminder", Name: "Innaffiare", At: "2030-01-01T10:30:00+01:00"},
		},
		{
			name:   "without a title, what was asked",
			args:   `{"action":"schedule","schedule_kind":"every","every_minutes":15,"kind":"reminder","payload":{"text":"  innaffia\n il basilico "}}`,
			result: scheduled("reminder", "every 15m"),
			want:   ScheduledTask{TaskID: cardTaskID, Kind: "reminder", Name: "innaffia il basilico"},
		},
		{
			name:   "a job, after the yes on its card",
			args:   `{"action":"schedule","schedule_kind":"cron","cron":"30 9 * * *","kind":"agent_job","payload":{"goal":"calcola 17 per 23"},"consent":[]}`,
			result: ranNote + scheduled("agent_job", `cron "30 9 * * *" tz=Europe/Rome`),
			want:   ScheduledTask{TaskID: cardTaskID, Kind: "agent_job", Name: "calcola 17 per 23"},
		},
		{
			// The operator corrected it on its card: the call's words are not what will be sent.
			name:   "a message, after its yes, edited",
			args:   `{"action":"schedule","schedule_kind":"at","at":"2030-01-01T09:30:00Z","kind":"message","payload":{"channel":"whatsapp","recipient":"39333","text":"arrivo"}}`,
			result: editsNote + messageApproved(),
			want:   ScheduledTask{TaskID: cardTaskID, Kind: "message", At: "2030-01-01T09:30:00Z"},
		},
		{
			name:   "a message edited keeps the title it was given",
			args:   `{"action":"schedule","kind":"message","payload":{"title":"A Marco","text":"arrivo"}}`,
			result: editsNote + messageApproved(),
			want:   ScheduledTask{TaskID: cardTaskID, Kind: "message", Name: "A Marco"},
		},
		{
			name:   "a message whose answer does not open with its yes",
			args:   `{"action":"schedule","kind":"message","payload":{"text":"arrivo"}}`,
			result: "You changed the message before approving it.\n\n" + messageApproved(),
			want:   ScheduledTask{TaskID: cardTaskID, Kind: "message"},
		},
		{
			name:   "a message approved as it was",
			args:   `{"action":"schedule","kind":"message","payload":{"text":"arrivo"}}`,
			result: messageApproved(),
			want:   ScheduledTask{TaskID: cardTaskID, Kind: "message", Name: "arrivo"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := card(t, tc.args, tc.result)
			if !ok || got != tc.want {
				t.Fatalf("card = %+v (ok=%v), want %+v", got, ok, tc.want)
			}
		})
	}
}

func TestACallThatMadeNoTaskHasNoCard(t *testing.T) {
	t.Parallel()
	reminder := `{"action":"schedule","schedule_kind":"every","every_minutes":15,"kind":"reminder","payload":{"text":"x"}}`
	cases := map[string][2]string{
		"refused":           {reminder, "error: task schedule: every_minutes must be at least 5. Nothing was scheduled"},
		"asks the channel":  {reminder, `{"directive":"delivery_choice_required"}`},
		"a list":            {`{"action":"list"}`, scheduled("reminder", "every 15m")},
		"a run now":         {`{"action":"run_now","task_id":"` + cardTaskID + `"}`, "running task " + cardTaskID + " now."},
		"cut before the id": {reminder, "scheduled task " + cardTaskID[:12]},
		"cut after the id":  {reminder, "scheduled task " + cardTaskID + " (kind=remin"},
		"no result":         {reminder, ""},
		"cut arguments":     {`{"action":"schedule","payload":{"te`, scheduled("reminder", "every 15m")},
		"a declined message": {
			`{"action":"schedule","kind":"message"}`,
			"the operator declined the scheduled message; nothing will be sent and task " + cardTaskID + " is cancelled",
		},
		"words quoting a task": {reminder, "I read: " + scheduled("reminder", "every 15m")},
		"a system kind":        {reminder, scheduled("memory_tidy", "every 15m")},
		"a backup":             {`{"action":"schedule","kind":"backup_postgres"}`, scheduled("backup_postgres", "every 15m")},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got, ok := card(t, c[0], c[1]); ok {
				t.Fatalf("card = %+v", got)
			}
		})
	}
}

func TestALongNameIsCutForTheWire(t *testing.T) {
	t.Parallel()
	args, err := json.Marshal(map[string]any{"action": "schedule", "kind": "reminder", "payload": map[string]string{"text": strings.Repeat("è", 900)}})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := card(t, string(args), scheduled("reminder", "every 15m"))
	if !ok || len([]rune(got.Name)) != maxTaskNameRunes {
		t.Fatalf("name has %d runes (ok=%v)", len([]rune(got.Name)), ok)
	}
}
