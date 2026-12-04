package consent

import (
	"encoding/json"
	"errors"
	"slices"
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
		{Target{Recipe: "recipe:calendar", Tool: "send_email"}, true},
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
	email := Target{Recipe: "recipe:calendar", Tool: "send_email"}
	for _, call := range []string{`{"subject":"s"}`, `{"to":[]}`} {
		if outside, err := RecipientsOutside(email, Subject{Recipients: []string{"a@x.it"}}, json.RawMessage(call)); !errors.Is(err, errNoRecipient) {
			t.Errorf("RecipientsOutside(%s) = %v, %v; want errNoRecipient", call, outside, err)
		}
	}
}

// The card's recipients are read the way a call's are: a display name on either side matches the
// bare address on the other.
func TestCardRecipientsMatchADisplayName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, call string
		bound      []string
	}{
		{"a display name on the card", `{"to":"ann@x.it"}`, []string{"Ann <ann@x.it>"}},
		{"a display name in the call", `{"to":"Ann <ANN@x.it>"}`, []string{"ann@x.it"}},
		{"a quoted comma on the card", `{"to":"j@x.it"}`, []string{`"Doe, John" <J@x.it>`}},
	} {
		for _, target := range []Target{gofer, {Recipe: "recipe:calendar", Tool: "send_email"}} {
			outside, err := RecipientsOutside(target, Subject{Recipients: tc.bound}, json.RawMessage(tc.call))
			if err != nil || outside != nil {
				t.Errorf("%s (%s): RecipientsOutside = %v, %v; want nil", tc.name, target.Tool, outside, err)
			}
		}
	}
	for in, want := range map[string]string{
		"Ann <ANN@x.it>":           "ann@x.it",
		`"Doe, John" <j@x.it>`:     "j@x.it",
		`"a@x.it" <Evil@y.it>`:     "evil@y.it",
		"a@x.it, b@y.it":           "a@x.it, b@y.it",
		"undisclosed-recipients:;": "undisclosed-recipients:;",
	} {
		if got := CanonicalRecipient(in); got != want {
			t.Errorf("CanonicalRecipient(%q) = %q, want %q", in, got, want)
		}
	}
}
