package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/consent"
)

// consentGoalRunes bounds the goal on the card: within one card line, and long enough that the
// operator reads what the runs will do. A longer goal is refused, never cut: the operator approves
// only a goal they saw whole.
const consentGoalRunes = 1000

// consentQuestion is the agent_job's approval card, one value per line, as
// approvaltext.ScheduledConsentKey parses it. Each subject carries its mark, ✓ when the trial ran
// it and ⚠ when not, and its recipients or domains, or "any site"; the last line names the
// subjects that can send data to any site. The goal is the only free text: flatText keeps it on
// one line.
func (t *TaskTool) consentQuestion(job agentJob, subjects []consent.Subject, digest string) string {
	tools := make([]string, len(subjects))
	var open []string
	for i, s := range subjects {
		tools[i] = subjectLine(s)
		if tool, ok := t.Tools.Get(s.Tool); ok && reachesAnySite(tool.Spec(), s) {
			open = append(open, subjectLabel(s))
		}
	}
	openLine := "none"
	if len(open) > 0 {
		openLine = strings.Join(open, ", ")
	}
	return strings.Join([]string{
		"Approve this scheduled agent_job and the tools its runs may use?",
		"goal: " + taskGoal(job.args.Payload),
		"schedule: " + approvalSchedule(job.spec),
		"first run: " + approvalWhen(job.next, LocationOrUTC(job.spec.TZ)),
		"tools: " + strings.Join(tools, "; "),
		"can send data to any site: " + openLine,
		"sha256: " + digest,
	}, "\n")
}

// taskGoal is the goal as the card shows it, on one line (flatLine).
func taskGoal(payload []byte) string {
	var fields struct {
		Goal string `json:"goal"`
	}
	_ = json.Unmarshal(payload, &fields)
	return flatLine(fields.Goal)
}

// errGoalTooLong is a goal the card cannot show whole.
var errGoalTooLong = fmt.Errorf("task schedule: the agent_job's goal is longer than its approval card shows (%d characters). "+
	"Shorten the goal and call it again. Nothing was scheduled", consentGoalRunes)

// checkGoalFits refuses a goal longer than the card shows.
func checkGoalFits(payload []byte) error {
	if utf8.RuneCountInString(taskGoal(payload)) > consentGoalRunes {
		return errGoalTooLong
	}
	return nil
}

// reachesAnySite reports whether a subject's runs can send data to any public host: an open-egress
// tool, or an egress tool its task declared for any site.
func reachesAnySite(spec Spec, s consent.Subject) bool {
	return ConsentDestination(spec) == consent.OpenEgress || consent.ReachesAnySite(s)
}

func subjectLabel(s consent.Subject) string {
	return strings.TrimSpace(s.Tool + " " + s.Action)
}

func subjectLine(s consent.Subject) string {
	mark := "⚠"
	if s.Tried {
		mark = "✓"
	}
	line := mark + " " + subjectLabel(s)
	if len(s.Recipients) > 0 {
		line += " (recipients: " + strings.Join(s.Recipients, ", ") + ")"
	}
	switch {
	case consent.ReachesAnySite(s):
		line += " (any site)"
	case len(s.Domains) > 0:
		line += " (domains: " + strings.Join(s.Domains, ", ") + ")"
	}
	return line
}
