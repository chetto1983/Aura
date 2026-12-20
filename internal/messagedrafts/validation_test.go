package messagedrafts

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
)

func TestMergeApprovedArgsKeepsTheQuoteAndAppliesTheEdits(t *testing.T) {
	original := json.RawMessage(`{"recipient":"12345@s.whatsapp.net","message":"old","quoted_message_id":"msg-1","quoted_sender_jid":"23456@s.whatsapp.net","quoted_content":"prior"}`)
	effective, err := MergeApprovedArgs(whatsAppTarget, original, json.RawMessage(`{"recipient":"98765@g.us","message":"Ciao 👋"}`))
	if err != nil {
		t.Fatal("valid edited draft rejected")
	}
	var got map[string]string
	if json.Unmarshal(effective, &got) != nil {
		t.Fatal("effective arguments invalid")
	}
	for field, want := range map[string]string{
		"recipient": "98765@g.us", "message": "Ciao 👋",
		"quoted_message_id": "msg-1", "quoted_sender_jid": "23456@s.whatsapp.net", "quoted_content": "prior",
	} {
		if got[field] != want {
			t.Fatalf("effective %s = %q, want %q", field, got[field], want)
		}
	}
}

// The refusal is what a model reads before it retries, so it names the fields it must change and
// never echoes a value. Measured 2026-11-23 on the lab VM: a model that sent unknown keys heard
// only "message review required" and retried the same call five times
// (docs/superpowers/verification/2026-11-23-mailcraft-gate1-pim-as-is.md).
func TestMergeApprovedArgsNamesTheFieldsToChange(t *testing.T) {
	cases := []struct {
		name     string
		original string
		want     []string
	}{
		{"message not a string", `{"recipient":"12345","message":42}`, []string{`"message"`}},
		{"quote not a string", `{"recipient":"12345","message":"Hi","quoted_content":["secret"]}`, []string{`"quoted_content"`}},
		{"unknown keys, all of them",
			`{"recipient":"12345","message":"Hi","topics":"secret-topic","toDate":null}`,
			[]string{`"toDate"`, `"topics"`, "recipient"}},
		{"missing message", `{"recipient":"12345"}`, []string{`"message"`}},
		// Re-review 2, Minor N1: a number jsonb cannot store is refused here, not by the insert.
		{"a number numeric cannot hold",
			`{"recipient":"12345","message":"Hi","quoted_content":1e131072}`,
			[]string{"131072 digits before the decimal point", "write the number with fewer digits, or as a string"}},
		{"keys that read as one", `{"recipient":"12345","message":"Hi","Message":"secret"}`,
			[]string{`"message" and "Message"`, "keep one of the two keys"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := MergeApprovedArgs(whatsAppTarget, json.RawMessage(tc.original), nil)
			if !errors.Is(err, ErrInvalidArgs) {
				t.Fatalf("err = %v, want ErrInvalidArgs", err)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %q, want it to name %s", err, want)
				}
			}
			if strings.Contains(err.Error(), "secret") {
				t.Errorf("err = %q echoes an argument value", err)
			}
		})
	}
}

func TestMergeApprovedArgsRejectsUnapprovedOrInvalidFields(t *testing.T) {
	baseWhatsApp := json.RawMessage(`{"recipient":"12345","message":"Hi"}`)
	cases := []struct {
		name      string
		target    Target
		original  json.RawMessage
		overrides json.RawMessage
	}{
		{"untrusted recipe", Target{Recipe: "custom", Tool: "send_message"}, baseWhatsApp, nil},
		{"the retired multiplexed target", Target{Recipe: "recipe:calendar", Tool: "calendar", Action: "send_email"}, json.RawMessage(`{"action":"send_email","to":["first@example.test"],"subject":"Hello","body":"Hi"}`), nil},
		{"an override cannot add a field", whatsAppTarget, baseWhatsApp, json.RawMessage(`{"media_path":"/etc/passwd"}`)},
		{"quote context cannot change", whatsAppTarget, baseWhatsApp, json.RawMessage(`{"quoted_message_id":"other"}`)},
		{"empty recipient", whatsAppTarget, baseWhatsApp, json.RawMessage(`{"recipient":""}`)},
		{"empty message", whatsAppTarget, baseWhatsApp, json.RawMessage(`{"message":""}`)},
		{"duplicate override key", whatsAppTarget, baseWhatsApp, json.RawMessage(`{"message":"first","message":"second"}`)},
		{"unexpected original field", whatsAppTarget, json.RawMessage(`{"recipient":"12345","message":"Hi","media_path":"/x"}`), nil},
		{"malformed original", whatsAppTarget, json.RawMessage(`{"recipient":`), nil},
		{"excessive JSON depth", whatsAppTarget, json.RawMessage(`{"recipient":"12345","message":"Hi","quoted_content":` + strings.Repeat("[", 40) + `"x"` + strings.Repeat("]", 40) + `}`), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := MergeApprovedArgs(tc.target, tc.original, tc.overrides); err == nil {
				t.Fatal("unsafe draft arguments accepted")
			}
		})
	}
}

