package cron

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
)

// TaskConversations is a person's chats, as the scheduler needs them. Consumer-declared like
// ConversationRecorder: the composition root adapts *conversations.Store, so cron imports no
// conversation package.
type TaskConversations interface {
	// MainConversation is the person's one main chat, made the first time it is asked for.
	MainConversation(ctx context.Context, identityID string) (string, error)
	// KeepChannelThread reports whether the conversation is the person's thread on a channel, and
	// brings one that was cleared back under its own id: it is the only one their next message there
	// reaches.
	KeepChannelThread(ctx context.Context, conversationID, identityID string) (bool, error)
	ConversationExists(ctx context.Context, conversationID, identityID string) (bool, error)
	// CreateTaskConversation opens the chat a quiet job works in, in the archive.
	CreateTaskConversation(ctx context.Context, identityID, title string) (string, error)
}

// TaskOriginSetter records where a task works and where a run of it is told. *Store satisfies it.
type TaskOriginSetter interface {
	SetTaskOrigin(ctx context.Context, taskID, conversationID string) error
	SetRunConversation(ctx context.Context, runID, conversationID string) error
}

// homeTask decides where a run is told, and where it works. told is the task with the conversation its
// result goes in, written on the run for the notice and the activity panel. The task itself keeps the
// chat it was asked for in: a cancel from there needs no card. workplace is the same conversation,
// but for a quiet job.
func (d *Dispatch) homeTask(ctx context.Context, task Task, runID string) (told Task, workplace string) {
	task = d.quietWorkplace(ctx, task)
	told, _ = d.resolveTaskHome(ctx, task)
	workplace = told.OriginConversationID
	if isQuietJob(task.Kind) {
		workplace = task.OriginConversationID
	}
	if told.OriginConversationID != task.OriginConversationID {
		if err := d.deps.TaskOrigins.SetRunConversation(ctx, runID, told.OriginConversationID); err != nil {
			slog.Warn("cron: the run does not say which conversation it is told in", "task", task.ID, "run", runID,
				"conversation", told.OriginConversationID, "err", err)
		}
	}
	return told, workplace
}

// resolveTaskHome gives a task the conversation its result goes in: the person's main chat, whichever
// chat it was asked for in. What was asked for on a channel is told there, and a scheduled message
// where its card is. On an error it is the one the task had.
func (d *Dispatch) resolveTaskHome(ctx context.Context, task Task) (Task, error) {
	convs := d.deps.TaskConversations
	if convs == nil || d.deps.TaskOrigins == nil || !isSomebodys(task) {
		return task, nil
	}
	if task.OriginConversationID != "" {
		if stays, err := d.staysWhereAsked(ctx, task); err != nil || stays {
			return task, err
		}
	}
	id, err := convs.MainConversation(ctx, task.IdentityID)
	if err != nil {
		slog.Warn("cron: no main chat to tell the task's result in", "task", task.ID, "conversation", task.OriginConversationID, "err", err)
		return task, err
	}
	task.OriginConversationID = id
	return task, nil
}

func (d *Dispatch) staysWhereAsked(ctx context.Context, task Task) (bool, error) {
	stays, err := d.deps.TaskConversations.KeepChannelThread(ctx, task.OriginConversationID, task.IdentityID)
	if err == nil && !stays && task.Kind == KindMessage {
		stays, err = d.deps.TaskConversations.ConversationExists(ctx, task.OriginConversationID, task.IdentityID)
	}
	if err != nil {
		slog.Warn("cron: could not check the conversation the task was asked for in; its result goes there",
			"task", task.ID, "conversation", task.OriginConversationID, "err", err)
	}
	return stays, err
}

// isSomebodys is false for the installation's own work. The kind tells it, not the owner alone:
// enrolment hands the sweeps to the first person. A backup asked for in a chat is that person's.
func isSomebodys(task Task) bool {
	return task.IdentityID != "" && task.IdentityID != "local" &&
		(task.OriginConversationID != "" || slices.Contains(IdentityTaskKinds(), string(task.Kind)))
}

// isQuietJob is the kinds that run the model for a person off their boards: they work in an archived
// chat of their own, and a failure never pauses them, because nobody would know.
func isQuietJob(kind TaskKind) bool { return kind == KindMemoryTidy || kind == KindProposals }

// quietWorkplace gives a quiet job the chat it works in, whose id its tool ledger needs. It opens one
// when the job has none left, and keeps it.
func (d *Dispatch) quietWorkplace(ctx context.Context, task Task) Task {
	convs := d.deps.TaskConversations
	if convs == nil || d.deps.TaskOrigins == nil || !isQuietJob(task.Kind) {
		return task
	}
	if task.OriginConversationID != "" {
		exists, err := convs.ConversationExists(ctx, task.OriginConversationID, task.IdentityID)
		if err != nil {
			slog.Warn("cron: could not check the conversation the job works in; it works there anyway",
				"task", task.ID, "conversation", task.OriginConversationID, "err", err)
		}
		if exists || err != nil {
			return task
		}
	}
	id, err := convs.CreateTaskConversation(ctx, task.IdentityID, cmp.Or(taskWords(task), string(task.Kind)))
	if err != nil {
		slog.Warn("cron: the job has no conversation to work in", "task", task.ID, "err", err)
		return task
	}
	if err := d.deps.TaskOrigins.SetTaskOrigin(ctx, task.ID, id); err != nil {
		slog.Warn("cron: the job's conversation was not kept; its next run opens another", "task", task.ID, "conversation", id, "err", err)
	}
	task.OriginConversationID = id
	return task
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
