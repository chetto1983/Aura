package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/toolapprovals"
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
		{"a field in another case", declared, `{"TO":["me@example.com"],"Cc":"al@example.com"}`, "al@example.com, me@example.com"},
		{"a field in two cases names both", declared, `{"to":"me@example.com","To":"al@example.com"}`, "al@example.com, me@example.com"},
		{"a writeOnly field in another case shows the mask", declared, `{"to":["me@example.com"],"BCC":"hidden@example.com"}`, "me@example.com, ••••"},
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

// A field whose card value shows the mask anywhere shows the mask in the history too: an array
// whose items are writeOnly, or whose positions have schemas the card does not read.
func TestCardRecipientsMasksWhatTheCardMasks(t *testing.T) {
	spec := tools.Spec{
		Name: "mail__send_message", RecipientFields: []string{"to", "cc"},
		Parameters: json.RawMessage(`{"type":"object","properties":{
			"to":{"type":"array","items":{"type":"string","writeOnly":true}},
			"cc":{"type":"array","prefixItems":[{"type":"string"}]}}}`),
	}
	for args, want := range map[string]string{
		`{"to":["secret@example.com"]}`:                        hiddenValue,
		`{"cc":["hidden@example.com"]}`:                        hiddenValue,
		`{"to":["secret@example.com"],"cc":["a@example.com"]}`: hiddenValue,
		`{"to":[]}`: "",
	} {
		if got := CardRecipients(spec, json.RawMessage(args)); got != want {
			t.Errorf("CardRecipients(%s) = %q, want %q", args, got, want)
		}
	}
}

// A long list is cut by whole recipients within the record's line, the rest counted, and the mask
// always shows: an address is never cut in half, and a hidden recipient is never dropped first.
func TestCardRecipientsCutsByWholeRecipients(t *testing.T) {
	declared := tools.Spec{
		Name: "mail__send_message", RecipientFields: []string{"to", "bcc"},
		Parameters: json.RawMessage(`{"type":"object","properties":{
			"to":{"type":"array","items":{"type":"string"}},
			"bcc":{"type":"string","writeOnly":true}}}`),
	}
	var to []string
	for i := range 12 {
		to = append(to, fmt.Sprintf("persona%02d@example.com", i))
	}
	list, err := json.Marshal(to)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		args string
		want string
	}{
		"shown only": {`{"to":` + string(list) + `}`,
			strings.Join(to[:5], ", ") + " +7"},
		"with a hidden one": {`{"to":` + string(list) + `,"bcc":"x@example.com"}`,
			strings.Join(to[:4], ", ") + ", " + hiddenValue + " +8"},
		"one too long to show": {`{"to":["` + strings.Repeat("a", 120) + `@example.com"]}`, "+1"},
	} {
		t.Run(name, func(t *testing.T) {
			got := CardRecipients(declared, json.RawMessage(c.args))
			if got != c.want || utf8.RuneCountInString(got) > toolapprovals.LineRunes {
				t.Errorf("CardRecipients = %q (%d runes), want %q", got, utf8.RuneCountInString(got), c.want)
			}
		})
	}
}
