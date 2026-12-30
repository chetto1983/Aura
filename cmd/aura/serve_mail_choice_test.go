package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/mailfollow"
	"github.com/chetto1983/aura/internal/onboarding"
)

// stubProfile is a person's profile: where they want their reminders.
type stubProfile struct {
	notify string
	err    error
}

func (s stubProfile) Load(context.Context, string) (onboarding.Answers, bool, error) {
	return onboarding.Answers{DefaultNotify: s.notify}, s.err == nil, s.err
}

func choosing(notify string) mailRoute {
	routes := linkedTelegram()
	routes.profiles = stubProfile{notify: notify}
	return routes
}

func unreadableChoice() mailRoute {
	routes := linkedTelegram()
	routes.profiles = stubProfile{err: errors.New("no database")}
	return routes
}

func sweepOnTelegram(status string) *fakeLiveTasks {
	return &fakeLiveTasks{tasks: []cron.Task{{
		ID: "sweep", Kind: cron.KindMailFollow, Status: status, NotifyRoute: "telegram",
		OriginConversationID: telegram.ThreadConversationID(42), TelegramRecipients: []int64{42},
	}}}
}

// Whoever wants their reminders in Aura, or no notification, has the followed mails there, a linked
// Telegram or not. Any other choice leaves them where they were.
func TestFollowedMailsAreToldWhereRemindersAre(t *testing.T) {
	thread := telegram.ThreadConversationID(42)
	for choice, want := range map[string]mailDelivery{
		"stdout":   {Route: "stdout"},
		"":         {Route: "telegram", OriginConversationID: thread},
		"telegram": {Route: "telegram", OriginConversationID: thread},
		"whatsapp": {Route: "telegram", OriginConversationID: thread},
		"none":     {Route: "none"},
	} {
		routes, threads := choosing(choice), &stubThreads{}
		routes.threads = threads
		got, err := routes.DeliveryFor(t.Context(), taskOwner)
		if err != nil || got.Route != want.Route || got.OriginConversationID != want.OriginConversationID || threads.ensured != want.OriginConversationID {
			t.Errorf("%q: %+v, %v, ensured %q; want %+v", choice, got, err, threads.ensured, want)
		}
		routes.accounts = noTelegram().accounts
		alone := "stdout"
		if choice == "none" {
			alone = "none"
		}
		if got, err := routes.DeliveryFor(t.Context(), taskOwner); err != nil || got.Route != alone || got.OriginConversationID != "" {
			t.Errorf("%q without a Telegram: %+v, %v", choice, got, err)
		}
	}
}

// A choice that cannot be read is not one that was never made: the sweep stays where it is, and none
// is created on a guess.
func TestAnUnreadableChoiceMovesNothing(t *testing.T) {
	if _, err := unreadableChoice().DeliveryFor(t.Context(), taskOwner); err == nil {
		t.Error("an unreadable choice answers a delivery")
	}
	inAura := &fakeLiveTasks{tasks: []cron.Task{{ID: "sweep", Kind: cron.KindMailFollow, Status: "paused", NotifyRoute: "stdout"}}}
	log := captureLog(t)
	if err := followSweep(inAura, unreadableChoice()); err != nil {
		t.Fatalf("a mail cannot be followed: %v", err)
	}
	if got := inAura.tasks[0]; inAura.moved != 0 || got.NotifyRoute != "stdout" || got.Status != "active" {
		t.Errorf("the sweep is %+v, moved %d times", got, inAura.moved)
	}
	if !strings.Contains(log.String(), "no database") || !strings.Contains(log.String(), taskOwner) {
		t.Errorf("the log says %q", log)
	}
	none := &fakeLiveTasks{}
	if err := followSweep(none, unreadableChoice()); err == nil || len(none.created) != 0 {
		t.Errorf("created %+v, %v", none.created, err)
	}
}

