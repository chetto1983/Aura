package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/consent"
)

// consentGoalRunes bounds the goal on the card: within one card line, and long enough that the
// operator reads what the runs will do. A longer goal is refused, never cut: the operator approves
// only a goal they saw whole.
const consentGoalRunes = 1000

// noDestructiveTools is the card's tools line of a task whose runs take no destructive action.
// No subject line can read so: each starts with subjectMarker.
const noDestructiveTools = "none"

// subjectMarker starts each subject on the card's tools line: the cockpit reads a subject only
// with it (web/src/approvals/scheduledConsent.ts), and Telegram shows each one as a list item.
const subjectMarker = "- "

// consentQuestion is the agent_job's approval card, one value per line, as
// approvaltext.ScheduledConsentKey parses it. It lists the destructive subjects its runs may take,
// each with the recipients of a send; a task with none says so. The goal is the only free text:
// flatLine keeps it on one line.
func consentQuestion(job agentJob, subjects []consent.Subject, digest string) string {
	tools := noDestructiveTools
	if len(subjects) > 0 {
		lines := make([]string, len(subjects))
		for i, s := range subjects {
			lines[i] = subjectLine(s)
		}
		tools = strings.Join(lines, "; ")
	}
	return strings.Join([]string{
		"Approve this scheduled agent_job and the destructive tools its runs may use?",
		"goal: " + taskGoal(job.args.Payload),
		"schedule: " + approvalSchedule(job.spec),
		"first run: " + approvalWhen(job.next, LocationOrUTC(job.spec.TZ)),
		"tools: " + tools,
		"sha256: " + digest,
	}, "\n")
}

// approvalSchedule is the cadence the card names.
func approvalSchedule(spec resolvedSpec) string {
	switch spec.ScheduleKind {
	case "every":
		return fmt.Sprintf("every %dm", spec.EveryMinutes)
	case "cron":
		return fmt.Sprintf("cron %q", spec.CronExpr)
	default:
		return "once"
	}
}

// approvalWhen is the first fire as the operator reads it.
func approvalWhen(next time.Time, loc *time.Location) string {
	return fmt.Sprintf("%s (%s)", next.In(loc).Format("02/01 15:04"), loc.String())
}

// payloadGoal is the goal as the payload stores it.
func payloadGoal(payload []byte) string {
	var fields struct {
		Goal string `json:"goal"`
	}
	_ = json.Unmarshal(payload, &fields)
	return fields.Goal
}

// taskGoal is the goal as the card shows it, on one line (flatLine).
func taskGoal(payload []byte) string { return flatLine(payloadGoal(payload)) }

// errGoalTooLong is a goal the card cannot show whole.
var errGoalTooLong = fmt.Errorf("task schedule: the agent_job's goal is longer than its approval card shows (%d characters). "+
	"Shorten the goal and call it again. Nothing was scheduled", consentGoalRunes)

// errGoalUnshowable is a goal holding a character the card drops when it renders the goal (a
// control, a Unicode tag character, a bidi override): the run would read text the operator never saw.
var errGoalUnshowable = errors.New("task schedule: the agent_job's goal holds characters its approval card cannot show " +
	"(a control or invisible character). Rewrite the goal in plain text and call it again. Nothing was scheduled")

// checkGoalFits refuses a goal the card cannot show whole: longer than it shows, or holding a
// character it drops. Whitespace is kept apart from that: the card shows it as one space.
func checkGoalFits(payload []byte) error {
	if strings.ContainsFunc(payloadGoal(payload), func(r rune) bool { return !unicode.IsPrint(r) && !unicode.IsSpace(r) }) {
		return errGoalUnshowable
	}
	if utf8.RuneCountInString(taskGoal(payload)) > consentGoalRunes {
		return errGoalTooLong
	}
	return nil
}

func subjectLine(s consent.Subject) string {
	line := subjectMarker + strings.TrimSpace(s.Tool+" "+s.Action)
	if len(s.Recipients) > 0 {
		line += " (recipients: " + strings.Join(s.Recipients, ", ") + ")"
	}
	return line
}
