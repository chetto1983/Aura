package cron

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"unicode/utf8"
)

// taskTitleRunes bounds a task conversation's title to one sidebar line.
const taskTitleRunes = 60

// TaskConversations tells a task whether the conversation it answers in still exists and
// opens one of its own when it does not. Consumer-declared like ConversationRecorder: the
// composition root adapts *conversations.Store, so cron imports no conversation package.
type TaskConversations interface {
	ConversationExists(ctx context.Context, conversationID, identityID string) (bool, error)
	CreateTaskConversation(ctx context.Context, identityID, title string) (string, error)
}

// TaskThreadRestorer brings back a conversation under its own id. A channel's thread has one
// deterministic id per account, so a task reporting there must keep that id: any other
// conversation is one the person's next message on the channel never reaches.
type TaskThreadRestorer interface {
	RestoreTaskConversation(ctx context.Context, conversationID, identityID string) error
}

// TaskConversationShelf keeps a conversation off the person's list until there is something to read
// in it. The memory tidy's needs it: a run takes its conversation before it knows whether it has
// anything to say. The proposals' stays there: a look never says anything.
type TaskConversationShelf interface {
	ShelveTaskConversation(ctx context.Context, conversationID, identityID string) error
	ShowTaskConversation(ctx context.Context, conversationID, identityID string) error
}

// TaskOriginSetter records the conversation a task answers in from now on. *Store
// satisfies it.
type TaskOriginSetter interface {
	SetTaskOrigin(ctx context.Context, taskID, conversationID string) error
}

// answersInItsOwnConversation is a kind that needs a conversation even when nobody scheduled it
// from one: agent_job, the memory tidy and the proposals for their ledger key, and the mail sweeps because their
// record is how the agent knows which mail "aprila" means.
func answersInItsOwnConversation(kind TaskKind) bool {
	return kind == KindAgentJob || isQuietJob(kind) || isMailSweep(kind)
}

// homeTask gives a task a conversation of its own when the one it answers in is gone or was
// never there. On the lab VM, 2026-10-14, the operator bulk-deleted their conversations, a daily
// goal's origin among them, and its next run lost every tool-ledger row to the conversation
// foreign key and its outcome to "conversation not found". On 2026-10-31 an agent_job scheduled
// with `aura task add` had no origin at all: its ledger key fell back to the job's non-UUID
// session, and a strict profile denied every tool it called. Either task moves into a
// conversation of its own and keeps it. While the origin exists nothing changes, a check that
// cannot be answered moves nothing, and a kind with no use for a conversation is left alone.
//
// Mail sweeps reporting on Telegram are the exception to moving: /clear deletes their thread, and the
// thread comes back under the same id, the only one the person's next message reaches.
func (d *Dispatch) homeTask(ctx context.Context, task Task) Task {
	home, err := d.resolveTaskHome(ctx, task)
	if err == nil && home.OriginConversationID != task.OriginConversationID {
		if err := d.deps.TaskOrigins.SetTaskOrigin(ctx, task.ID, home.OriginConversationID); err != nil {
			slog.Warn("cron: the task's new conversation was not recorded; this run answers there",
				"task", task.ID, "conversation", home.OriginConversationID, "err", err)
		}
	}
	return home
}

func (d *Dispatch) resolveTaskHome(ctx context.Context, task Task) (Task, error) {
	convs := d.deps.TaskConversations
	if convs == nil || d.deps.TaskOrigins == nil {
		return task, nil
	}
	if task.OriginConversationID == "" {
		if !answersInItsOwnConversation(task.Kind) {
			return task, nil
		}
		return d.openTaskConversation(ctx, task, "cron: the task was scheduled outside a conversation; it answers in one of its own")
	}
	exists, err := convs.ConversationExists(ctx, task.OriginConversationID, task.IdentityID)
	if err != nil {
		slog.Warn("cron: could not check the task's conversation; the run answers there anyway",
			"task", task.ID, "conversation", task.OriginConversationID, "err", err)
		return task, err
	}
	if exists {
		return task, nil
	}
	if restorer, ok := convs.(TaskThreadRestorer); ok && keepsItsThread(task) {
		// Best-effort: the push does not need the row, and only this run's record is lost.
		if err := restorer.RestoreTaskConversation(ctx, task.OriginConversationID, task.IdentityID); err != nil {
			slog.Warn("cron: the mail sweep's thread could not be restored; this run's record is lost",
				"task", task.ID, "conversation", task.OriginConversationID, "err", err)
			return task, err
		}
		return task, nil
	}
	return d.openTaskConversation(ctx, task, "cron: the task's conversation is gone; it answers in a conversation of its own")
}

func keepsItsThread(task Task) bool {
	return isMailSweep(task.Kind) && task.NotifyRoute == string(RouteTelegram)
}

// isMailSweep is the kinds that read a person's mail every few minutes.
func isMailSweep(kind TaskKind) bool { return kind == KindMailAlert || kind == KindMailFollow }

// isQuietJob is the kinds that run the model for a person off their boards: their conversation waits
// in the archive, and a failure never pauses them, because nobody would know.
func isQuietJob(kind TaskKind) bool { return kind == KindMemoryTidy || kind == KindProposals }

// The caller binds the new conversation to the task. Expiry binds it in the same
// transaction as the origin notice, after the old conversation's pause has closed.
func (d *Dispatch) openTaskConversation(ctx context.Context, task Task, moved string) (Task, error) {
	id, err := d.deps.TaskConversations.CreateTaskConversation(ctx, task.IdentityID, taskConversationTitle(task))
	if err != nil {
		slog.Warn("cron: the task needs a conversation of its own and none could be opened",
			"task", task.ID, "conversation", task.OriginConversationID, "err", err)
		return task, err
	}
	slog.Info(moved, "task", task.ID, "previous", task.OriginConversationID, "conversation", id)
	task.OriginConversationID = id
	if shelf := d.shelfOf(task); shelf != nil {
		if err := shelf.ShelveTaskConversation(ctx, id, task.IdentityID); err != nil {
			slog.Warn("cron: the task's conversation stays in the chat list with nothing in it yet",
				"task", task.ID, "conversation", id, "err", err)
		}
	}
	return task, nil
}

// shelfOf is where a task's conversation waits while the task has nothing to say: a quiet job's alone.
func (d *Dispatch) shelfOf(task Task) TaskConversationShelf {
	if !isQuietJob(task.Kind) {
		return nil
	}
	shelf, _ := d.deps.TaskConversations.(TaskConversationShelf)
	return shelf
}

// scheduledMark opens what a person reads of a schedule where nothing else says so.
const scheduledMark = "⏰ "

// taskConversationTitle names a task's own conversation after what the task does: an
// agent_job's goal or a reminder's text, else its kind.
func taskConversationTitle(task Task) string {
	what := taskWords(task)
	if what == "" {
		what = string(task.Kind)
	}
	title := scheduledMark + what
	if utf8.RuneCountInString(title) <= taskTitleRunes {
		return title
	}
	return string([]rune(title)[:taskTitleRunes-1]) + "…"
}

// taskWords is what the task was created to say or do, on one line.
func taskWords(task Task) string {
	var payload struct {
		Goal string `json:"goal"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(task.Payload, &payload)
	return strings.Join(strings.Fields(payload.Goal+" "+payload.Text), " ")
}
