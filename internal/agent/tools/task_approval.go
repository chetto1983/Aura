package tools

import (
	"encoding/json"
	"fmt"
	"time"
)

// The words a scheduled task's approval shows the operator: the consent card of an agent_job
// (task_consent.go), and the question and reminder of a task still pending_approval, which only
// the CLI and a message's review create now (docs/superpowers/specs/2026-11-05-scheduled-delivery-
// defaults-and-messages-design.md, Part 3). The model's own schedule call parks no approval:
// an agent_job is created from its consent card, and every other kind's tier never reaches a gate.

const taskSummaryMaxRunes = 160

// approvalSchedule is the cadence the question names.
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

// taskSummary is what the task runs, on one line: an agent_job's goal, a reminder's text, else
// the kind's name.
func taskSummary(kind string, payload json.RawMessage) string {
	field := map[string]string{"agent_job": "goal", "reminder": "text"}[kind]
	if field == "" {
		return kind
	}
	var fields map[string]any
	_ = json.Unmarshal(payload, &fields)
	value, _ := fields[field].(string)
	if value = flatText(value, taskSummaryMaxRunes); value == "" {
		return "(no goal)"
	}
	return value
}

// ApprovalQuestion is the host-authored question for a task awaiting approval, in the zone the
// task row stores. The resume transaction recomputes it from the row and accepts only a pause
// that asks exactly this (decision 35), so the model cannot relay an innocent question over a
// pending job's id.
func ApprovalQuestion(kind, taskID, scheduleKind, cronExpr string, everyMinutes int, tz string, next time.Time, payload json.RawMessage) string {
	spec := resolvedSpec{ScheduleKind: scheduleKind, CronExpr: cronExpr, EveryMinutes: everyMinutes, TZ: tz}
	return approvalQuestion(kind, taskID, spec, next, payload)
}

// ApprovalReminderQuestion is the bounded question minted by the approval sweep.
func ApprovalReminderQuestion(kind, taskID string) string {
	return fmt.Sprintf("Scheduled %s task %s needs your approval. Approve or reject it below.", kind, shortScheduledTaskID(taskID))
}

func approvalQuestion(kind, taskID string, spec resolvedSpec, next time.Time, payload json.RawMessage) string {
	return fmt.Sprintf("Approve scheduled %s task %s (%s), first run %s? It runs: %s. It will not run until you approve.",
		kind, shortScheduledTaskID(taskID), approvalSchedule(spec), approvalWhen(next, LocationOrUTC(spec.TZ)), taskSummary(kind, payload))
}
