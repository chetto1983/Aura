package consent

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// Destination is where a subject's call can carry data: nowhere a consent binds (None), to the
// people its arguments name (Outbound), to the site its URL names (Egress), or to any public
// host in a way no argument names (OpenEgress).
type Destination int

// The destinations Classify returns.
const (
	None Destination = iota
	Outbound
	Egress
	OpenEgress
)

// The three tables of the spec's §"The consent", read against the mounted schemas on
// 2026-12-01: the PIM's SendEmailTool/CreateEventTool/UpdateEventTool (aura-pim-mcp 68f8935),
// the WhatsApp send tools' `recipient` in the deployed manifest
// (internal/agent/tools/testdata/deferred_manifest.json), the browser tools' `url`
// (mcptools.browserArgumentFields) and web_fetch's.
var (
	// outboundFields are the argument fields that name an outbound subject's recipients. An
	// event with no attendees reaches nobody.
	outboundFields = map[Target][]string{
		{"recipe:calendar", "send_email"}:         {"to", "cc"},
		{"recipe:calendar", "create_event"}:       {"attendees"},
		{"recipe:calendar", "update_event"}:       {"attendees"},
		{"recipe:whatsapp", "send_message"}:       {"recipient"},
		{"recipe:whatsapp", "send_file"}:          {"recipient"},
		{"recipe:whatsapp", "send_audio_message"}: {"recipient"},
		{"recipe:whatsapp", "send_reaction"}:      {"recipient"},
	}
	// eventTargets reach people only when a call names attendees, so their consent may bind none.
	eventTargets = map[Target]bool{
		{"recipe:calendar", "create_event"}: true,
		{"recipe:calendar", "update_event"}: true,
	}
	// egressFields are the argument field that names an egress subject's URL.
	egressFields = map[Target]string{
		{"", "web_fetch"}:                           "url",
		{"recipe:browser", "agent_browser_open"}:    "url",
		{"recipe:browser", "agent_browser_read"}:    "url",
		{"recipe:browser", "agent_browser_tab_new"}: "url",
	}
	// urlOptional are the egress tools whose url may be left out (browser-tools.json: "Omit to read
	// the active tab"). Such a call reads or opens the box's own tab, whose navigation was checked
	// when it happened, so it reaches no domain (operator ruling, 2026-12-02). agent_browser_open's
	// url is optional too and was not ruled on: it stays refused without one.
	urlOptional = map[Target]bool{
		{"recipe:browser", "agent_browser_read"}:    true,
		{"recipe:browser", "agent_browser_tab_new"}: true,
	}
	// openEgress are the subjects that reach any public host: shell_exec, because the box has
	// full public internet (usersandbox/egress.go), and the browser's in-page actions. No other
	// built-in runs model-written code in the box: write_file, read_file, search_files and
	// send_file run fixed host-written commands there.
	openEgress = map[Target]bool{
		{"", "shell_exec"}:                        true,
		{"recipe:browser", "agent_browser_click"}: true,
		{"recipe:browser", "agent_browser_fill"}:  true,
		{"recipe:browser", "agent_browser_type"}:  true,
		{"recipe:browser", "agent_browser_eval"}:  true,
	}
)

// Classify places a tool in the tables. A raw MCP tool (isMCP with no recipe) never matches a
// built-in's row, whatever its name. An MCP tool in none of the tables is open egress unless it
// declares itself read-only and closed-world: a new MCP tool is never silently ordinary.
func Classify(t Target, openWorld, readOnly, isMCP bool) Destination {
	if !isMCP || t.Recipe != "" {
		if _, ok := outboundFields[t]; ok {
			return Outbound
		}
		if _, ok := egressFields[t]; ok {
			return Egress
		}
		if openEgress[t] {
			return OpenEgress
		}
	}
	if isMCP && (openWorld || !readOnly) {
		return OpenEgress
	}
	return None
}

// NeedsRecipients reports whether an outbound subject's consent must bind recipients: every
// outbound tool but an event, whose attendees are optional.
func NeedsRecipients(t Target) bool {
	_, outbound := outboundFields[t]
	return outbound && !eventTargets[t]
}

