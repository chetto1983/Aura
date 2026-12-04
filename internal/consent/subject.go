// Package consent is what an operator approved a scheduled agent_job to do: the destructive
// subjects its runs may call and the recipients its sends may reach
// (docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md). It is a leaf: the
// task tool, the gateway and the scheduler share it with no import cycle.
package consent

import "slices"

// Target names a tool the way its destination is known: a managed MCP recipe's raw tool under
// its recipe source (messagedrafts.TrustedOutboundTarget), a built-in by its name with Recipe "".
// RecipientFields are the argument fields the tool declares as naming its recipients.
type Target struct {
	Recipe, Tool    string
	RecipientFields []string
}

// declared reports whether the tool declares its recipient fields, rather than having a row in the
// hand-written table.
func (t Target) declared() bool { return len(t.RecipientFields) > 0 }

// Subject is one destructive (tool, action) the consent allows, as the gateway's subjectFor
// derives it. Recipients bind a send.
type Subject struct {
	Tool       string   `json:"tool"`
	Action     string   `json:"action,omitempty"`
	Recipients []string `json:"recipients,omitempty"`
}

// Consent is what a scheduled run of a task may call: the task's subjects, as its run loaded
// them. An empty consent is still a consent, and it allows no destructive call.
type Consent struct {
	Subjects []Subject
}

// Find returns the subject the consent holds for (tool, action), if it holds one.
func (c Consent) Find(tool, action string) (Subject, bool) {
	i := slices.IndexFunc(c.Subjects, func(s Subject) bool { return s.Tool == tool && s.Action == action })
	if i < 0 {
		return Subject{}, false
	}
	return c.Subjects[i], true
}

// sortedSet sorts and deduplicates values; nil and empty stay nil.
func sortedSet(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	values = slices.Clone(values)
	slices.Sort(values)
	return slices.Compact(values)
}
