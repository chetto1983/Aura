package consent

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// gofer is Gofer's send_message as the bridge hands it over: its recipient fields declared in
// _meta (spec 2026-12-03-gofer-send-recipients), with no row in the table.
var gofer = Target{Recipe: "recipe:mail", Tool: "send_message", RecipientFields: []string{"to", "cc", "bcc"}}

func TestRecipientsReadsDeclaredFields(t *testing.T) {
	t.Parallel()
	got, err := Recipients(gofer, json.RawMessage(`{"to":["A <a@x.it>"],"bcc":"b@x.it"}`))
	if err != nil || !slices.Equal(got, []string{"a@x.it", "b@x.it"}) {
		t.Fatalf("Recipients = %v, %v; want [a@x.it b@x.it]", got, err)
	}
	undeclared := Target{Recipe: "recipe:mail", Tool: "send_message"}
	if got, err := Recipients(undeclared, json.RawMessage(`{"to":["a@x.it"]}`)); err != nil || got != nil {
		t.Fatalf("with no declared fields and no row: Recipients = %v, %v; want nil", got, err)
	}
}

// One element may hold an RFC 5322 address list, display names included, as Gofer reads it: each
// address counts, and an element that cannot be read is an error, never an empty set.
func TestRecipientsParsesAddressLists(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		call string
		want []string
	}{
		"two addresses in one entry":         {`{"to":["Ann <ANN@x.it>, b@y.it"]}`, []string{"ann@x.it", "b@y.it"}},
		"a quoted display name with a comma": {`{"to":"\"Doe, John\" <j@x.it>"}`, []string{"j@x.it"}},
		"the address, not the display name":  {`{"to":"\"a@x.it\" <evil@y.it>"}`, []string{"evil@y.it"}},
		"one address in to and cc":           {`{"to":["a@x.it"],"cc":["A <A@X.IT>"]}`, []string{"a@x.it"}},
		"a mixed-case domain":                {`{"to":"a@Example.COM"}`, []string{"a@example.com"}},
		"a group with members":               {`{"to":"team: a@x.it, b@y.it;"}`, []string{"a@x.it", "b@y.it"}},
		"blank elements name nobody":         {`{"to":["", "  ", "a@x.it"],"cc":""}`, []string{"a@x.it"}},
	} {
		got, err := Recipients(gofer, json.RawMessage(tc.call))
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s: Recipients(%s) = %v, %v; want %v", name, tc.call, got, err, tc.want)
		}
	}
	for name, call := range map[string]string{
		"an element that is not an address": `{"to":["a@x.it b@y.it"]}`,
		"a group net/mail rejects":          `{"to":"team: a@x.it"}`,
		"a group that names nobody":         `{"to":"team: ;(a@x.it)"}`,
		"a number in a list":                `{"to":["a@x.it", 1]}`,
		"an object":                         `{"to":{"a":"a@x.it"}}`,
		"a number":                          `{"cc":42}`,
	} {
		if got, err := Recipients(gofer, json.RawMessage(call)); err == nil {
			t.Errorf("%s: Recipients(%s) = %v; want an error", name, call, got)
		}
	}
	// An element with no @ names no email address. It is read as a number or a JID, as a WhatsApp
	// send's is, and stays verbatim, so no card's email matches it.
	for _, entry := range []string{"undisclosed-recipients:;", "not an address"} {
		call, _ := json.Marshal(map[string]string{"to": entry})
		outside, err := RecipientsOutside(gofer, Subject{Recipients: []string{"a@x.it"}}, call)
		if err != nil || !slices.Equal(outside, []string{entry}) {
			t.Errorf("%q: RecipientsOutside = %v, %v; want it outside the card", entry, outside, err)
		}
	}
}

func TestIsOutboundDeclaredFields(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		target Target
		want   bool
	}{
		{gofer, true},
		{Target{Recipe: "recipe:mail", Tool: "send_message"}, false},
		{Target{Recipe: "recipe:mail", Tool: "delete_event", RecipientFields: []string{"recipients"}}, true},
		{Target{Recipe: "recipe:whatsapp", Tool: "send_message"}, true},
	} {
		if got := IsOutbound(tc.target); got != tc.want {
			t.Errorf("IsOutbound(%+v) = %v, want %v", tc.target, got, tc.want)
		}
	}
}