// A WhatsApp send names its recipient field too: a scheduled run's model reads it and stops.
func TestWhatsAppArgsNameTheRecipientField(t *testing.T) {
	for _, original := range []string{
		`{"recipient":"+39 secret","message":"Hi"}`,
		`{"recipient":"","message":"Hi"}`,
		`{"message":"Hi"}`,
	} {
		_, err := MergeApprovedArgs(whatsAppTarget, json.RawMessage(original), nil)
		if !errors.Is(err, ErrInvalidArgs) || !strings.Contains(err.Error(), `"recipient"`) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: err = %v, want ErrInvalidArgs naming \"recipient\" and no value", original, err)
		}
	}
}

// The email path went with the PIM: a WhatsApp draft still reviews and edits, and the retired
// calendar targets are unknown ones.
func TestAWhatsAppDraftStillReviews(t *testing.T) {
	whatsapp := Target{Recipe: "recipe:whatsapp", Tool: "send_message"}
	got, ok := TrustedOutboundTarget(tools.Spec{Name: "whatsapp__send_message", TrustedRecipeSource: whatsapp.Recipe, TrustedRecipeTool: whatsapp.Tool})
	if !ok || got != whatsapp {
		t.Fatalf("TrustedOutboundTarget = %+v, %v; want the WhatsApp send", got, ok)
	}
	effective, err := MergeApprovedArgs(whatsapp, json.RawMessage(`{"recipient":"393331234567","message":"old"}`),
		json.RawMessage(`{"message":"new"}`))
	if err != nil || !strings.Contains(string(effective), `"message":"new"`) {
		t.Fatalf("MergeApprovedArgs = %s, %v; want the edited message", effective, err)
	}
	draft := Draft{Target: whatsapp, OriginalArgs: json.RawMessage(`{"recipient":"393331234567","message":"Ciao"}`)}
	if content := draft.InlineReview(); !content.Complete || content.Recipient != "393331234567" || content.Text != "Ciao" {
		t.Fatalf("InlineReview = %+v, want the complete WhatsApp message", content)
	}
	for _, retired := range []Target{
		{Recipe: "recipe:calendar", Tool: "send_email"},
		{Recipe: "recipe:calendar", Tool: "calendar", Action: "send_email"},
	} {
		if _, ok := TrustedOutboundTarget(tools.Spec{Name: "calendar__" + retired.Tool, TrustedRecipeSource: retired.Recipe, TrustedRecipeTool: retired.Tool}); ok {
			t.Errorf("%+v is still a trusted outbound target", retired)
		}
		if _, err := MergeApprovedArgs(retired, json.RawMessage(`{"to":["a@example.test"],"subject":"Hi","body":"Hi"}`), nil); !errors.Is(err, ErrInvalidArgs) {
			t.Errorf("%+v: MergeApprovedArgs err = %v, want ErrInvalidArgs", retired, err)
		}
		if (Draft{Target: retired, OriginalArgs: json.RawMessage(`{"recipient":"393331234567","message":"Ciao"}`)}).InlineReview().Complete {
			t.Errorf("%+v still reviews as complete", retired)
		}
	}
}