// The move is of the one sweep there is: nobody who follows no mail gets one, and one a deactivation
// paused stays paused.
func TestTheChoiceMovesTheLiveSweep(t *testing.T) {
	for _, status := range []string{"active", "paused"} {
		tasks := sweepOnTelegram(status)
		tasks.tasks = append(tasks.tasks, cron.Task{ID: "tidy", Kind: cron.KindMemoryTidy, Status: "active", NotifyRoute: "telegram"})
		for range 2 {
			moveMailSweep(t.Context(), tasks, choosing("stdout"), taskOwner)
		}
		got := tasks.tasks[0]
		if tasks.moved != 1 || got.NotifyRoute != "stdout" || got.OriginConversationID != "" || got.TelegramRecipients != nil || got.Status != status {
			t.Errorf("%s: %+v, moved %d times", status, got, tasks.moved)
		}
		if tasks.tasks[1].NotifyRoute != "telegram" {
			t.Errorf("another task moved: %+v", tasks.tasks[1])
		}
		for _, choice := range []string{"none", "stdout", "none"} {
			moveMailSweep(t.Context(), tasks, choosing(choice), taskOwner)
			if got := tasks.tasks[0]; got.NotifyRoute != choice || got.OriginConversationID != "" || got.Status != status {
				t.Errorf("%s, moved to %s: %+v", status, choice, got)
			}
		}
		moveMailSweep(t.Context(), tasks, choosing("telegram"), taskOwner)
		if got := tasks.tasks[0]; got.NotifyRoute != "telegram" || !slices.Equal(got.TelegramRecipients, []int64{42}) {
			t.Errorf("%s, back on Telegram: %+v", status, got)
		}
	}
	none := &fakeLiveTasks{}
	if moveMailSweep(t.Context(), none, choosing("stdout"), taskOwner); len(none.created) != 0 {
		t.Errorf("created %+v", none.created)
	}
	log := captureLog(t)
	refused := sweepOnTelegram("active")
	refused.moveErr = errors.New("no connection")
	moveMailSweep(t.Context(), refused, choosing("stdout"), taskOwner)
	if !strings.Contains(log.String(), "no connection") || !strings.Contains(log.String(), taskOwner) {
		t.Errorf("the log says %q", log)
	}
}

// savedProfile is the profile store a save goes through.
type savedProfile struct {
	agui.ProfileEditor
	err   error
	saved []string
}

func (s *savedProfile) Replace(_ context.Context, _ string, a onboarding.Answers) error {
	if s.err == nil {
		s.saved = append(s.saved, a.DefaultNotify)
	}
	return s.err
}

// The move comes after the save, on the choice just written, and outlives a page that was closed. A
// save that failed moves nothing.
func TestSavingTheProfileMovesTheSweep(t *testing.T) {
	store := &savedProfile{}
	var moves []string
	editor := mailMovingProfiles{ProfileEditor: store, move: func(ctx context.Context, identityID string) {
		if _, bounded := ctx.Deadline(); ctx.Err() != nil || !bounded {
			t.Errorf("the move runs on a context that says %v, bounded %t", ctx.Err(), bounded)
		}
		moves = append(moves, identityID+" "+strings.Join(store.saved, ","))
	}}
	closed, leave := context.WithCancel(t.Context())
	leave()
	if err := editor.Replace(closed, taskOwner, onboarding.Answers{DefaultNotify: "stdout"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{taskOwner + " stdout"}; !slices.Equal(moves, want) {
		t.Errorf("moved %q, want %q", moves, want)
	}
	store.err = errors.New("no database")
	if err := editor.Replace(t.Context(), taskOwner, onboarding.Answers{}); !errors.Is(err, store.err) || len(moves) != 1 {
		t.Errorf("a save that failed: %v, moved %q", err, moves)
	}
}

type tickedFollows struct{ order *[]string }

func (f tickedFollows) Tick(_ context.Context, identityID string) (mailfollow.Outcome, error) {
	*f.order = append(*f.order, "tick "+identityID)
	return mailfollow.Outcome{Notice: "x"}, nil
}

// Each sweep puts the next one where the person wants it now: a choice made before the update, or whose
// move failed, is followed all the same.
func TestASweepMovesTheNextOne(t *testing.T) {
	var order []string
	sweep := routedSweep{MailFollows: tickedFollows{&order}, move: func(_ context.Context, identityID string) {
		order = append(order, "move "+identityID)
	}}
	out, err := sweep.Tick(t.Context(), taskOwner)
	if want := []string{"move " + taskOwner, "tick " + taskOwner}; err != nil || out.Notice != "x" || !slices.Equal(order, want) {
		t.Errorf("%q, %+v, %v; want %q", order, out, err, want)
	}
}
