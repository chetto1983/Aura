package consent

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestCanonicalRecipient(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		" Davide@Example.COM ":        "davide@example.com",
		"+39 333 1234567":             "393331234567",
		"393331234567@s.whatsapp.net": "393331234567",
		"1203630@g.us":                "1203630@g.us",
		" 98765@lid ":                 "98765@lid",
		"(+39) 333-1234567":           "393331234567",
		"":                            "",
		// whatsmeow's ParseJID reads a dot in a JID's user part as its agent and a colon as its
		// device, and the bridge sends a bare recipient as the user verbatim: only a JID user of
		// digits alone, and a bare number with no dot, are reduced to their digits.
		"(+39) 333-123.4567":             "(+39) 333-123.4567",
		"393.331.234567":                 "393.331.234567",
		"3933312345.67@s.whatsapp.net":   "3933312345.67@s.whatsapp.net",
		"393331234567:5@s.whatsapp.net":  "393331234567:5@s.whatsapp.net",
		"+39 333 1234567@s.whatsapp.net": "+39 333 1234567@s.whatsapp.net",
	} {
		if got := CanonicalRecipient(in); got != want {
			t.Errorf("CanonicalRecipient(%q) = %q, want %q", in, got, want)
		}
	}
}

const (
	bidiOverride   = string(rune(0x202e))
	zeroWidthSpace = string(rune(0x200b))
)

func TestSafeRecipient(t *testing.T) {
	t.Parallel()
	for r, want := range map[string]bool{
		"davide@example.com": true, "393331234567": true, "1203630@g.us": true,
		"": false, "a@x.it b@x.it": false, "a@x.it\nOK": false, "a@x.it,b@x.it": false, "a@x.it;b": false,
		"a(b)@x.it": false, "a`b@x.it": false, "a@x.it" + bidiOverride: false, "a@x.it" + zeroWidthSpace: false, "a@x.it\t": false,
	} {
		if got := SafeRecipient(r); got != want {
			t.Errorf("SafeRecipient(%q) = %v, want %v", r, got, want)
		}
	}
}

func TestIsOutbound(t *testing.T) {
	t.Parallel()
	for target, want := range map[Target]bool{
		{"recipe:calendar", "send_email"}:   true,
		{"recipe:whatsapp", "send_file"}:    true,
		{"recipe:calendar", "create_event"}: false,
		{"recipe:calendar", "delete_email"}: false,
		{"", "send_email"}:                  false,
		{"", "web_fetch"}:                   false,
	} {
		if got := IsOutbound(target); got != want {
			t.Errorf("IsOutbound(%v) = %v, want %v", target, got, want)
		}
	}
}

func TestRecipientsReadsEveryRecipientField(t *testing.T) {
	t.Parallel()
	email := Target{"recipe:calendar", "send_email"}
	got, err := Recipients(email, json.RawMessage(`{"to":["B@x.it"," a@x.it"],"cc":["b@x.it"],"subject":"s"}`))
	if err != nil || !slices.Equal(got, []string{"a@x.it", "b@x.it"}) {
		t.Fatalf("send_email recipients = %v, %v; want [a@x.it b@x.it]", got, err)
	}
	got, err = Recipients(Target{"recipe:whatsapp", "send_message"}, json.RawMessage(`{"recipient":"+39 333 1234567","message":"hi"}`))
	if err != nil || !slices.Equal(got, []string{"393331234567"}) {
		t.Fatalf("whatsapp recipients = %v, %v", got, err)
	}
	got, err = Recipients(Target{"", "web_fetch"}, json.RawMessage(`{"url":"https://go.dev"}`))
	if err != nil || got != nil {
		t.Fatalf("a non-outbound tool's recipients = %v, %v; want nil", got, err)
	}
	for _, raw := range []string{`not json`, `{"to":42}`, `{"to":[1]}`, `["a"]`} {
		if got, err := Recipients(email, json.RawMessage(raw)); err == nil {
			t.Errorf("Recipients(%s) = %v, want an error", raw, got)
		}
	}
}

func TestMarkKeepsDeclaredBindingsAndMarksTried(t *testing.T) {
	t.Parallel()
	declared := []Subject{
		{Tool: "whatsapp__send_message", Recipients: []string{"393331234567"}},
		{Tool: "calendar__send_email", Recipients: []string{"a@x.it"}},
		{Tool: "board", Action: "delete"},
	}
	evidence := []Evidence{
		{Tool: "whatsapp__send_message", Recipients: []string{"393331234567"}},
		{Tool: "whatsapp__send_message", Recipients: []string{"393337654321", "393331234567"}},
		{Tool: "board", Action: "list"},
	}
	got := Mark(declared, evidence)
	if !got[0].Tried || !slices.Equal(got[0].Recipients, []string{"393331234567", "393337654321"}) {
		t.Errorf("send_message = %+v, want tried with both numbers", got[0])
	}
	if got[1].Tried || !slices.Equal(got[1].Recipients, []string{"a@x.it"}) {
		t.Errorf("send_email = %+v, want untried with [a@x.it]", got[1])
	}
	if got[2].Tried {
		t.Errorf("board delete = %+v, want untried: only another action ran", got[2])
	}
	if declared[0].Tried || len(declared[0].Recipients) != 1 {
		t.Errorf("Mark changed its input: %+v", declared[0])
	}
}

