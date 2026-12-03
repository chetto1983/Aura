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
		"a(b)@x.it": false, "a@x.it" + bidiOverride: false, "a@x.it" + zeroWidthSpace: false, "a@x.it\t": false,
	} {
		if got := SafeRecipient(r); got != want {
			t.Errorf("SafeRecipient(%q) = %v, want %v", r, got, want)
		}
	}
}

func TestRegistrableDomain(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"https://blog.go.dev/x":    "go.dev",
		"http://WWW.ANSA.IT:443/":  "ansa.it",
		"https://foo.co.uk":        "foo.co.uk",
		"https://go.dev.":          "go.dev",
		"https://93.184.216.34/a":  "93.184.216.34",
		"https://[2001:db8::1]/":   "2001:db8::1",
		"HTTPS://Sub.Example.Org/": "example.org",
	} {
		got, err := RegistrableDomain(in)
		if err != nil || got != want {
			t.Errorf("RegistrableDomain(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"notaurl", "", "ftp://go.dev/", "https:///path", "https://co.uk/", "https://localhost/", "mailto:a@x.it",
		"https://go.dev);x(.com/", "https://a,b;c.example.com/"} {
		if got, err := RegistrableDomain(in); err == nil {
			t.Errorf("RegistrableDomain(%q) = %q, want an error", in, got)
		}
	}
}

func TestCanonicalDomainAcceptsABareHost(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"go.dev": "go.dev", " Blog.Go.Dev ": "go.dev", "https://www.ansa.it/x": "ansa.it"} {
		if got, err := CanonicalDomain(in); err != nil || got != want {
			t.Errorf("CanonicalDomain(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "co.uk", "not a host", "ftp://go.dev"} {
		if got, err := CanonicalDomain(in); err == nil {
			t.Errorf("CanonicalDomain(%q) = %q, want an error", in, got)
		}
	}
}

func TestClassify(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                       string
		target                     Target
		openWorld, readOnly, isMCP bool
		want                       Destination
	}{
		{"pim send_email", Target{"recipe:calendar", "send_email"}, true, false, true, Outbound},
		{"whatsapp send_file", Target{"recipe:whatsapp", "send_file"}, true, false, true, Outbound},
		{"pim create_event", Target{"recipe:calendar", "create_event"}, true, false, true, Outbound},
		{"web_fetch", Target{"", "web_fetch"}, false, true, false, Egress},
		{"browser open", Target{"recipe:browser", "agent_browser_open"}, true, false, true, Egress},
		{"shell_exec", Target{"", "shell_exec"}, false, false, false, OpenEgress},
		{"browser click", Target{"recipe:browser", "agent_browser_click"}, true, false, true, OpenEgress},
		{"unknown MCP, open world, writes", Target{"recipe:acme", "push"}, true, false, true, OpenEgress},
		{"unknown MCP, closed world, read-only", Target{"recipe:acme", "list"}, false, true, true, None},
		{"unknown MCP, open world, read-only", Target{"recipe:acme", "search"}, true, true, true, OpenEgress},
		{"unknown MCP, closed world, writes", Target{"recipe:acme", "save"}, false, false, true, OpenEgress},
		{"ordinary built-in", Target{"", "write_file"}, false, false, false, None},
		{"raw MCP tool named like a built-in", Target{"", "web_fetch"}, false, true, true, None},
		{"raw MCP shell named like a built-in", Target{"", "shell_exec"}, true, false, true, OpenEgress},
		{"respond_to_event is in no table, so its annotations decide", Target{"recipe:calendar", "respond_to_event"}, true, false, true, OpenEgress},
	}
	for _, tc := range cases {
		if got := Classify(tc.target, tc.openWorld, tc.readOnly, tc.isMCP); got != tc.want {
			t.Errorf("%s: Classify = %v, want %v", tc.name, got, tc.want)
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
	got, err = Recipients(Target{"recipe:calendar", "create_event"}, json.RawMessage(`{"subject":"x"}`))
	if err != nil || len(got) != 0 {
		t.Fatalf("an event with no attendees = %v, %v; want none", got, err)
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

func TestAnEventMayBindNoRecipient(t *testing.T) {
	t.Parallel()
	for target, want := range map[Target]bool{
		{"recipe:calendar", "send_email"}:   true,
		{"recipe:whatsapp", "send_file"}:    true,
		{"recipe:calendar", "create_event"}: false,
		{"", "web_fetch"}:                   false,
	} {
		if got := NeedsRecipients(target); got != want {
			t.Errorf("NeedsRecipients(%v) = %v, want %v", target, got, want)
		}
	}
}

func TestDomainsReadsTheURL(t *testing.T) {
	t.Parallel()
	got, err := Domains(Target{"", "web_fetch"}, json.RawMessage(`{"url":"https://blog.go.dev/x"}`))
	if err != nil || !slices.Equal(got, []string{"go.dev"}) {
		t.Fatalf("web_fetch domains = %v, %v", got, err)
	}
	got, err = Domains(Target{"recipe:calendar", "send_email"}, json.RawMessage(`{"to":["a@x.it"]}`))
	if err != nil || got != nil {
		t.Fatalf("a non-egress tool's domains = %v, %v; want nil", got, err)
	}
	for _, raw := range []string{`{}`, `{"url":"notaurl"}`, `{"url":"go.dev"}`, `{"url":7}`, `nope`} {
		if got, err := Domains(Target{"", "web_fetch"}, json.RawMessage(raw)); err == nil {
			t.Errorf("Domains(%s) = %v, want an error", raw, got)
		}
	}
}

// The browser acts on its own tab when read or tab_new name no url; a url with no scheme is
// refused, as the browser bridge refuses it before the call (operator ruling, 2026-12-03).
func TestDomainsReadsABrowserURLAsTheBrowserDoes(t *testing.T) {
	t.Parallel()
	read := Target{"recipe:browser", "agent_browser_read"}
	for raw, want := range map[string][]string{
		`{}`:                              nil,
		`{"url":"https://Blog.Go.Dev/x"}`: {"go.dev"},
		`{"url":" https://go.dev "}`:      {"go.dev"},
		`{"url":"http://go.dev"}`:         {"go.dev"},
	} {
		if got, err := Domains(read, json.RawMessage(raw)); err != nil || !slices.Equal(got, want) {
			t.Errorf("Domains(read, %s) = %v, %v; want %v", raw, got, err, want)
		}
	}
	if got, err := Domains(Target{"recipe:browser", "agent_browser_tab_new"}, json.RawMessage(`{}`)); err != nil || got != nil {
		t.Errorf("a new tab with no url = %v, %v; want no domain", got, err)
	}
	if got, err := Domains(Target{"recipe:browser", "agent_browser_open"}, json.RawMessage(`{}`)); err == nil {
		t.Errorf("an open with no url = %v, want an error", got)
	}
	for _, raw := range []string{`{"url":null}`, `{"url":""}`, `{"url":"a@go.dev"}`, `{"url":"mailto:a@go.dev"}`,
		`{"url":"about:blank"}`, `{"url":"//go.dev"}`, `{"url":"co.uk"}`, `{"url":"go.dev:443"}`,
		`{"url":"go.dev"}`, `{"url":"Blog.Go.Dev/x"}`, `{"url":" go.dev "}`} {
		if got, err := Domains(read, json.RawMessage(raw)); err == nil {
			t.Errorf("Domains(read, %s) = %v, want an error", raw, got)
		}
	}
}

func TestMarkKeepsDeclaredBindingsAndMarksTried(t *testing.T) {
	t.Parallel()
	declared := []Subject{
		{Tool: "web_fetch"},
		{Tool: "calendar__send_email", Recipients: []string{"a@x.it"}},
		{Tool: "task", Action: "list"},
	}
	evidence := []Evidence{
		{Tool: "web_fetch", Domains: []string{"go.dev"}},
		{Tool: "web_fetch", Domains: []string{"go.dev", "ansa.it"}},
		{Tool: "task", Action: "history"},
	}
	got := Mark(declared, evidence)
	if !got[0].Tried || !slices.Equal(got[0].Domains, []string{"ansa.it", "go.dev"}) {
		t.Errorf("web_fetch = %+v, want tried with [ansa.it go.dev]", got[0])
	}
	if got[1].Tried || !slices.Equal(got[1].Recipients, []string{"a@x.it"}) {
		t.Errorf("send_email = %+v, want untried with [a@x.it]", got[1])
	}
	if got[2].Tried {
		t.Errorf("task list = %+v, want untried: only another action ran", got[2])
	}
	if declared[0].Tried || declared[0].Domains != nil {
		t.Errorf("Mark changed its input: %+v", declared[0])
	}
}

func TestSubjectRoundTripsThroughJSON(t *testing.T) {
	t.Parallel()
	in := []Subject{
		{Tool: "web_fetch", Domains: []string{"go.dev"}, Tried: true},
		{Tool: "calendar__send_email", Recipients: []string{"a@x.it"}, DefinitionDigest: "abc"},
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
			in[i].DefinitionDigest != out[i].DefinitionDigest ||
			!slices.Equal(in[i].Recipients, out[i].Recipients) || !slices.Equal(in[i].Domains, out[i].Domains) {
			t.Errorf("subject %d: %+v != %+v", i, out[i], in[i])
		}
	}
}

func TestFindMatchesToolAndActionExactly(t *testing.T) {
	t.Parallel()
	c := Consent{Subjects: []Subject{{Tool: "task", Action: "list"}, {Tool: "web_fetch", Domains: []string{"go.dev"}}}}
	for _, tc := range []struct {
		tool, action string
		want         bool
	}{
		{"task", "list", true},
		{"task", "cancel", false},
		{"task", "", false},
		{"web_fetch", "", true},
		{"web_fetch", "get", false},
		{"", "", false},
	} {
		if _, ok := c.Find(tc.tool, tc.action); ok != tc.want {
			t.Errorf("Find(%q, %q) = %v, want %v", tc.tool, tc.action, ok, tc.want)
		}
	}
	if s, ok := c.Find("web_fetch", ""); !ok || !slices.Equal(s.Domains, []string{"go.dev"}) {
		t.Errorf("Find(web_fetch) = %+v, want its domains", s)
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
// inside the consent. An event may name nobody: it reaches no one.
func TestASendThatNamesNobodyIsNotInsideTheConsent(t *testing.T) {
	t.Parallel()
	bound := Subject{Recipients: []string{"a@x.it"}}
	email := Target{"recipe:calendar", "send_email"}
	for _, raw := range []string{`{}`, `{"to":[]}`, `{"to":[" "]}`, `{"to":42}`, `not json`, `null`} {
		if outside, err := RecipientsOutside(email, bound, json.RawMessage(raw)); err == nil {
			t.Errorf("RecipientsOutside(%s) = %v, want an error", raw, outside)
		}
	}
	event := Target{"recipe:calendar", "create_event"}
	if outside, err := RecipientsOutside(event, Subject{}, json.RawMessage(`{"title":"x"}`)); err != nil || outside != nil {
		t.Errorf("an event with no attendees = %v, %v; want inside", outside, err)
	}
	if outside, err := RecipientsOutside(Target{"", "web_fetch"}, Subject{}, json.RawMessage(`{"url":"https://go.dev"}`)); err != nil || outside != nil {
		t.Errorf("a tool that is not outbound = %v, %v; want nil", outside, err)
	}
}
