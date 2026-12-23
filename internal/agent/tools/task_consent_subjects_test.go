package tools

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/consent"
)

// goferTool is a Gofer tool as the bridge registers it, with the recipient fields its _meta
// declares (spec 2026-12-03-gofer-send-recipients).
func goferTool(tool string, fields ...string) manifestTool {
	return manifestTool{spec: Spec{Name: "mail__" + tool, Mutating: true, Destructive: true, MCPServer: "mail",
		TrustedRecipeSource: "recipe:mail", TrustedRecipeTool: tool, RecipientFields: fields,
		Parameters: json.RawMessage(`{"type":"object"}`)}}
}

// A send that declares its fields takes recipients on the card, read as the run's calls are: a
// display name binds its address. The same send with no declaration still takes none.
func TestTaskScheduleTakesRecipientsForDeclaredSend(t *testing.T) {
	t.Parallel()
	tool, store := consentTool()
	tool.Tools.Register(goferTool("send_message", "to"))
	if _, err := scheduleThroughCard(t, tool, trialCtx(t), agentJobArgs(`[{"tool":"mail__send_message","recipients":["Ann <ANN@x.it>","b@x.it"]}]`)); err != nil {
		t.Fatalf("schedule: %v", err)
	}
	want := []consent.Subject{{Tool: "mail__send_message", Recipients: []string{"ann@x.it", "b@x.it"}}}
	if store.creates != 1 || !slices.EqualFunc(store.inputs[0].Consent, want, subjectsEqual) {
		t.Fatalf("created consent = %+v, want %+v", store.inputs, want)
	}
	// The card names one recipient per entry, read by the call's own parser.
	for _, tc := range []struct{ name, entry string }{
		{"mail__send_message", "a@x.it, b@y.it"},
		{"mail__send_message", "a@@x.it"},
		{"mail__send_message", "a@x.it>"},
		{"whatsapp__send_message", "+39 333 1234567, 393337654321"},
	} {
		review, err := tool.ReviewCall(trialCtx(t), agentJobArgs(`[{"tool":"`+tc.name+`","recipients":["`+tc.entry+`"]}]`))
		if err == nil || !strings.Contains(err.Error(), "is not a recipient") || review.Needed {
			t.Errorf("%s with %q = %v; want refused as not a recipient", tc.name, tc.entry, err)
		}
	}

	undeclared, _ := consentTool()
	undeclared.Tools.Register(goferTool("send_message"))
	if _, err := undeclared.ReviewCall(trialCtx(t), agentJobArgs(`[{"tool":"mail__send_message","recipients":["ann@x.it"]}]`)); err == nil ||
		!strings.Contains(err.Error(), "takes no recipients") {
		t.Fatalf("an undeclared send with recipients = %v, want refused", err)
	}
}

// A declared tool that may email nobody (delete_event of an event with no guests) needs no
// recipient on its card. A run with that card can then make only calls that email nobody: any
// recipient a call names is outside it.
func TestTaskScheduleAcceptsDeclaredToolWithNoRecipients(t *testing.T) {
	t.Parallel()
	tool, store := consentTool()
	deleteEvent := goferTool("delete_event", "recipients")
	tool.Tools.Register(deleteEvent)
	if _, err := scheduleThroughCard(t, tool, trialCtx(t), agentJobArgs(`[{"tool":"mail__delete_event"}]`)); err != nil {
		t.Fatalf("schedule: %v", err)
	}
	if store.creates != 1 || len(store.inputs[0].Consent) != 1 || store.inputs[0].Consent[0].Recipients != nil {
		t.Fatalf("created consent = %+v, want delete_event bound to nobody", store.inputs)
	}
	subject, target := store.inputs[0].Consent[0], ConsentTarget(deleteEvent.spec)
	if outside, err := consent.RecipientsOutside(target, subject, json.RawMessage(`{"event_id":"e1"}`)); err != nil || outside != nil {
		t.Fatalf("a call that emails nobody = %v, %v; want inside the consent", outside, err)
	}
	outside, err := consent.RecipientsOutside(target, subject, json.RawMessage(`{"event_id":"e1","recipients":["guest@x.it"]}`))
	if err != nil || !slices.Equal(outside, []string{"guest@x.it"}) {
		t.Fatalf("a call that emails a guest = %v, %v; want the guest outside", outside, err)
	}
}

// Whether a call must name somebody is the schema's word, not Aura's: a WhatsApp send requires its
// recipient, a delete_event does not require its guests.
func TestConsentTargetReadsWhetherARecipientIsRequired(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fields   []string
		schema   string
		required bool
	}{
		"the recipient is required":    {[]string{"recipient"}, `{"required":["recipient","message"]}`, true},
		"one of several is":            {[]string{"to", "cc"}, `{"required":["message_id","to"]}`, true},
		"another argument is":          {[]string{"recipients"}, `{"required":["event_id"]}`, false},
		"nothing is":                   {[]string{"to"}, `{}`, false},
		"no recipient is declared":     {nil, `{"required":["recipient"]}`, false},
		"a schema that cannot be read": {[]string{"to"}, `not json`, false},
		"required is not a list":       {[]string{"to"}, `{"required":"to"}`, false},
	} {
		target := ConsentTarget(Spec{Name: "x", RecipientFields: tc.fields, Parameters: json.RawMessage(tc.schema)})
		if target.RecipientRequired != tc.required || !slices.Equal(target.RecipientFields, tc.fields) {
			t.Errorf("%s: %+v, want required %v", name, target, tc.required)
		}
	}
}

// A multiplexed tool whose schema offers no action (swarm_spawn) is declared by name alone. A
// classifier that does not bind it drops it before any action is demanded; with no classifier
// wired every entry is kept, so the action check still fails closed.
func TestAMultiplexedToolWithNoActionEnumIsDroppedBeforeItsActionIsChecked(t *testing.T) {
	t.Parallel()
	tool, _ := consentTool()
	tool.Tools.Register(manifestTool{spec: Spec{Name: "swarm_spawn", Mutating: true, Multiplexed: true,
		Parameters: json.RawMessage(`{"type":"object"}`)}})
	declared := []declaredTool{{Tool: "swarm_spawn"}}

	tool.DestructiveSubject = func(Spec, string) bool { return false }
	subjects, err := tool.declaredSubjects(declared)
	if err != nil || len(subjects) != 0 {
		t.Fatalf("declaredSubjects = %+v, %v; want swarm_spawn dropped with no error", subjects, err)
	}

	tool.DestructiveSubject = nil
	if _, err := tool.declaredSubjects(declared); err == nil || !strings.Contains(err.Error(), "needs one of its actions") {
		t.Fatalf("with no classifier the entry must be kept and refused, got %v", err)
	}
}