// Recipients reads the canonical recipients a call of an outbound tool names, sorted and unique;
// nil for any other tool. Arguments that are not an object of strings or string lists are an
// error, never an empty set.
func Recipients(t Target, raw json.RawMessage) ([]string, error) {
	fields, ok := outboundFields[t]
	if !ok {
		return nil, nil
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(raw, &args); err != nil || args == nil {
		return nil, errors.New("recipients: the arguments are not a JSON object")
	}
	var out []string
	for _, field := range fields {
		values, err := stringOrList(args[field])
		if err != nil {
			return nil, fmt.Errorf("recipients: %s %w", field, err)
		}
		for _, v := range values {
			if c := CanonicalRecipient(v); c != "" {
				out = append(out, c)
			}
		}
	}
	return sortedSet(out), nil
}

var errNoRecipient = errors.New("recipients: the call names no recipient")

// RecipientsOutside returns the canonical recipients a call of an outbound tool names that s does
// not bind, sorted; nil when s binds them all, and for any other tool. s may store any spelling.
// A call whose recipients cannot be read, or a send that names nobody, is an error: a check that
// cannot read the call never lets it through.
func RecipientsOutside(t Target, s Subject, raw json.RawMessage) ([]string, error) {
	called, err := Recipients(t, raw)
	if err != nil {
		return nil, err
	}
	if len(called) == 0 && NeedsRecipients(t) {
		return nil, errNoRecipient
	}
	var outside []string
	for _, r := range called {
		if !slices.ContainsFunc(s.Recipients, func(bound string) bool { return CanonicalRecipient(bound) == r }) {
			outside = append(outside, r)
		}
	}
	return outside, nil
}

// Domains reads the registrable domain of a call of an egress tool; nil for any other tool, and
// for a browser call that leaves out a url it may omit. A missing or unreadable URL is an error.
// A browser tool's url is read as the browser reads it, a bare host as https (browserDomain).
func Domains(t Target, raw json.RawMessage) ([]string, error) {
	field, ok := egressFields[t]
	if !ok {
		return nil, nil
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(raw, &args); err != nil || args == nil {
		return nil, errors.New("domains: the arguments are not a JSON object")
	}
	value, present := args[field]
	if !present && urlOptional[t] {
		return nil, nil
	}
	var u string
	if err := json.Unmarshal(value, &u); err != nil {
		return nil, fmt.Errorf("domains: %s is not a string", field)
	}
	read := RegistrableDomain
	if t.Recipe == browserRecipe {
		read = browserDomain
	}
	domain, err := read(u)
	if err != nil {
		return nil, err
	}
	return []string{domain}, nil
}

const browserRecipe = "recipe:browser"

// browserDomain reads a browser tool's url as the browser sidecar does: a bare host, with no
// scheme, is https (browser-tools.json: "Bare hosts are normalized to https"). A url with any
// other scheme is read as RegistrableDomain reads it, so only http and https pass. A bare value
// with user info is refused: `javascript:x@go.dev` would read as user `javascript:x` at go.dev.
func browserDomain(rawURL string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("domain of %q: %w", rawURL, err)
	}
	if u.Scheme != "" {
		return RegistrableDomain(rawURL)
	}
	if bare, err := url.Parse("https://" + rawURL); err != nil || bare.User != nil {
		return "", fmt.Errorf("domain of %q: %w", rawURL, errNotAWebURL)
	}
	return RegistrableDomain("https://" + rawURL)
}

// DomainsOutside returns the registrable domain a call of an egress tool reaches when s does not
// bind it; nil when s binds it, and for any other tool. A call whose URL cannot be read is an
// error: a check that cannot read the call never lets it through.
func DomainsOutside(t Target, s Subject, raw json.RawMessage) ([]string, error) {
	called, err := Domains(t, raw)
	if err != nil {
		return nil, err
	}
	var outside []string
	for _, d := range called {
		if !bindsDomain(s, d) {
			outside = append(outside, d)
		}
	}
	return outside, nil
}

// bindsDomain reports whether s binds a registrable domain. s may store any spelling: a host, a
// sub-host or a URL binds its registrable domain, and AnySite alone binds every domain.
func bindsDomain(s Subject, domain string) bool {
	return ReachesAnySite(s) || slices.ContainsFunc(s.Domains, func(bound string) bool {
		canonical, err := CanonicalDomain(bound)
		return err == nil && canonical == domain
	})
}

func stringOrList(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, errors.New("is neither a string nor a list of strings")
	}
	return many, nil
}
