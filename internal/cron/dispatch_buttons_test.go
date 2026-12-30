package cron

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
)

// offeringHandler tells a notice and offers its answer buttons, as the followed mails do.
type offeringHandler struct {
	fakeHandler
	notice  string
	buttons []NoticeButton
	asked   bool
}

func (h *offeringHandler) Run(ctx context.Context, job Job) (string, error) {
	if job.Offer != nil {
		h.asked = true
		job.Offer(h.buttons)
	}
	if job.Tell != nil {
		job.Tell(h.notice, "framed "+h.notice)
	}
	return h.fakeHandler.Run(ctx, job)
}

// buttonChannel is a Telegram channel that also shows buttons; results scripts DeliverButtons per
// account, as accountChannel scripts the text pushes.
type buttonChannel struct {
	accountChannel
	buttonResults map[int64]error
	offered       [][]NoticeButton
}

func (c *buttonChannel) DeliverButtons(_ context.Context, _ string, account int64, _ string, buttons []NoticeButton) (bool, error) {
	c.calls = append(c.calls, fmt.Sprintf("buttons %d", account))
	c.offered = append(c.offered, buttons)
	switch err := c.buttonResults[account]; {
	case errors.Is(err, errUnowned):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}

var noticeButtons = []NoticeButton{{Text: "Prepara il sollecito", Data: "mf|41|s"}, {Text: "Non serve più", Data: "mf|41|n"}}

func dispatchOffer(t *testing.T, h Handler, deps DispatchDeps, task Task) *fakeNotificationStore {
	t.Helper()
	store := &fakeNotificationStore{}
	deps.Store = store
	if deps.Notifier == nil {
		deps.Notifier = &captureNotifier{}
	}
	d, c := newDispatchFor(t, h, task.Kind, deps)
	if err := d.Dispatch(context.Background(), task, c); err != nil && !errors.Is(err, errOfferingFailed) {
		t.Fatalf("Dispatch: %v", err)
	}
	return store
}

var errOfferingFailed = errors.New("the tick failed")

func sweepTask(route NotifyRoute, recipients ...int64) Task {
	return Task{
		ID: "t-sweep", Kind: KindMailFollow, NotifyRoute: string(route), IdentityID: "id-A",
		OriginConversationID: "conv-A", TelegramRecipients: recipients,
	}
}

func offering() *offeringHandler {
	return &offeringHandler{meta: HandlerMeta{Kind: KindMailFollow}, summary: "open=1", notice: "«Perché»: ha scritto Bob.", buttons: noticeButtons}
}

// A notice deferred by quiet hours keeps its buttons on its pending row, and the sweep delivers the
// text with them to the account the row names, or to the one seen last.
func TestOfferedButtonsSurviveQuietHours(t *testing.T) {
	t.Parallel()
	channel := &buttonChannel{}
	quiet := DispatchDeps{ChannelDeliverer: channel, ButtonDeliverer: channel, QuietHoursEnd: alwaysQuiet}
	store := dispatchOffer(t, offering(), quiet, sweepTask(RouteTelegram, 7))
	if len(store.inserted) != 1 || store.inserted[0].Status != "pending" || !slices.Equal(store.inserted[0].Buttons, noticeButtons) {
		t.Fatalf("deferred rows %+v, want one pending row with the buttons", store.inserted)
	}
	if len(channel.calls) != 0 {
		t.Fatalf("pushed during quiet hours: %v", channel.calls)
	}

	row := PendingNotification{ID: "n-1", NotifyRoute: string(RouteTelegram), Body: store.inserted[0].Body,
		IdentityID: "id-A", TelegramUserID: 7, Buttons: store.inserted[0].Buttons}
	lastSeen := row
	lastSeen.ID, lastSeen.TelegramUserID = "n-2", 0
	sweep := &fakeNotificationStore{sweepRows: []PendingNotification{row, lastSeen}}
	d := NewDispatch(nil, DispatchDeps{Store: sweep, NotificationStore: sweep, Notifier: &captureNotifier{}, ChannelDeliverer: channel, ButtonDeliverer: channel})
	if err := d.sweepNotifications(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if want := []string{"buttons 7", "buttons 0"}; !slices.Equal(channel.calls, want) || !slices.Equal(channel.offered[1], noticeButtons) {
		t.Fatalf("sweep pushes %v with %v, want %v with the buttons", channel.calls, channel.offered, want)
	}
	if !slices.Equal(sweep.delivered, []string{"n-1", "n-2"}) {
		t.Fatalf("delivered %v", sweep.delivered)
	}
}

// The cockpit route has no buttons to show, nor has a person who wants no notification: the conversation
// record is the text, and nothing is offered there or anywhere else. A Telegram route with no channel that shows buttons, or one that
// says the account is not its own, gets the text alone.
func TestChannelWithoutButtonsGetsText(t *testing.T) {
	t.Parallel()
	for _, route := range []NotifyRoute{RouteStdout, RouteNone} {
		t.Run("cockpit, "+string(route), func(t *testing.T) {
			channel, handler := &buttonChannel{}, offering()
			recorder := &fakeConversationRecorder{}
			dispatchOffer(t, handler, DispatchDeps{ChannelDeliverer: channel, ButtonDeliverer: channel, ConversationRecorder: recorder}, sweepTask(route))
			if len(channel.calls) != 0 || len(recorder.appended) != 1 || recorder.appended[0].text != scheduledRecordText(sweepTask(route), "framed "+offering().notice) {
				t.Errorf("pushes %v, records %+v", channel.calls, recorder.appended)
			}
			if handler.asked {
				t.Error("the sweep offered buttons nobody is shown, and would leave out the words to answer with")
			}
		})
	}
	for name, c := range map[string]struct {
		channel *buttonChannel
		shows   bool
		want    []string
	}{
		"no button channel":  {&buttonChannel{}, false, []string{"text 7"}},
		"not the account's":  {&buttonChannel{buttonResults: map[int64]error{7: errUnowned}}, true, []string{"buttons 7", "text 7"}},
		"buttons where able": {&buttonChannel{}, true, []string{"buttons 7"}},
	} {
		t.Run(name, func(t *testing.T) {
			deps := DispatchDeps{ChannelDeliverer: c.channel}
			if c.shows {
				deps.ButtonDeliverer = c.channel
			}
			store := dispatchOffer(t, offering(), deps, sweepTask(RouteTelegram, 7))
			if !slices.Equal(c.channel.calls, c.want) || len(store.inserted) != 0 {
				t.Fatalf("pushes %v, queued %+v; want %v", c.channel.calls, store.inserted, c.want)
			}
		})
	}
}

// A push with buttons that fails is queued with them for that account only, so the retry shows
// them too; a permanent failure queues nothing.
func TestAFailedPushKeepsItsButtons(t *testing.T) {
	t.Parallel()
	channel := &buttonChannel{buttonResults: map[int64]error{2: errors.New("telegram: network down"), 3: permanentErr{"bot blocked"}}}
	store := dispatchOffer(t, offering(), DispatchDeps{ChannelDeliverer: channel, ButtonDeliverer: channel}, sweepTask(RouteTelegram, 1, 2, 3))
	if want := []string{"buttons 1", "buttons 2", "buttons 3"}; !slices.Equal(channel.calls, want) {
		t.Fatalf("pushes %v, want %v", channel.calls, want)
	}
	if len(store.inserted) != 1 || store.inserted[0].TelegramUserID != 2 || store.inserted[0].Status != "failed" ||
		!slices.Equal(store.inserted[0].Buttons, noticeButtons) {
		t.Fatalf("queued %+v, want one failed row for account 2 with the buttons", store.inserted)
	}
}

// A run that fails reports its failure, which no button answers.
func TestAFailedRunOffersNoButtons(t *testing.T) {
	t.Parallel()
	h := offering()
	h.err = errOfferingFailed
	channel := &buttonChannel{}
	dispatchOffer(t, h, DispatchDeps{ChannelDeliverer: channel, ButtonDeliverer: channel}, sweepTask(RouteTelegram, 7))
	if want := []string{"text 7"}; !slices.Equal(channel.calls, want) {
		t.Fatalf("pushes %v, want the failure as text: %v", channel.calls, want)
	}
}

type offerProbe struct {
	offeringHandler
	offered bool
}

func (h *offerProbe) Run(_ context.Context, job Job) (string, error) {
	h.offered = job.Offer != nil
	return "", nil
}

// A handler words its notice by whether buttons go with it, and stdout shows none.
func TestStdoutOffersNoButtons(t *testing.T) {
	for route, want := range map[NotifyRoute]bool{RouteStdout: false, RouteTelegram: true} {
		h := &offerProbe{meta: offering().meta}
		channel := &buttonChannel{}
		dispatchOffer(t, h, DispatchDeps{ChannelDeliverer: channel, ButtonDeliverer: channel}, sweepTask(route, 7))
		if h.offered != want {
			t.Errorf("%s: offered %v", route, h.offered)
		}
	}
}
