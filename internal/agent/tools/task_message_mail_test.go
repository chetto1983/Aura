package tools

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// Mail is Gofer's now (plan 2026-12-14, decisions 15 and 16): a mail later is one send with
// send_at, a mail computed at its time is an agent_job, and neither is Aura's email route.

func TestTaskNotifyEnumHasNoEmail(t *testing.T) {
	t.Parallel()
	var schema struct {
		Properties struct {
			Notify struct {
				Enum []string `json:"enum"`
			} `json:"notify"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(taskParamsSchema), &schema); err != nil {
		t.Fatal(err)
	}
	if want := []string{"none", "whatsapp", "stdout", "telegram"}; !slices.Equal(schema.Properties.Notify.Enum, want) {
		t.Fatalf("notify enum = %v, want %v", schema.Properties.Notify.Enum, want)
	}
	var directive struct {
		Options []map[string]string `json:"options"`
	}
	if err := json.Unmarshal([]byte(taskNotifyChoiceRequiredResult().Preview), &directive); err != nil {
		t.Fatal(err)
	}
	for _, option := range directive.Options {
		if option["value"] == "email" || option["label"] == "Email" {
			t.Fatalf("the delivery choice offers %v", option)
		}
	}

	store := &fakeTaskStore{}
	_, err := (&TaskTool{Store: store}).Execute(context.Background(),
		json.RawMessage(`{"action":"schedule","schedule_kind":"every","every_minutes":10,"kind":"reminder","payload":{"text":"standup"},"notify":"email"}`))
	if err == nil || !strings.Contains(err.Error(), `notify "email" is not a delivery route`) || strings.Contains(err.Error(), "|email") {
		t.Fatalf("notify=email = %v, want the not-a-route refusal naming the routes left", err)
	}
	for _, want := range []string{"send it now with the mail tool's send_at set to that time", "an agent_job whose run sends it"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("notify=email refusal %q gives no way forward: lacks %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "__") {
		t.Errorf("notify=email refusal %q names an MCP tool", err)
	}
	if store.created.Kind != "" {
		t.Fatalf("notify=email created %+v", store.created)
	}
}

func TestTheDescriptionSendsAMailThroughTheMailTool(t *testing.T) {
	t.Parallel()
	spec := (&TaskTool{}).Spec()
	for _, want := range []string{"send_at", "mail whose content is computed when it goes out is an agent_job"} {
		if !strings.Contains(spec.Description, want) {
			t.Errorf("description lacks %q", want)
		}
	}
	for _, text := range []string{spec.Summary, spec.Description, taskParamsSchema} {
		if strings.Contains(text, "__") || strings.Contains(text, `"email"`) || strings.Contains(text, "sign-in email") {
			t.Errorf("the task tool still names an email route or an MCP tool: %q", text)
		}
	}
}

func TestScheduledMessageRefusesEmailChannel(t *testing.T) {
	t.Parallel()
	// The payload a row scheduled before decision 15 holds, and one with no text: both get the
	// pointer, before the delivery choice and before the time is read.
	for name, payload := range map[string]string{
		"an old row's payload": `{"channel":"email","account":"acc-1","to":["someone@example.com"],"subject":"Hi","text":"Text"}`,
		"a mail with no text":  `{"channel":"email","to":["someone@example.com"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			tool, store, drafts := messageTool()
			raw := `{"action":"schedule","kind":"message","schedule_kind":"at","at":"` +
				time.Now().Add(-time.Hour).UTC().Format(time.RFC3339) + `","payload":` + payload + `}`
			_, err := tool.Execute(context.Background(), json.RawMessage(raw))
			if err == nil {
				t.Fatal("a scheduled mail was accepted")
			}
			for _, want := range []string{"send_at", "agent_job", "Nothing was scheduled"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q lacks %q", err, want)
				}
			}
			if strings.Contains(err.Error(), "__") {
				t.Errorf("refusal %q names an MCP tool", err)
			}
			a := messageArgs(t, time.Now().Add(time.Hour), payload, `,"notify":"none"`)
			if pause, ok := tool.HostReview(context.Background(), "conv-1", "call-1", mustJSON(t, a)); ok || pause != nil {
				t.Fatalf("parked a mail: %+v", pause)
			}
			if store.creates != 0 || len(drafts.inputs) != 0 {
				t.Fatalf("created %d tasks, %d drafts", store.creates, len(drafts.inputs))
			}
		})
	}
}
