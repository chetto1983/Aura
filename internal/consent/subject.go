// Package consent is what an operator approved a scheduled agent_job to do: the destructive
// subjects its runs may call, the recipients its sends may reach, and whether the chat trial showed
// each one working (docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md). It is a
// leaf: the task tool, the gateway and the scheduler share it with no import cycle.
package consent

import "slices"

// Target names a tool the way its destination is known: a managed MCP recipe's raw tool under
// its recipe source (messagedrafts.TrustedOutboundTarget), a built-in by its name with Recipe "".
type Target struct{ Recipe, Tool string }

// Subject is one destructive (tool, action) the consent allows, as the gateway's subjectFor
// derives it. Recipients bind a send. Domains and DefinitionDigest have no writer left; migration
// 0168 drops their columns. Tried records the card's ✓ (the trial ran it) or ⚠.
type Subject struct {
	Tool             string   `json:"tool"`
	Action           string   `json:"action,omitempty"`
	Recipients       []string `json:"recipients,omitempty"`
	Domains          []string `json:"domains,omitempty"`
	DefinitionDigest string   `json:"definition_digest,omitempty"`
	Tried            bool     `json:"tried"`
}

// Consent is what a scheduled run of a task may call: the task's subjects, as its run loaded
// them. An empty consent is still a consent, and it allows no destructive call.
type Consent struct {
	TaskID, RunID string
	Subjects      []Subject
}

// Find returns the subject the consent holds for (tool, action), if it holds one.
func (c Consent) Find(tool, action string) (Subject, bool) {
	i := slices.IndexFunc(c.Subjects, func(s Subject) bool { return s.Tool == tool && s.Action == action })
	if i < 0 {
		return Subject{}, false
	}
	return c.Subjects[i], true
}

// Evidence is one call the trial made: its subject and the canonical recipients it reached.
type Evidence struct {
	Tool, Action string
	Recipients   []string
}

// Mark returns the declared subjects with Tried set where the trial ran the same subject, and
// the trial's recipients merged into the declared ones. The input is not changed.
func Mark(declared []Subject, ev []Evidence) []Subject {
	out := make([]Subject, len(declared))
	for i, s := range declared {
		s.Recipients = slices.Clone(s.Recipients)
		for _, e := range ev {
			if e.Tool != s.Tool || e.Action != s.Action {
				continue
			}
			s.Tried = true
			s.Recipients = append(s.Recipients, e.Recipients...)
		}
		s.Recipients = sortedSet(s.Recipients)
		out[i] = s
	}
	return out
}

// sortedSet sorts and deduplicates values; nil and empty stay nil, so a subject with no binding
// encodes no field.
func sortedSet(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	values = slices.Clone(values)
	slices.Sort(values)
	return slices.Compact(values)
}
