package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/push"
)

const annasTelegram = 77

// oneRun answers for one of anna's runs, with her conversations and her Telegram account.
type oneRun struct {
	run                        cron.IdentityRun
	runErr, convErr, tgErr     error
	conversationGone, telegram bool
	record                     string
	recordErr                  error
}

func (o oneRun) GetIdentityRun(_ context.Context, identityID, runID string) (cron.IdentityRun, error) {
	if identityID != "anna" || runID != "run" {
		return cron.IdentityRun{}, fmt.Errorf("asked for %s as %q", runID, identityID)
	}
	return o.run, o.runErr
}

func (o oneRun) ConversationExists(_ context.Context, conversationID, identityID string) (bool, error) {
	if identityID != "anna" || conversationID != o.run.OriginConversationID {
		return false, fmt.Errorf("asked for %s as %q", conversationID, identityID)
	}
	return !o.conversationGone, o.convErr
}

func (o oneRun) RunRecord(_ context.Context, conversationID, identityID, runID string) (string, error) {
	if identityID != "anna" || conversationID != o.run.OriginConversationID || runID != "run" {
		return "", fmt.Errorf("asked for the record of %s in %s as %q", runID, conversationID, identityID)
	}
	return o.record, o.recordErr
}

func (o oneRun) LinkedAccounts(_ context.Context, identityID string) ([]telegram.Account, error) {
	if identityID != "anna" {
		return nil, fmt.Errorf("asked as %q", identityID)
	}
	if !o.telegram {
		return nil, o.tgErr
	}
	return []telegram.Account{{TelegramUserID: 1}, {TelegramUserID: annasTelegram}}, o.tgErr
}

func TestScheduledRunsTellsHowARunEnded(t *testing.T) {
	run := func(kind cron.TaskKind, status, payload string) cron.IdentityRun {
		r := cron.IdentityRun{TaskKind: kind, TaskPayload: []byte(payload), OriginConversationID: "c"}
		r.Status, r.Summary, r.LastError = status, "riassunto segreto", "errore segreto"
		return r
	}
	onTelegram := run(cron.KindReminder, "completed", `{"text":"x"}`)
	onTelegram.OriginConversationID = telegram.ThreadConversationID(annasTelegram)
	nowhere := run(cron.KindReminder, "completed", `{"text":"x"}`)
	nowhere.OriginConversationID = ""
	followed := func(status string) cron.IdentityRun {
		return run(cron.KindMailFollow, status, `{"text":"Mail seguite"}`)
	}
	followedOnTelegram := followed("completed")
	followedOnTelegram.OriginConversationID = onTelegram.OriginConversationID
	const line = "Ada ha risposto alla tua mail «s»."
	const asked = "Ada non ha ancora risposto alla tua mail «s» del 21 dicembre."
	const reminder, goal = `{"text":"Chiama Mario\nalle 8"}`, `{"goal":"obiettivo segreto"}`
	for name, c := range map[string]struct {
		read oneRun
		want push.RunNotice
	}{
		"a reminder":                       {oneRun{run: run(cron.KindReminder, "completed", reminder)}, push.RunNotice{ConversationID: "c", Kind: push.RunReminder, Text: "Chiama Mario\nalle 8"}},
		"a reminder with no text":          {oneRun{run: run(cron.KindReminder, "completed", `{}`)}, push.RunNotice{ConversationID: "c", Kind: push.RunReminder}},
		"a reminder that does not read":    {oneRun{run: run(cron.KindReminder, "completed", `{"text":7}`)}, push.RunNotice{ConversationID: "c", Kind: push.RunReminder}},
		"a reminder that failed":           {oneRun{run: run(cron.KindReminder, "failed", reminder)}, push.RunNotice{ConversationID: "c", Kind: push.RunFailed}},
		"a finished task":                  {oneRun{run: run(cron.KindAgentJob, "completed", goal)}, push.RunNotice{ConversationID: "c", Kind: push.RunFinished}},
		"a memory tidy":                    {oneRun{run: run(cron.KindMemoryTidy, "completed", reminder)}, push.RunNotice{ConversationID: "c", Kind: push.RunFinished}},
		"a failed task":                    {oneRun{run: run(cron.KindAgentJob, "failed", goal)}, push.RunNotice{ConversationID: "c", Kind: push.RunFailed}},
		"a followed mail":                  {oneRun{run: followed("completed"), record: line}, push.RunNotice{ConversationID: "c", Kind: push.RunFollowedMail, Text: line}},
		"a deadline, without its question": {oneRun{run: followed("completed"), record: asked + "\nVuoi che prepari un sollecito?"}, push.RunNotice{ConversationID: "c", Kind: push.RunFollowedMail, Text: asked}},
		"a followed mail, end not kept":    {oneRun{run: followed("running"), record: line}, push.RunNotice{ConversationID: "c", Kind: push.RunFollowedMail, Text: line}},
		"a followed mail, its line gone":   {oneRun{run: followed("completed")}, push.RunNotice{}},
		"a sweep that failed":              {oneRun{run: followed("failed")}, push.RunNotice{}},
		"a followed mail on Telegram":      {oneRun{run: followedOnTelegram, telegram: true, record: line}, push.RunNotice{}},
		"in the cockpit, with a Telegram":  {oneRun{run: run(cron.KindAgentJob, "completed", goal), telegram: true}, push.RunNotice{ConversationID: "c", Kind: push.RunFinished}},
		"in a Telegram chat":               {oneRun{run: onTelegram, telegram: true}, push.RunNotice{}},
		"in a chat of an unlinked account": {oneRun{run: onTelegram}, push.RunNotice{ConversationID: onTelegram.OriginConversationID, Kind: push.RunReminder, Text: "x"}},
		"in no conversation":               {oneRun{run: nowhere}, push.RunNotice{}},
		"its conversation deleted":         {oneRun{run: run(cron.KindReminder, "completed", reminder), conversationGone: true}, push.RunNotice{}},
		"gone, or another person's":        {oneRun{runErr: fmt.Errorf("get: %w", cron.ErrTaskNotFound)}, push.RunNotice{}},
		"a reminder, its end not kept":     {oneRun{run: run(cron.KindReminder, "running", reminder)}, push.RunNotice{ConversationID: "c", Kind: push.RunReminder, Text: "Chiama Mario\nalle 8"}},
		"a task, its end not kept":         {oneRun{run: run(cron.KindAgentJob, "running", goal)}, push.RunNotice{}},
		"killed in the middle":             {oneRun{run: run(cron.KindReminder, "unknown_recovery", reminder)}, push.RunNotice{}},
	} {
		if got, err := (scheduledRuns{runs: c.read, conversations: c.read, telegram: c.read}).Run(t.Context(), "anna", "run"); err != nil || got != c.want {
			t.Errorf("%s = %+v, %v; want %+v", name, got, err, c.want)
		}
	}
	whole := run(cron.KindReminder, "completed", reminder)
	for name, read := range map[string]oneRun{
		"the run":          {run: whole, runErr: errors.New("down")},
		"the conversation": {run: whole, convErr: errors.New("down")},
		"the accounts":     {run: whole, tgErr: errors.New("down")},
		"the record":       {run: followed("completed"), record: line, recordErr: errors.New("down")},
	} {
		if got, err := (scheduledRuns{runs: read, conversations: read, telegram: read}).Run(t.Context(), "anna", "run"); err == nil || got != (push.RunNotice{}) {
			t.Errorf("%s unread = %+v, %v; want an error and nothing to tell", name, got, err)
		}
	}
}

