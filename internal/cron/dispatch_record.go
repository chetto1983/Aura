package cron

import (
	"context"
	"fmt"
	"log/slog"
)

// ReportSteerer hands a finished run's record to the turn its owner is running in the conversation,
// delivered after that turn's next tool round. The composition root adapts the steer queue and
// the runner's live-turn registry onto it, so cron imports neither.
type ReportSteerer interface {
	SteerReport(identityID, conversationID, text string) error
}

// recordToOrigin writes the run's outcome into the conversation it was scheduled
// from. It is deliberately NOT part of notify: a push tells an operator who is
// elsewhere, a record answers the operator who asked here. Both are wanted, and the
// live measurement that prompted this had the push succeed while the asking
// conversation learned nothing.
//
// A push that failed is said so beside the outcome. Measured 2026-10-05: a WhatsApp
// reminder that reached nobody appeared here as plain text, which read as delivered.
// A failure that asked for silence asked it of both, and leaves nothing here either.
//
// The record names its author, and an agent_job's record is also steered to a turn that
// may be running there: measured 2026-11-28, a run_now job recorded its report as plain
// assistant text while the turn that fired it slept and polled, never saw it, and in the
// next turn did not recognise the record as the job's.
//
// Best-effort. The work already happened and is already on the run ledger, so a
// failed write or push is a WARN and never a run failure.
func (d *Dispatch) recordToOrigin(ctx context.Context, task Task, summary string, runErr, undelivered error) {
	if task.NotifyRoute == string(RouteNone) || d.deps.ConversationRecorder == nil || task.OriginConversationID == "" || suppressed(runErr) {
		return
	}
	text := summary
	if runErr != nil {
		text = recordedFailure(task, runErr, summary)
	}
	if text == "" {
		return
	}
	if shelf := d.shelfOf(task); shelf != nil {
		if err := shelf.ShowTaskConversation(ctx, task.OriginConversationID, task.IdentityID); err != nil {
			slog.Warn("cron: the report is in a conversation that stays archived",
				"task", task.ID, "conversation", task.OriginConversationID, "err", err)
		}
	}
	note := undeliveredNote(task, undelivered)
	if err := d.record(ctx, task, text, note); err != nil {
		slog.Warn("cron: could not record the run outcome in its origin conversation",
			"kind", task.Kind, "conversation", task.OriginConversationID, "err", err)
	}
	d.steerToOrigin(task, scheduledRecordText(task, text+note))
}

// undeliveredNote is Aura's line beside a record whose push failed; empty when it did not.
func undeliveredNote(task Task, undelivered error) string {
	if undelivered == nil {
		return ""
	}
	return fmt.Sprintf("\n\nNot delivered via %s: %v", task.NotifyRoute, undelivered)
}

// record writes the outcome under its author, then Aura's delivery note. An agent_job's outcome,
// and a memory tidy's, is generated text that may relay what its run read. It goes through the
// report seam, which frames it as its steer copy is framed live and keeps the note outside the
// frame, as Aura's own words; until 2026-11-28 it was stored raw and reached every later turn
// unescaped. A reminder is the operator's own words, and a watch's record frames the mail already.
func (d *Dispatch) record(ctx context.Context, task Task, text, note string) error {
	if task.Kind == KindAgentJob || task.Kind == KindMemoryTidy {
		return d.deps.ConversationRecorder.AppendReportTurn(ctx, task.OriginConversationID, scheduledAuthor(task), text, note)
	}
	return d.deps.ConversationRecorder.AppendAssistantTurn(ctx, task.OriginConversationID, scheduledRecordText(task, text+note))
}

// steerToOrigin is limited to agent_job: a steer row still queued when a turn ends starts a
// follow-on turn (Runner.deliverLeftoverSteer), so a watch that runs every few minutes would
// buy a model call each time.
func (d *Dispatch) steerToOrigin(task Task, text string) {
	if task.Kind != KindAgentJob || d.deps.Steer == nil {
		return
	}
	if err := d.deps.Steer.SteerReport(task.IdentityID, task.OriginConversationID, text); err != nil {
		slog.Warn("cron: could not steer the run outcome to its origin conversation",
			"kind", task.Kind, "conversation", task.OriginConversationID, "err", err)
	}
}

// scheduledRecordText prefixes a record with its author, so a later turn reading the history
// does not take the report for its own words. The id is whole: it is what task action=history
// takes, and a UUIDv7's first characters are only its timestamp, shared by a task and the one
// that replaced it a minute later. The blank line keeps the two apart where the record is shown:
// Markdown joins one line to the next.
func scheduledRecordText(task Task, text string) string {
	return scheduledAuthor(task) + "\n\n" + text
}

// scheduledAuthor is the line a record opens with. A memory tidy signs with its title: the person
// reads the line, and the agent's task tool cannot reach a tidy by its id (operator, 2026-12-12, on
// the first live report).
func scheduledAuthor(task Task) string {
	if title := taskWords(task); task.Kind == KindMemoryTidy && title != "" {
		return title
	}
	return fmt.Sprintf("[Scheduled task %s %s]", task.Kind, task.ID)
}
