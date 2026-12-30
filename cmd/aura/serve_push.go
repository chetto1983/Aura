package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailfollow"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/push"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// pushStore is what the cockpit's notification switch writes to and the notices are sent from.
// Without a database, or without the secret that seals it, it is nil: the routes answer 503, the
// switch is not drawn and nothing is sent.
func pushStore(chat *chatEnv) *push.Store {
	if chat.pool == nil || chat.cfg == nil {
		return nil
	}
	store, err := push.New(chat.pool, chat.cfg.AuthulaSecret)
	if err != nil {
		slog.Warn("push notifications unavailable", "err", err)
		return nil
	}
	return store
}

// runNotifierOrNil is the scheduler's way to the devices: a nil store in the interface would not
// read as nil.
func runNotifierOrNil(devices *push.Store) cron.RunNotifier {
	if devices == nil {
		return nil
	}
	return devices
}

// newPushNotices tells people's devices what waits for them and what Aura finished; nil where no
// device can be kept.
func newPushNotices(chat *chatEnv, devices *push.Store) *conversations.Sweeper {
	if devices == nil {
		return nil
	}
	return devices.NewSweeper(waitingPauses{
		pauses: chat.pause, pauseTTL: time.Duration(chat.cfg.AskUser.PauseTTLSec) * time.Second,
		cards: toolapprovals.NewStore(chat.pool), drafts: messagedrafts.NewStore(chat.pool),
	}, scheduledRuns{
		runs: cron.New(chat.pool), jobs: documents.NewPostgresIngestionJobStore(chat.pool),
		conversations: conversationRecorder{store: chat.conv}, telegram: telegram.New(chat.pool),
	}, quietHoursEnd(chat))
}

// waitingPauses reads a pause for the notice about it: whether it can still be answered, by the
// store the resume reads it through, until when, and what it asks. pauseTTL is that store's own, 0
// when its pauses do not expire.
type waitingPauses struct {
	pauses interface {
		GetByToken(ctx context.Context, token string) (askuser.Pending, error)
	}
	pauseTTL time.Duration
	cards    interface {
		Titles(ctx context.Context, ownerID string, pauseTokens []string) (map[string]toolapprovals.Heading, error)
	}
	drafts interface {
		Get(ctx context.Context, ownerID, draftID string) (messagedrafts.Draft, error)
	}
}

func (w waitingPauses) Waiting(ctx context.Context, identityID, token string) (push.Waiting, error) {
	headings, err := w.cards.Titles(ctx, identityID, []string{token})
	if err != nil {
		return push.Waiting{}, fmt.Errorf("read the title of what waits: %w", err)
	}
	// After the title, so that an answer given meanwhile is seen.
	pause, err := w.pauses.GetByToken(identityctx.WithIdentityID(ctx, identityID), token)
	if errors.Is(err, askuser.ErrPauseNotFound) || errors.Is(err, askuser.ErrPauseExpired) {
		return push.Waiting{}, nil
	}
	if err != nil {
		return push.Waiting{}, fmt.Errorf("read what waits: %w", err)
	}
	waiting := push.Waiting{Open: true, ConversationID: pause.ConversationID}
	if w.pauseTTL > 0 {
		waiting.Closes = pause.CreatedAt.Add(w.pauseTTL)
	}
	switch {
	case messagedrafts.IsReviewPause(pause.ResumeContext):
		waiting.Kind = push.WaitingDraft
		return w.untilDraftCloses(ctx, identityID, pause, waiting)
	case approvaltext.IsToolApproval(pause.ResumeContext):
		waiting.Kind, waiting.Title = push.WaitingApproval, headings[token].Title
	}
	return waiting, nil
}

// untilDraftCloses is the review of a draft, which closes before its pause does: at the draft's
// expiry, or at the send time of a scheduled one. A draft no longer pending is not open.
func (w waitingPauses) untilDraftCloses(ctx context.Context, identityID string, pause askuser.Pending, waiting push.Waiting) (push.Waiting, error) {
	id, _ := messagedrafts.PauseDraftID(pause.ResumeContext)
	draft, err := w.drafts.Get(ctx, identityID, id)
	if errors.Is(err, messagedrafts.ErrUnavailable) {
		return push.Waiting{}, nil
	}
	if err != nil {
		return push.Waiting{}, fmt.Errorf("read the draft that waits: %w", err)
	}
	if draft.Status != messagedrafts.StatusPending {
		return push.Waiting{}, nil
	}
	closes := draft.ExpiresAt
	if draft.Scheduled() {
		closes = draft.SendAt
	}
	if waiting.Closes.IsZero() || closes.Before(waiting.Closes) {
		waiting.Closes = closes
	}
	return waiting, nil
}