func TestSubjectRoundTripsThroughJSON(t *testing.T) {
	t.Parallel()
	in := []Subject{
		{Tool: "calendar__send_email", Recipients: []string{"a@x.it"}, Tried: true},
		{Tool: "task", Action: "list"},
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out []Subject
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != len(in) {
		t.Fatalf("round trip = %+v", out)
	}
	for i := range in {
		if in[i].Tool != out[i].Tool || in[i].Action != out[i].Action || in[i].Tried != out[i].Tried ||
			!slices.Equal(in[i].Recipients, out[i].Recipients) {
			t.Errorf("subject %d: %+v != %+v", i, out[i], in[i])
		}
	}
}

func TestFindMatchesToolAndActionExactly(t *testing.T) {
	t.Parallel()
	c := Consent{Subjects: []Subject{{Tool: "task", Action: "list"}, {Tool: "calendar__send_email", Recipients: []string{"a@x.it"}}}}
	for _, tc := range []struct {
		tool, action string
		want         bool
	}{
		{"task", "list", true},
		{"task", "cancel", false},
		{"task", "", false},
		{"calendar__send_email", "", true},
		{"calendar__send_email", "send", false},
		{"", "", false},
	} {
		if _, ok := c.Find(tc.tool, tc.action); ok != tc.want {
			t.Errorf("Find(%q, %q) = %v, want %v", tc.tool, tc.action, ok, tc.want)
		}
	}
	if s, ok := c.Find("calendar__send_email", ""); !ok || !slices.Equal(s.Recipients, []string{"a@x.it"}) {
		t.Errorf("Find(calendar__send_email) = %+v, want its recipients", s)
	}
	if _, ok := (Consent{}).Find("task", "list"); ok {
		t.Error("an empty consent found a subject")
	}
}

// Review Focus 4 of plan 2026-12-01-trial-consent-core: a recipient matches whichever of its
// spellings the card stored and the call names.
func TestRecipientsMatchAcrossSpellings(t *testing.T) {
	t.Parallel()
	email := Target{"recipe:calendar", "send_email"}
	whatsApp := Target{"recipe:whatsapp", "send_message"}
	for _, tc := range []struct {
		name    string
		target  Target
		bound   []string
		call    string
		outside []string
	}{
		{"mixed-case email", email, []string{"davide@example.com"}, `{"to":["Davide@Example.COM"]}`, nil},
		{"email bound in another case", email, []string{"Davide@Example.COM"}, `{"to":["davide@example.com"]}`, nil},
		{"number against its JID", whatsApp, []string{"393331234567@s.whatsapp.net"}, `{"recipient":"+39 333 1234567"}`, nil},
		{"JID against its number", whatsApp, []string{"+39 333 1234567"}, `{"recipient":"393331234567@s.whatsapp.net"}`, nil},
		{"a different number", whatsApp, []string{"393331234567@s.whatsapp.net"}, `{"recipient":"+39 333 7654321"}`, []string{"393337654321"}},
		{"a JID whose dot whatsmeow reads as an agent", whatsApp, []string{"393331234567"}, `{"recipient":"3933312345.67@s.whatsapp.net"}`, []string{"3933312345.67@s.whatsapp.net"}},
		{"a bare number with dots", whatsApp, []string{"393331234567"}, `{"recipient":"393.331.234567"}`, []string{"393.331.234567"}},
		{"one of several outside", email, []string{"a@x.it"}, `{"to":["A@x.it","b@x.it"],"cc":["c@x.it"]}`, []string{"b@x.it", "c@x.it"}},
		{"duplicates in two spellings", email, []string{"a@x.it"}, `{"to":["a@x.it"," A@X.IT "],"cc":["a@X.it"]}`, nil},
		{"a subject bound to nobody", email, nil, `{"to":["a@x.it"]}`, []string{"a@x.it"}},
	} {
		outside, err := RecipientsOutside(tc.target, Subject{Recipients: tc.bound}, json.RawMessage(tc.call))
		if err != nil || !slices.Equal(outside, tc.outside) {
			t.Errorf("%s: RecipientsOutside = %v, %v; want %v", tc.name, outside, err, tc.outside)
		}
	}
}

// A send whose recipients cannot be read, or that names nobody, is an error, never an empty set
// inside the consent.
func TestASendThatNamesNobodyIsNotInsideTheConsent(t *testing.T) {
	t.Parallel()
	bound := Subject{Recipients: []string{"a@x.it"}}
	email := Target{"recipe:calendar", "send_email"}
	for _, raw := range []string{`{}`, `{"to":[]}`, `{"to":[" "]}`, `{"to":42}`, `not json`, `null`} {
		if outside, err := RecipientsOutside(email, bound, json.RawMessage(raw)); err == nil {
			t.Errorf("RecipientsOutside(%s) = %v, want an error", raw, outside)
		}
	}
	if outside, err := RecipientsOutside(Target{"recipe:calendar", "delete_email"}, Subject{}, json.RawMessage(`{"id":"m1"}`)); err != nil || outside != nil {
		t.Errorf("a tool that is not outbound = %v, %v; want nil", outside, err)
	}
}
