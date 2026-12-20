package gateway

import (
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
)

func TestCardRecipients(t *testing.T) {
	declared := tools.Spec{
		Name: "mail__send_message", RecipientFields: []string{"to", "cc", "bcc"},
		Parameters: json.RawMessage(`{"type":"object","properties":{
			"to":{"type":"array","items":{"type":"string"}},
			"cc":{"type":"string"},
			"bcc":{"type":"string","writeOnly":true}}}`),
	}
	whatsapp := tools.Spec{Name: "wa__send_message", TrustedRecipeSource: "recipe:whatsapp", TrustedRecipeTool: "send_message"}
	for _, c := range []struct {
		name string
		spec tools.Spec
		args string
		want string
	}{
		{"declared fields, canonical and sorted", declared, `{"to":["Zoe@Example.com","al@example.com"],"cc":"al@example.com"}`, "al@example.com, zoe@example.com"},
		{"a writeOnly field shows the mask", declared, `{"to":["me@example.com"],"bcc":"hidden@example.com"}`, "me@example.com, ••••"},
		{"an empty writeOnly field shows nothing", declared, `{"to":["me@example.com"],"bcc":""}`, "me@example.com"},
		{"a field that is not a string names nobody", declared, `{"to":42}`, ""},
		{"an address list that does not parse names nobody", declared, `{"cc":"a@b.c, <broken"}`, ""},
		{"arguments that are not an object", declared, `["me@example.com"]`, ""},
		{"null arguments", declared, `null`, ""},
		{"a table row's field", whatsapp, `{"recipient":"+39 333 1234567","message":"ciao"}`, "393331234567"},
		{"a tool that sends to nobody", tools.Spec{Name: "skill_manage"}, `{"action":"delete"}`, ""},
		{"unicode recipients", declared, `{"to":["José <jose@example.com>"]}`, "jose@example.com"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CardRecipients(c.spec, json.RawMessage(c.args)); got != c.want {
				t.Errorf("CardRecipients(%s) = %q, want %q", c.args, got, c.want)
			}
		})
	}
}

// A schema the card cannot read masks every value it covers, the recipients included.
func TestCardRecipientsUnreadableSchemaMasks(t *testing.T) {
	spec := tools.Spec{Name: "mail__send_message", RecipientFields: []string{"to"}, Parameters: json.RawMessage(`{not json`)}
	if got := CardRecipients(spec, json.RawMessage(`{"to":"me@example.com"}`)); got != hiddenValue {
		t.Errorf("CardRecipients = %q, want the mask", got)
	}
}