// scheduledRuns reads a scheduled run, or a background job, for the notice about it: how it ended, and
// the conversation its result was written in.
type scheduledRuns struct {
	runs interface {
		GetIdentityRun(ctx context.Context, identityID, runID string) (cron.IdentityRun, error)
	}
	jobs interface {
		DelegationJobOutcome(ctx context.Context, identityID, jobID string) (conversationID string, worked bool, err error)
	}
	conversations interface {
		ConversationExists(ctx context.Context, conversationID, identityID string) (bool, error)
		// RunRecord is the run's result as the person reads it there, "" when it is gone.
		RunRecord(ctx context.Context, conversationID, identityID, runID string) (string, error)
	}
	telegram telegramLinks
}

// Run tells nothing of a run that is gone, whose conversation or line was deleted, or that answers in a
// Telegram chat: there Telegram has told it, or will after the quiet hours. A run whose end could not
// be written still reads as running: how a task ended is not known then, but a reminder's words are.
func (s scheduledRuns) Run(ctx context.Context, identityID, runID string) (push.RunNotice, error) {
	run, err := s.runs.GetIdentityRun(ctx, identityID, runID)
	if errors.Is(err, cron.ErrTaskNotFound) {
		return push.RunNotice{}, nil
	}
	if err != nil {
		return push.RunNotice{}, fmt.Errorf("read the run: %w", err)
	}
	notice := push.RunNotice{ConversationID: run.OriginConversationID}
	switch {
	// A sweep records only what it has to tell: its record says what the others' end does.
	case run.TaskKind == cron.KindMailFollow:
		notice.Kind = push.RunFollowedMail
	case run.Status == "failed":
		notice.Kind = push.RunFailed
	case run.Status != "completed" && (run.Status != "running" || run.TaskKind != cron.KindReminder):
		return push.RunNotice{}, nil
	case run.TaskKind == cron.KindReminder:
		notice.Kind, notice.Text = push.RunReminder, reminderWords(run.TaskPayload)
	}
	inCockpit, err := s.inCockpit(ctx, identityID, notice.ConversationID)
	if err != nil || !inCockpit {
		return push.RunNotice{}, err
	}
	if notice.Kind != push.RunFollowedMail {
		return notice, nil
	}
	notice.Text, err = s.conversations.RunRecord(ctx, notice.ConversationID, identityID, runID)
	if err != nil {
		return push.RunNotice{}, fmt.Errorf("read the run's record: %w", err)
	}
	if notice.Text == "" {
		return push.RunNotice{}, nil
	}
	notice.Text = mailfollow.Headline(notice.Text)
	return notice, nil
}

// Job tells nothing of a job whose worker is gone or whose chat was deleted, nor of one that answers in
// a Telegram chat: there the answer itself is the notice.
func (s scheduledRuns) Job(ctx context.Context, identityID, jobID string) (push.RunNotice, error) {
	conversationID, worked, err := s.jobs.DelegationJobOutcome(ctx, identityID, jobID)
	if err != nil {
		return push.RunNotice{}, fmt.Errorf("read the job: %w", err)
	}
	inCockpit, err := s.inCockpit(ctx, identityID, conversationID)
	if err != nil || !inCockpit {
		return push.RunNotice{}, err
	}
	notice := push.RunNotice{ConversationID: conversationID, Kind: push.JobFailed}
	if worked {
		notice.Kind = push.JobFinished
	}
	return notice, nil
}

// inCockpit is whether the person reads the conversation in the cockpit, and nowhere else.
func (s scheduledRuns) inCockpit(ctx context.Context, identityID, conversationID string) (bool, error) {
	if conversationID == "" {
		return false, nil
	}
	thread, err := isTelegramThread(ctx, s.telegram, identityID, conversationID)
	if err != nil {
		return false, fmt.Errorf("read the run's Telegram chats: %w", err)
	}
	if thread {
		return false, nil
	}
	exists, err := s.conversations.ConversationExists(ctx, conversationID, identityID)
	if err != nil {
		return false, fmt.Errorf("read the run's conversation: %w", err)
	}
	return exists, nil
}

// reminderWords is what the person asked to be reminded of. The run's summary is not it: it can hold
// the scheduler's own words.
func reminderWords(payload []byte) string {
	var reminder struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(payload, &reminder) != nil {
		return ""
	}
	return reminder.Text
}