func (o oneRun) DelegationJobOutcome(ctx context.Context, identityID, jobID string) (string, bool, error) {
	run, err := o.GetIdentityRun(ctx, identityID, jobID)
	return run.OriginConversationID, run.Status == "succeeded", err
}

func TestScheduledRunsTellsHowAJobEnded(t *testing.T) {
	job := func(status, conversationID string) cron.IdentityRun {
		return cron.IdentityRun{Status: status, OriginConversationID: conversationID}
	}
	thread := telegram.ThreadConversationID(annasTelegram)
	for name, c := range map[string]struct {
		read oneRun
		want push.RunNotice
	}{
		"a finished job":           {oneRun{run: job("succeeded", "c")}, push.RunNotice{ConversationID: "c", Kind: push.JobFinished}},
		"one that did not work":    {oneRun{run: job("dead_letter", "c"), telegram: true}, push.RunNotice{ConversationID: "c", Kind: push.JobFailed}},
		"in a Telegram chat":       {oneRun{run: job("succeeded", thread), telegram: true}, push.RunNotice{}},
		"its conversation deleted": {oneRun{run: job("succeeded", "c"), conversationGone: true}, push.RunNotice{}},
		"gone, or another's":       {oneRun{}, push.RunNotice{}},
	} {
		if got, err := (scheduledRuns{jobs: c.read, conversations: c.read, telegram: c.read}).Job(t.Context(), "anna", "run"); err != nil || got != c.want {
			t.Errorf("%s = %+v, %v; want %+v", name, got, err, c.want)
		}
	}
	for name, read := range map[string]oneRun{
		"the job":          {run: job("succeeded", "c"), runErr: errors.New("down")},
		"the conversation": {run: job("succeeded", "c"), convErr: errors.New("down")},
		"the accounts":     {run: job("succeeded", "c"), tgErr: errors.New("down")},
	} {
		if got, err := (scheduledRuns{jobs: read, conversations: read, telegram: read}).Job(t.Context(), "anna", "run"); err == nil || got != (push.RunNotice{}) {
			t.Errorf("%s unread = %+v, %v; want an error and nothing to tell", name, got, err)
		}
	}
}

// The scheduler reads a missing store as nobody to tell, not as a store it can call.
func TestRunNotifierIsNilWithoutAStore(t *testing.T) {
	if notifier := runNotifierOrNil(nil); notifier != nil {
		t.Errorf("runNotifierOrNil(nil) = %v", notifier)
	}
	store := &push.Store{}
	if notifier := runNotifierOrNil(store); notifier != store {
		t.Errorf("runNotifierOrNil = %v, want the store", notifier)
	}
}