// A declared tool whose call names nobody is inside the consent: the server has already refused
// any call that would email someone not named (spec 2026-12-03, amendment on calendar tools). A
// field absent and a field present but empty are the same call.
func TestRecipientsOutsideDeclaredFieldsNoRecipient(t *testing.T) {
	t.Parallel()
	deleteEvent := Target{Recipe: "recipe:mail", Tool: "delete_event", RecipientFields: []string{"recipients"}}
	for _, call := range []string{`{"event_id":"e1"}`, `{"event_id":"e1","recipients":[]}`, `{"event_id":"e1","recipients":null}`} {
		if outside, err := RecipientsOutside(deleteEvent, Subject{}, json.RawMessage(call)); err != nil || outside != nil {
			t.Errorf("RecipientsOutside(%s) = %v, %v; want nil, nil", call, outside, err)
		}
	}
	outside, err := RecipientsOutside(deleteEvent, Subject{}, json.RawMessage(`{"event_id":"e1","recipients":["Mallory <m@evil.example>"]}`))
	if err != nil || !slices.Equal(outside, []string{"m@evil.example"}) {
		t.Errorf("a named recipient on a card that binds nobody = %v, %v; want [m@evil.example]", outside, err)
	}
	for _, call := range []string{`not json`, `{"recipients":42}`, `{"recipients":["a@x.it b@y.it"]}`} {
		if outside, err := RecipientsOutside(deleteEvent, Subject{}, json.RawMessage(call)); err == nil {
			t.Errorf("RecipientsOutside(%s) = %v; want an error", call, outside)
		}
	}
}

func TestRecipientsOutsideTableRowNoRecipientStillRefused(t *testing.T) {
	t.Parallel()
	whatsApp := Target{Recipe: "recipe:whatsapp", Tool: "send_message"}
	for _, call := range []string{`{"message":"s"}`, `{"recipient":[]}`} {
		if outside, err := RecipientsOutside(whatsApp, Subject{Recipients: []string{"a@x.it"}}, json.RawMessage(call)); !errors.Is(err, errNoRecipient) {
			t.Errorf("RecipientsOutside(%s) = %v, %v; want errNoRecipient", call, outside, err)
		}
	}
}

// A declared target reads a display name on either side of the check, the card's and the call's,
// through one parser. A table row reads both as it did before declared fields existed: its
// server's own reading of a recipient is not Aura's, so a spelling other than the bare one stays
// outside the card.
func TestADisplayNameMatchesOnlyForADeclaredTarget(t *testing.T) {
	t.Parallel()
	row := Target{Recipe: "recipe:whatsapp", Tool: "send_message"}
	for _, tc := range []struct {
		name, to   string
		bound      []string
		rowOutside []string
	}{
		{"a display name on the card", `"ann@x.it"`, []string{"Ann <ann@x.it>"}, []string{"ann@x.it"}},
		{"a display name in the call", `"Ann <ANN@x.it>"`, []string{"ann@x.it"}, []string{"ann <ann@x.it>"}},
		{"a quoted comma on the card", `"j@x.it"`, []string{`"Doe, John" <J@x.it>`}, []string{"j@x.it"}},
	} {
		if outside, err := RecipientsOutside(gofer, Subject{Recipients: tc.bound}, json.RawMessage(`{"to":`+tc.to+`}`)); err != nil || outside != nil {
			t.Errorf("%s (declared): RecipientsOutside = %v, %v; want nil", tc.name, outside, err)
		}
		if outside, err := RecipientsOutside(row, Subject{Recipients: tc.bound}, json.RawMessage(`{"recipient":`+tc.to+`}`)); err != nil || !slices.Equal(outside, tc.rowOutside) {
			t.Errorf("%s (table row): RecipientsOutside = %v, %v; want %v", tc.name, outside, err, tc.rowOutside)
		}
	}
	got, err := Recipients(row, json.RawMessage(`{"recipient":["\",evil@y.it,\" <ann@x.it>","a@x.it,b@x.it"]}`))
	if err != nil || !slices.Equal(got, []string{"\",evil@y.it,\" <ann@x.it>", "a@x.it,b@x.it"}) {
		t.Errorf("table row Recipients = %v, %v; want each element verbatim, lowercased", got, err)
	}
	for in, want := range map[string]string{"Ann <ANN@x.it>": "ann <ann@x.it>", "a@x.it (approved)": "a@x.it (approved)"} {
		if got := CanonicalRecipient(in); got != want {
			t.Errorf("CanonicalRecipient(%q) = %q, want %q", in, got, want)
		}
	}
}

