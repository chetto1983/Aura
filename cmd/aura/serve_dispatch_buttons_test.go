package main

import (
	"context"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/channels"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
)

// offerProbe offers the buttons a mail alert offers.
type offerProbe struct{ buttons []handlers.Button }

func (offerProbe) Meta() handlers.HandlerMeta {
	return handlers.HandlerMeta{Kind: handlers.KindMailAlert}
}

func (p offerProbe) Run(_ context.Context, job handlers.Job) (string, error) {
	if job.Offer != nil {
		job.Offer(p.buttons)
	}
	return "", nil
}

// The buttons a handler offers reach the dispatcher across the package seam, and a job with no
// Offer, outside the dispatcher, runs without one.
func TestTheAdapterCarriesTheOfferedButtons(t *testing.T) {
	t.Parallel()
	probe := offerProbe{buttons: []handlers.Button{{Text: "Sì, è utile", Data: "ma|7|y"}, {Text: "Non utile", Data: "ma|7|n"}}}
	var got []cron.NoticeButton
	job := cron.Job{RunID: "run-1", Offer: func(b []cron.NoticeButton) { got = b }}
	if _, err := (handlerAdapter{inner: probe}).Run(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	want := []cron.NoticeButton{{Text: "Sì, è utile", Data: "ma|7|y"}, {Text: "Non utile", Data: "ma|7|n"}}
	if !slices.Equal(got, want) {
		t.Fatalf("offered %+v, want %+v", got, want)
	}
	if _, err := (handlerAdapter{inner: probe}).Run(context.Background(), cron.Job{RunID: "run-2"}); err != nil {
		t.Fatal(err)
	}
}

// buttonsChannel is a started channel that shows buttons.
type buttonsChannel struct {
	fakeChannel
	account int64
	got     []channels.Button
}

func (c *buttonsChannel) DeliverButtons(_ context.Context, _ string, account int64, _ string, buttons []channels.Button) (bool, error) {
	c.account, c.got = account, buttons
	return true, nil
}

// The dispatcher's buttons reach the channel that shows them through the registry; with no
// registry there is no button push, so the notice goes as text.
func TestTheDispatcherButtonsReachTheChannel(t *testing.T) {
	t.Parallel()
	reg := channels.NewRegistry()
	ch := &buttonsChannel{name: "telegram"}
	reg.Register(ch)
	if err := reg.StartAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reg.StopAll(context.Background()) })
	deliverer := buttonDelivererOf(reg)
	ok, err := deliverer.DeliverButtons(context.Background(), "id-1", 42, "notice", []cron.NoticeButton{{Text: "Utile", Data: "ma|7|y"}})
	if !ok || err != nil || ch.account != 42 || !slices.Equal(ch.got, []channels.Button{{Text: "Utile", Data: "ma|7|y"}}) {
		t.Fatalf("(%v, %v) account %d buttons %+v", ok, err, ch.account, ch.got)
	}
	if buttonDelivererOf(nil) != nil {
		t.Fatal("no registry must be no button deliverer")
	}
}

// Without a database a press has no ledger to write to, and Telegram answers that the alert is gone.
func TestNoDatabaseKeepsNoAnswers(t *testing.T) {
	t.Parallel()
	if mailAlertAnswers(&chatEnv{}) != nil {
		t.Fatal("answers kept without a database")
	}
}
