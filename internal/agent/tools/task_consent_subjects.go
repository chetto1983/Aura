package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/chetto1983/aura/internal/consent"
)

// declaredTool is one entry of an agent_job's `tools`: a subject its runs will use, with the
// recipients or sites it reaches.
type declaredTool struct {
	Tool       string   `json:"tool"`
	Action     string   `json:"action"`
	Recipients []string `json:"recipients"`
	Domains    []string `json:"domains"`
}

var (
	errNoToolRegistry = errors.New("task schedule: an agent_job cannot be scheduled here, because no tool list can be checked. Nothing was scheduled; tell the operator")
	errNoDeclaredTool = errors.New("task schedule: an agent_job needs `tools`, the tools its runs will use (each {tool, action, recipients, domains}), " +
		"after you have done the work once in this chat. Nothing was scheduled")
)

// ConsentTarget names a tool as the consent's tables know it: a managed recipe's raw tool under
// its recipe, any other tool by its registered name.
func ConsentTarget(spec Spec) consent.Target {
	if spec.TrustedRecipeSource != "" {
		return consent.Target{Recipe: spec.TrustedRecipeSource, Tool: spec.TrustedRecipeTool}
	}
	return consent.Target{Tool: spec.Name}
}

// ConsentDestination classifies a tool for its consent, for the card and for a run's check alike.
// Until the bridge carries the MCP open-world hint, an MCP tool in none of the tables is taken as
// open-world: it is shown as open egress, never as ordinary.
func ConsentDestination(spec Spec) consent.Destination {
	return consent.Classify(ConsentTarget(spec), true, !spec.Mutating, spec.MCPServer != "")
}

// ConsentEvidence reads one call a trial made, as its ledger row or its resolved draft kept it.
// A call whose tool is gone, whose multiplexed action is unreadable, or whose recipients or URL
// cannot be read marks nothing: unreadable arguments only ever turn a ✓ into ⚠.
func ConsentEvidence(reg *Registry, toolName, args string) (consent.Evidence, bool) {
	tool, ok := reg.Get(toolName)
	if !ok {
		return consent.Evidence{}, false
	}
	spec, raw := tool.Spec(), json.RawMessage(args)
	ev := consent.Evidence{Tool: spec.Name}
	if spec.Multiplexed {
		var head struct {
			Action string `json:"action"`
		}
		if json.Unmarshal(raw, &head) != nil || head.Action == "" {
			return consent.Evidence{}, false
		}
		ev.Action = head.Action
	}
	target := ConsentTarget(spec)
	var err error
	if ev.Recipients, err = consent.Recipients(target, raw); err != nil ||
		slices.ContainsFunc(ev.Recipients, func(r string) bool { return strings.ContainsFunc(r, unsafeRecipientRune) }) {
		return consent.Evidence{}, false
	}
	if ev.Domains, err = consent.Domains(target, raw); err != nil {
		return consent.Evidence{}, false
	}
	return ev, true
}

// declaredSubjects checks an agent_job's `tools` against the registry and returns its subjects,
// canonical and merged by (tool, action). tool_search is the loader, never a subject, and is
// left out.
func (t *TaskTool) declaredSubjects(declared []declaredTool) ([]consent.Subject, error) {
	if t.Tools == nil {
		return nil, errNoToolRegistry
	}
	var out []consent.Subject
	for _, d := range declared {
		name, action := strings.TrimSpace(d.Tool), strings.TrimSpace(d.Action)
		if IsLoader(name) {
			continue
		}
		subject, err := t.declaredSubject(name, action, d)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(out, func(s consent.Subject) bool { return s.Tool == name && s.Action == action })
		if i < 0 {
			out = append(out, subject)
			continue
		}
		out[i].Recipients = append(out[i].Recipients, subject.Recipients...)
		out[i].Domains = append(out[i].Domains, subject.Domains...)
	}
	if len(out) == 0 {
		return nil, errNoDeclaredTool
	}
	for _, s := range out {
		if slices.Contains(s.Domains, consent.AnySite) && slices.ContainsFunc(s.Domains, func(d string) bool { return d != consent.AnySite }) {
			return nil, fmt.Errorf("task schedule: %s's domains mix \"*\" (any site) with named sites. "+
				"Declare either [\"*\"] alone or only the sites' domains. Nothing was scheduled", subjectLabel(s))
		}
	}
	return consent.Mark(out, nil), nil
}

