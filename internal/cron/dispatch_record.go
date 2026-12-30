package cron

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
)

// RunNotifier queues a run for its person's devices, which are told of it by its id alone: the words
// and the conversation are read from the run when the notice is sent. The composition root adapts the
// push store onto it.
type RunNotifier interface {
	QueueRun(ctx context.Context, identityID, runID string) error
}

// recordToOrigin writes the run's outcome into the conversation homeTask chose. It is
// deliberately NOT part of notify: a push tells a person who is elsewhere, a record is what
// they find in their chats. Both are wanted, and the live measurement that prompted this had
// the push succeed while no conversation learned anything.
//
// A push that failed is said so beside the outcome. Measured 2026-10-05: a WhatsApp
// reminder that reached nobody appeared here as plain text, which read as delivered.
// A failure that asked for silence asked it of both, and leaves nothing here either.
//
// The record names its author: measured 2026-11-28, a turn did not recognise as a job's the
// report it found as plain assistant text. A turn that is running there is left alone: the
// report neither enters its answer nor starts another (operator, 2026-12-27), and stands after it
// (record_wait.go). The devices are told meanwhile: a reminder is on time. A followed mail's notice
// is read from its record, so it is queued with it.
//
// Best-effort. The work already happened and is already on the run ledger, so a
// failed write or push is a WARN and never a run failure.
func (d *Dispatch) recordToOrigin(ctx context.Context, task Task, runID, summary string, runErr, undelivered error) {
	if !recorded(task) || d.deps.ConversationRecorder == nil || task.OriginConversationID == "" || suppressed(runErr) {
		return
	}
	text := summary
	if runErr != nil {
		text = recordedFailure(task, runErr, summary)
	}
	if text == "" {
		return
	}
	note := undeliveredNote(task, undelivered)
	withRecord := task.Kind == KindMailFollow
	err := d.whenAnswered(ctx, task, runID, func(ctx context.Context, task Task) error {
		err := d.record(ctx, task, runID, text, note)
		if err != nil {
			slog.Warn("cron: could not record the run outcome in its conversation",
				"kind", task.Kind, "conversation", task.OriginConversationID, "err", err)
		} else if withRecord {
			d.queueForDevices(ctx, task, runID)
		}
		return err
	})
	if err == nil && !withRecord {
		d.queueForDevices(ctx, task, runID)
	}
}

// recorded reports whether a task's result is written in its conversation. With no notification it stays
// on the run ledger, but for a followed mail: the person asked for that news, and its sweep has it once.
func recorded(task Task) bool {
	return task.NotifyRoute != string(RouteNone) || task.Kind == KindMailFollow
}

// queueForDevices has the person's devices told of a result in its conversation.
// A route that reaches a channel has told them there. A message sent and the system's own work are not
// told: only what the person waits for is. Best-effort, as the record is.
func (d *Dispatch) queueForDevices(ctx context.Context, task Task, runID string) {
	told := []TaskKind{KindReminder, KindAgentJob, KindMemoryTidy, KindMailFollow}
	if d.deps.RunNotices == nil || task.NotifyRoute != string(RouteStdout) || !slices.Contains(told, task.Kind) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, completeRunTimeout)
	defer cancel()
	if err := d.deps.RunNotices.QueueRun(ctx, task.IdentityID, runID); err != nil {
		slog.Warn("cron: the person's devices will not be told of the run", "task", task.ID, "run", runID, "err", err)
	}
}

// undeliveredNote is Aura's line beside a record whose push failed; empty when it did not. Why it
// failed is in the log alone: the error can carry an account or an id of the person's.
func undeliveredNote(task Task, undelivered error) string {
	var owner interface{ OwnerUnknown() bool }
	var partly partlyDelivered
	var again triedAgain
	switch {
	case undelivered == nil:
		return ""
	case task.NotifyRoute == string(RouteStdout) && errors.As(undelivered, &owner) && owner.OwnerUnknown():
		// This conversation may be on no channel at all, and then the record is all there was to deliver.
		return ""
	case errors.As(undelivered, &partly):
		return "\n\nNot delivered via " + task.NotifyRoute + partlyWords + "."
	case errors.As(undelivered, &again):
		return "\n\nNot delivered via " + task.NotifyRoute + retryWords + "."
	}
	return "\n\nNot delivered via " + task.NotifyRoute + "."
}

