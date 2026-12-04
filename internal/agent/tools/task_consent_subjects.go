package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/chetto1983/aura/internal/consent"
)

// declaredTool is one entry of an agent_job's `tools`: a destructive action its runs will take,
// with the recipients a send reaches.
type declaredTool struct {
	Tool       string   `json:"tool"`
	Action     string   `json:"action"`
	Recipients []string `json:"recipients"`
}

var errNoToolRegistry = errors.New("task schedule: an agent_job cannot be scheduled here, because no tool list can be checked. Nothing was scheduled; tell the operator")

// ConsentTarget names a tool as the consent's tables know it: a managed recipe's raw tool under
// its recipe, any other tool by its registered name, with the recipient fields it declares.
func ConsentTarget(spec Spec) consent.Target {
	if spec.TrustedRecipeSource != "" {
		return consent.Target{Recipe: spec.TrustedRecipeSource, Tool: spec.TrustedRecipeTool, RecipientFields: spec.RecipientFields}
	}
	return consent.Target{Tool: spec.Name, RecipientFields: spec.RecipientFields}
}

// declaredSubjects checks an agent_job's `tools` against the registry and returns its destructive
// subjects, merged by (tool, action), each send's recipients canonical, sorted and unique (nil
// when it names none, so the store writes NULL). An entry a run's consent would not bind needs
// nothing and is left out with no error, tool_search among them; a tool the registry does not
// hold, or an action its schema does not offer, is still an error the model can act on.
func (t *TaskTool) declaredSubjects(declared []declaredTool) ([]consent.Subject, error) {
	if t.Tools == nil {
		return nil, errNoToolRegistry
	}
	out := []consent.Subject{}
	for _, d := range declared {
		name, action := strings.TrimSpace(d.Tool), strings.TrimSpace(d.Action)
		if IsLoader(name) {
			continue
		}
		subject, bound, err := t.declaredSubject(name, action, d)
		if err != nil {
			return nil, err
		}
		if !bound {
			continue
		}
		i := slices.IndexFunc(out, func(s consent.Subject) bool { return s.Tool == name && s.Action == action })
		if i < 0 {
			out = append(out, subject)
			continue
		}
		out[i].Recipients = append(out[i].Recipients, subject.Recipients...)
	}
	for i := range out {
		out[i].Recipients = slices.Compact(slices.Sorted(slices.Values(out[i].Recipients)))
	}
	return out, nil
}

// declaredSubject reads one declared entry. bound is false for an entry a run's consent would not
// bind. With no classifier wired every entry is kept: a tier that cannot be decided binds.
func (t *TaskTool) declaredSubject(name, action string, d declaredTool) (consent.Subject, bool, error) {
	tool, ok := t.Tools.Get(name)
	if !ok {
		return consent.Subject{}, false, fmt.Errorf("task schedule: tools names %q, which is not one of your tools. "+
			"Name each tool exactly as you call it. Nothing was scheduled", name)
	}
	spec := tool.Spec()
	if t.DestructiveSubject != nil && !t.DestructiveSubject(spec, action) {
		return consent.Subject{}, false, nil
	}
	if err := checkAction(spec, action); err != nil {
		return consent.Subject{}, false, err
	}
	recipients, err := declaredRecipients(name, ConsentTarget(spec), d.Recipients)
	if err != nil {
		return consent.Subject{}, false, err
	}
	return consent.Subject{Tool: name, Action: action, Recipients: recipients}, true, nil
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

// declaredRecipients reads the card's recipients for target the way its runs' calls are matched
// (consent.CardRecipient), so an entry is refused unless it names exactly one showable recipient.
func declaredRecipients(tool string, target consent.Target, values []string) ([]string, error) {
	if len(values) > 0 && !consent.IsOutbound(target) {
		return nil, fmt.Errorf("task schedule: %s sends nothing to a person, so it takes no recipients in tools. Nothing was scheduled", tool)
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		c, err := consent.CardRecipient(target, v)
		if err == nil && c == "*" {
			return nil, fmt.Errorf("task schedule: a recipient is never \"*\": %s must name every address or number it sends to. Nothing was scheduled", tool)
		}
		if err != nil || !consent.SafeRecipient(c) {
			return nil, fmt.Errorf("task schedule: %q is not a recipient (an email address, a phone number or a WhatsApp id). Nothing was scheduled", v)
		}
		out = append(out, c)
	}
	return out, nil
}

// requireBindings refuses a consent whose send declares no recipient: a run could reach nobody
// with it. A tool that declares its fields is exempt: a run with no recipient bound may still
// call it for what emails nobody (a delete_event of an event with no guests), and any recipient
// such a call names is outside the consent.
func (t *TaskTool) requireBindings(subjects []consent.Subject) error {
	for _, s := range subjects {
		tool, ok := t.Tools.Get(s.Tool)
		if !ok {
			return fmt.Errorf("task schedule: %s is no longer one of your tools. Nothing was scheduled", s.Tool)
		}
		target := ConsentTarget(tool.Spec())
		if consent.IsOutbound(target) && len(target.RecipientFields) == 0 && len(s.Recipients) == 0 {
			return fmt.Errorf("task schedule: %s sends to people, so tools must name its recipients. Nothing was scheduled", s.Tool)
		}
	}
	return nil
}
