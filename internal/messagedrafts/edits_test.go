package messagedrafts

import (
	"encoding/json"
	"strings"
	"testing"
)

func editedWhatsApp(effective string) Draft {
	return Draft{
		Target:        whatsAppTarget,
		OriginalArgs:  json.RawMessage(`{"recipient":"10000000000","message":"alle 10"}`),
		EffectiveArgs: json.RawMessage(effective),
	}
}

// Measured 2026-11-27: the model read only the send's result, so it believed its own recipient and
// text had gone out after the operator rewrote both.
func TestOperatorEditsNameEveryChangedFieldWithWhatWasSent(t *testing.T) {
	t.Parallel()
	got := editedWhatsApp(`{"recipient":"20000000000","message":"alle <b>11</b>"}`).OperatorEdits()
	want := `The operator edited your message before approving it. These fields differ from your call: ` +
		`recipient = "20000000000"; message = "alle <b>11</b>".`
	if got != want {
		t.Fatalf("note = %q\nwant  %q", got, want)
	}
}

func TestOperatorEditsSayNothingWhenTheMessageIsTheModels(t *testing.T) {
	t.Parallel()
	for name, draft := range map[string]Draft{
		"no review edit":  {Target: whatsAppTarget, OriginalArgs: json.RawMessage(`{"recipient":"1"}`)},
		"the same fields": editedWhatsApp(`{"message":"alle 10","recipient":"10000000000"}`),
		"unreadable args": {Target: whatsAppTarget, OriginalArgs: json.RawMessage(`{`), EffectiveArgs: json.RawMessage(`{}`)},
		// A retired PIM email draft in history names no edit: no review could change it.
		"a retired target": {Target: Target{Recipe: "recipe:calendar", Tool: "send_email"},
			OriginalArgs: json.RawMessage(`{"to":["a@example.com"]}`), EffectiveArgs: json.RawMessage(`{"to":["b@example.com"]}`)},
	} {
		if note := draft.OperatorEdits(); note != "" {
			t.Errorf("%s: note = %q, want none", name, note)
		}
	}
}

func TestOperatorEditsCoverWhatsAppAndCutALongValue(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("è", editedValueLimit)
	draft := Draft{
		Target:        whatsAppTarget,
		OriginalArgs:  json.RawMessage(`{"recipient":"10000000000","message":"Original"}`),
		EffectiveArgs: json.RawMessage(`{"recipient":"20000000000","message":"` + long + `"}`),
	}
	note := draft.OperatorEdits()
	if !strings.Contains(note, `recipient = "20000000000"; message = "`) || !strings.HasSuffix(note, "….") {
		t.Fatalf("note = %q", note[:min(len(note), 200)])
	}
	if len(note) > 2*editedValueLimit {
		t.Fatalf("note is %d bytes, want the message cut near %d", len(note), editedValueLimit)
	}
}