// record writes the outcome under its author, then Aura's delivery note. An agent_job's outcome,
// and a memory tidy's, is generated text that may relay what its run read. It goes through the
// report seam, which frames it and keeps the note outside the frame, as Aura's own words; until
// 2026-11-28 it was stored raw and reached every later turn unescaped. A reminder is the operator's
// own words, and a watch's record frames the mail already.
func (d *Dispatch) record(ctx context.Context, task Task, runID, text, note string) error {
	if task.Kind == KindAgentJob || task.Kind == KindMemoryTidy {
		return d.deps.ConversationRecorder.AppendReportTurn(ctx, task.OriginConversationID, RunDeliveryKey(runID), scheduledAuthor(task), text, note)
	}
	return d.deps.ConversationRecorder.AppendAssistantTurn(ctx, task.OriginConversationID, RunDeliveryKey(runID), scheduledRecordText(task, text+note))
}

// RunDeliveryKey is the delivery key of a run's record.
func RunDeliveryKey(runID string) string { return "run:" + runID }

// scheduledRecordText prefixes a record with its author, so a later turn reading the history
// does not take the report for its own words. The id is whole: it is what task action=history
// takes, and a UUIDv7's first characters are only its timestamp, shared by a task and the one
// that replaced it a minute later. A person never reads the line: RecordForPerson takes it off.
func scheduledRecordText(task Task, text string) string {
	return scheduledAuthor(task) + "\n\n" + text
}

// scheduledAuthor is the line a record opens with.
func scheduledAuthor(task Task) string {
	return fmt.Sprintf("[Scheduled task %s %s]", task.Kind, task.ID)
}

// authorLine matches scheduledAuthor's line, and the two forms it had on 2026-11-28, still on stored
// rows: one newline after it, and before that "report —" with the id's first eight characters.
var authorLine = regexp.MustCompile(`\A\[Scheduled task (?:report — )?[a-z_]+ [0-9a-f]{8}(?:(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})?\]\n\n?`)

// partlyWords and retryWords follow the route in the note of a push that is no news to a person: it
// reached them on another of their accounts, or a later try may still.
const (
	partlyWords = " to every linked account"
	retryWords  = " yet, Aura will try again"
)

// deliveryNote matches the note a record ends with, undeliveredNote's and copyUpgradeNotice's. Until
// 2026-12-30 the error followed the route after a colon, and email was a route until 2026-12-14.
var deliveryNote = regexp.MustCompile(`(?s)\A(.*)\n\nNot delivered via (stdout|telegram|whatsapp|email)` +
	`(` + partlyWords + `|` + retryWords + `)?(?:\.|: (.*))\z`)

// RecordForPerson is a stored record in its words alone, and the name of the channel its push failed
// on for good, "" when none did: the author line and the note serve the model (operator, 2026-12-27 and
// 2026-12-30).
func RecordForPerson(record string) (words, undelivered string) {
	words = authorLine.ReplaceAllString(record, "")
	if words == record {
		return record, ""
	}
	note := deliveryNote.FindStringSubmatch(words)
	// A note stands after the report's frame: one inside it is the report's own words.
	if note == nil || strings.Contains(note[4], "</tool_output>") {
		return words, ""
	}
	if note[3] != "" {
		return note[1], ""
	}
	switch note[2] {
	case string(RouteWhatsApp):
		return note[1], "WhatsApp"
	case "email":
		return note[1], "email"
	}
	// stdout pushes into the chat the task was asked in, and only Telegram has chats of its own.
	return note[1], "Telegram"
}