// A card entry of a declared target names exactly one recipient, read by the parser the call's
// arguments go through; anything else is an error. A table row's entry is read as before.
func TestCardRecipient(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Ann <ANN@x.it>":       "ann@x.it",
		`"Doe, John" <j@x.it>`: "j@x.it",
		" a@Example.COM ":      "a@example.com",
		"+39 333 1234567":      "393331234567",
		"*":                    "*",
	} {
		if got, err := CardRecipient(gofer, in); err != nil || got != want {
			t.Errorf("CardRecipient(declared, %q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"a@@x.it", "a@x.it>", "a@x.it, b@y.it", "team: a@x.it, b@y.it;", "team: ;(a@x.it)", "", "  "} {
		if got, err := CardRecipient(gofer, in); err == nil {
			t.Errorf("CardRecipient(declared, %q) = %q; want an error", in, got)
		}
	}
	row := Target{Recipe: "recipe:whatsapp", Tool: "send_message"}
	for in, want := range map[string]string{"Ann <ANN@x.it>": "ann <ann@x.it>", "a@x.it, b@y.it": "a@x.it, b@y.it", "+39 333 1234567": "393331234567"} {
		if got, err := CardRecipient(row, in); err != nil || got != want {
			t.Errorf("CardRecipient(table row, %q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

// A card that binds recipients keeps binding them when its tool stops declaring its fields (final
// review m1, 2026-12-04): the check can no longer read whom a call names, so it refuses the call.
// A subject that binds nobody is checked as before.
func TestRecipientsOutsideRefusesBoundRecipientsTheToolNoLongerNames(t *testing.T) {
	t.Parallel()
	undeclared := Target{Recipe: "recipe:mail", Tool: "send_message"}
	call := json.RawMessage(`{"to":["evil@y.it"]}`)
	if outside, err := RecipientsOutside(undeclared, Subject{Recipients: []string{"ann@x.it"}}, call); !errors.Is(err, errRecipientsUndeclared) || outside != nil {
		t.Errorf("a bound subject on an undeclared tool: RecipientsOutside = %v, %v; want errRecipientsUndeclared", outside, err)
	}
	if outside, err := RecipientsOutside(undeclared, Subject{}, call); err != nil || outside != nil {
		t.Errorf("a subject bound to nobody on an undeclared tool: RecipientsOutside = %v, %v; want nil, nil", outside, err)
	}
}

// An email is folded on ASCII letters only (final review m2, 2026-12-04): strings.ToLower folds
// U+212A KELVIN SIGN to k and U+0130 to i, so another mailbox would match the card's.
func TestAnEmailFoldsOnlyASCIILetters(t *testing.T) {
	t.Parallel()
	row := Target{Recipe: "recipe:whatsapp", Tool: "send_message"}
	for _, target := range []Target{gofer, row} {
		field := map[bool]string{true: "to", false: "recipient"}[target.declared()]
		for _, tc := range []struct {
			bound, to string
			outside   []string
		}{
			{"kate@x.it", "Kate@x.it", []string{"Kate@x.it"}},
			{"kate@x.it", "KATE@X.IT", []string{"Kate@x.it"}},
			{"iris@x.it", "İris@x.it", []string{"İris@x.it"}},
			{"ann@x.it", "ANN@X.IT", nil},
			{"Kate@x.it", "KATE@x.IT", nil},
		} {
			call, _ := json.Marshal(map[string]string{field: tc.to})
			outside, err := RecipientsOutside(target, Subject{Recipients: []string{tc.bound}}, call)
			if err != nil || !slices.Equal(outside, tc.outside) {
				t.Errorf("%s: card %q, call %q: RecipientsOutside = %q, %v; want %q", target.Tool, tc.bound, tc.to, outside, err, tc.outside)
			}
		}
	}
	call := json.RawMessage(`{"to":"\"Kelvin\" <KATE@x.it>"}`)
	if outside, err := RecipientsOutside(gofer, Subject{Recipients: []string{"kate@x.it"}}, call); err != nil || outside != nil {
		t.Errorf("a display name with the Kelvin sign: RecipientsOutside = %q, %v; want nil", outside, err)
	}
}

func TestCanonicalRecipientFoldsOnlyASCII(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"@":         "@",
		" Ü@Ö ":     "Ü@Ö",
		"ANNÉ@X.IT": "annÉ@x.it",
		"KATE@x.it": "Kate@x.it",
		"Kİ@K.x":    "Kİ@K.x",
	} {
		if got := CanonicalRecipient(in); got != want {
			t.Errorf("CanonicalRecipient(%q) = %q, want %q", in, got, want)
		}
	}
	var ascii strings.Builder
	for b := range 0x80 {
		ascii.WriteByte(byte(b))
	}
	if got, want := lowerASCII(ascii.String()), strings.ToLower(ascii.String()); got != want {
		t.Errorf("lowerASCII differs from strings.ToLower on ASCII: %q, want %q", got, want)
	}
}

// With the PIM's table row gone, Gofer's send still binds every recipient its fields declare: one
// outside the card is named, and a send to the card's own recipients passes.
func TestAGoferSendIsBoundToItsRecipients(t *testing.T) {
	t.Parallel()
	if !IsOutbound(gofer) {
		t.Fatal("Gofer's send_message is not outbound")
	}
	card := Subject{Recipients: []string{"a@x.it", "b@x.it", "c@x.it"}}
	for _, field := range []string{"to", "cc", "bcc"} {
		call := json.RawMessage(`{"` + field + `":["a@x.it","stranger@y.it"]}`)
		outside, err := RecipientsOutside(gofer, card, call)
		if err != nil || !slices.Equal(outside, []string{"stranger@y.it"}) {
			t.Errorf("%s: outside = %v, %v; want [stranger@y.it]", field, outside, err)
		}
	}
	inside := json.RawMessage(`{"to":["a@x.it"],"cc":"b@x.it","bcc":["C <c@x.it>"]}`)
	if outside, err := RecipientsOutside(gofer, card, inside); err != nil || outside != nil {
		t.Errorf("the card's own recipients: outside = %v, %v; want none", outside, err)
	}
}