func (t *TaskTool) declaredSubject(name, action string, d declaredTool) (consent.Subject, error) {
	tool, ok := t.Tools.Get(name)
	if !ok {
		return consent.Subject{}, fmt.Errorf("task schedule: tools names %q, which is not one of your tools. "+
			"Name each tool exactly as you call it. Nothing was scheduled", name)
	}
	spec := tool.Spec()
	if err := checkAction(spec, action); err != nil {
		return consent.Subject{}, err
	}
	dest := ConsentDestination(spec)
	recipients, err := declaredRecipients(name, dest, d.Recipients)
	if err != nil {
		return consent.Subject{}, err
	}
	domains, err := declaredDomains(name, dest, d.Domains)
	if err != nil {
		return consent.Subject{}, err
	}
	return consent.Subject{Tool: name, Action: action, Recipients: recipients, Domains: domains}, nil
}

// checkAction requires an action of a multiplexed tool, one its schema offers, and refuses one on
// any other tool: the gateway's subject carries an action only for a multiplexed tool.
func checkAction(spec Spec, action string) error {
	if !spec.Multiplexed {
		if action != "" {
			return fmt.Errorf("task schedule: %s takes no action, but tools gives it %q. Leave action out for it. Nothing was scheduled", spec.Name, action)
		}
		return nil
	}
	actions := schemaActions(spec)
	if !slices.Contains(actions, action) {
		return fmt.Errorf("task schedule: %s needs one of its actions in tools (%s), not %q. Nothing was scheduled",
			spec.Name, strings.Join(actions, ", "), action)
	}
	return nil
}

// schemaActions are the values a tool's schema offers for `action`.
func schemaActions(spec Spec) []string {
	var schema struct {
		Properties struct {
			Action struct {
				Enum []string `json:"enum"`
			} `json:"action"`
		} `json:"properties"`
	}
	_ = json.Unmarshal(spec.Parameters, &schema)
	return schema.Properties.Action.Enum
}

func declaredRecipients(tool string, dest consent.Destination, values []string) ([]string, error) {
	if len(values) > 0 && dest != consent.Outbound {
		return nil, fmt.Errorf("task schedule: %s sends nothing to a person, so it takes no recipients in tools. Nothing was scheduled", tool)
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		c := consent.CanonicalRecipient(v)
		if c == consent.AnySite {
			return nil, fmt.Errorf("task schedule: a recipient is never \"*\": %s must name every address or number it sends to. Nothing was scheduled", tool)
		}
		if c == "" || strings.ContainsFunc(c, unsafeRecipientRune) {
			return nil, fmt.Errorf("task schedule: %q is not a recipient (an email address, a phone number or a WhatsApp id). Nothing was scheduled", v)
		}
		out = append(out, c)
	}
	return out, nil
}

// unsafeRecipientRune refuses what no address holds and what would let a recipient forge the
// card's own words: space, a control, a list or group separator.
func unsafeRecipientRune(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(",;()", r) || !unicode.IsPrint(r)
}

func declaredDomains(tool string, dest consent.Destination, values []string) ([]string, error) {
	if len(values) > 0 && dest != consent.Egress {
		return nil, fmt.Errorf("task schedule: %s opens no URL, so it takes no domains in tools, \"*\" (any site) included. Nothing was scheduled", tool)
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) == consent.AnySite {
			out = append(out, consent.AnySite)
			continue
		}
		domain, err := consent.CanonicalDomain(v)
		if err != nil {
			return nil, fmt.Errorf("task schedule: %q is not a site's domain (such as go.dev). Nothing was scheduled", v)
		}
		out = append(out, domain)
	}
	return out, nil
}

// requireBindings refuses a consent whose outbound subject names no recipient, or whose egress
// subject names no site, declared or found in the trial: a run could reach nobody with it.
func (t *TaskTool) requireBindings(subjects []consent.Subject) error {
	for _, s := range subjects {
		tool, ok := t.Tools.Get(s.Tool)
		if !ok {
			return fmt.Errorf("task schedule: %s is no longer one of your tools. Nothing was scheduled", s.Tool)
		}
		spec := tool.Spec()
		switch ConsentDestination(spec) {
		case consent.Outbound:
			if consent.NeedsRecipients(ConsentTarget(spec)) && len(s.Recipients) == 0 {
				return fmt.Errorf("task schedule: %s sends to people, so tools must name its recipients. Nothing was scheduled", s.Tool)
			}
		case consent.Egress:
			if len(s.Domains) == 0 {
				return fmt.Errorf("task schedule: %s opens web pages, so tools must name their domains (such as go.dev). Nothing was scheduled", s.Tool)
			}
		}
	}
	return nil
}
