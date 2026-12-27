package cron

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// fakeUpgradeNotices keeps whether a notice is owed in memory, the way the store keeps it in the
// data: a notice is recorded only when its send returned nil.
type fakeUpgradeNotices struct {
	tasks    []Task
	listErr  error
	recorded map[string]int
}

func (f *fakeUpgradeNotices) ConsentPausedAgentJobs(context.Context) ([]Task, error) {
	return f.tasks, f.listErr
}

func (f *fakeUpgradeNotices) NotifyUpgradeOnce(ctx context.Context, task Task, send func(context.Context) error) (bool, error) {
	if f.recorded[task.ID] > 0 {
		return false, nil
	}
	if err := send(ctx); err != nil {
		return false, err
	}
	f.recorded[task.ID]++
	return true, nil
}

const upgradeOwner = "0190b0de-0000-7000-8000-000000000001"

func upgradedTask(id, route, goal string) Task {
	payload, _ := json.Marshal(map[string]string{"goal": goal})
	return Task{ID: id, Kind: KindAgentJob, NotifyRoute: route, IdentityID: upgradeOwner,
		Payload: payload, Status: "paused", PausedReason: PausedByConsent}
}

func TestTheUpgradeNoticeNamesTheGoalAndTheWayBack(t *testing.T) {
	t.Parallel()
	const way = "» è fermo dall'aggiornamento di Aura: ora un task programmato fa solo le azioni che approvi sulla sua card. " +
		"Per riattivarlo chiedi ad Aura in chat di programmarlo di nuovo, poi annulla questo."
	long := strings.Repeat("à", upgradeNoticeGoalRunes+40)
	cases := []struct{ name, goal, want string }{
		{"one line", "Riassumi le mail di oggi", "Riassumi le mail di oggi"},
		{"breaks and controls", "Riassumi\n  le mail" + string(rune(0x202e)) + " di\toggi" + string(rune(0x200b)), "Riassumi le mail di oggi"},
		{"cut", long, strings.Repeat("à", upgradeNoticeGoalRunes) + "…"},
		{"no goal", "", "task-42-"},
	}
	for _, c := range cases {
		got := upgradeNoticeText(upgradedTask("task-42-long-id", "telegram", c.goal))
		if want := "Il task «" + c.want + way; got != want {
			t.Errorf("%s: notice\n%q\nwant\n%q", c.name, got, want)
		}
	}
}

// Route none records the notice with nothing sent; a failed delivery records nothing, queues
// nothing and is sent by the retry; one task's failure does not stop the others, and the
// pass returns.
func TestTheUpgradeNoticeNeverBlocksTheBoot(t *testing.T) {
	t.Parallel()
	silent := upgradedTask("silent", string(RouteNone), "silenzioso")
	phone := upgradedTask("phone", string(RouteTelegram), "sul telefono")
	stdout := upgradedTask("stdout", string(RouteStdout), "in console")
	store := &fakeUpgradeNotices{tasks: []Task{silent, phone, stdout}, recorded: map[string]int{}}
	channel := &fakeChannelDeliverer{err: errors.New("telegram is down")}
	notifier := &captureNotifier{}
	queue := &fakeNotificationStore{}
	d := NewDispatch(nil, DispatchDeps{Store: queue, NotificationStore: queue, Notifier: notifier,
		ChannelDeliverer: channel, UpgradeNotices: store})

	notified, err := d.NotifyConsentUpgrade(context.Background())
	if notified != 2 || err == nil || !strings.Contains(err.Error(), "telegram is down") {
		t.Fatalf("first start = %d, %v; want 2 recorded and the Telegram failure", notified, err)
	}
	if store.recorded["silent"] != 1 || store.recorded["stdout"] != 1 || store.recorded["phone"] != 0 {
		t.Fatalf("recorded %v; want silent and stdout, not phone", store.recorded)
	}
	if len(queue.inserted) != 0 {
		t.Fatalf("a notice queued %d pending notifications; it has no run to own one", len(queue.inserted))
	}
	if len(notifier.texts) != 1 || notifier.routes[0] != RouteStdout || notifier.identities[0] != upgradeOwner ||
		!strings.Contains(notifier.texts[0], "«in console»") {
		t.Fatalf("notifier got %v on %v as %v; want the stdout notice as its owner", notifier.texts, notifier.routes, notifier.identities)
	}

	channel.err, channel.delivered = nil, true
	notified, err = d.NotifyConsentUpgrade(context.Background())
	if notified != 1 || err != nil || store.recorded["phone"] != 1 {
		t.Fatalf("next start = %d, %v (recorded %v); want the Telegram notice sent once", notified, err, store.recorded)
	}
	if last := channel.calls[len(channel.calls)-1]; last.identityID != upgradeOwner || !strings.Contains(last.text, "«sul telefono»") {
		t.Fatalf("Telegram push = %+v", last)
	}
	if notified, err = d.NotifyConsentUpgrade(context.Background()); notified != 0 || err != nil {
		t.Fatalf("third start = %d, %v; want nothing owed", notified, err)
	}

	broken := NewDispatch(nil, DispatchDeps{Store: queue, UpgradeNotices: &fakeUpgradeNotices{listErr: errors.New("db down")}})
	if notified, err := broken.NotifyConsentUpgrade(context.Background()); notified != 0 || err == nil {
		t.Fatalf("unreadable tasks = %d, %v; want an error", notified, err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if notified, err := d.NotifyConsentUpgrade(cancelled); notified != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("a stopped start = %d, %v; want it to return", notified, err)
	}
}

// The notice also lands where the task answers, as Aura's own text: the chat it was asked for in, or
// the main one with that chat gone, and then the task moves with it.
func TestTheUpgradeNoticeIsRecordedWhereTheTaskAnswers(t *testing.T) {
	t.Parallel()
	for origin, want := range map[string]string{"living": "living", "deleted": "main"} {
		task := upgradedTask("task-1", string(RouteStdout), "report settimanale")
		task.OriginConversationID = origin
		recorder, origins := &fakeConversationRecorder{}, &fakeTaskOrigins{}
		d := NewDispatch(nil, DispatchDeps{Store: &fakeCompleter{}, Notifier: &captureNotifier{}, ConversationRecorder: recorder,
			TaskConversations: &fakeTaskConversations{listed: map[string]bool{"living": true}}, TaskOrigins: origins,
			UpgradeNotices: &fakeUpgradeNotices{tasks: []Task{task}, recorded: map[string]int{}}})
		if notified, err := d.NotifyConsentUpgrade(context.Background()); notified != 1 || err != nil {
			t.Fatalf("notify = %d, %v", notified, err)
		}
		if len(recorder.appended) != 1 || recorder.appended[0].conversationID != want || recorder.appended[0].deliveryKey != "upgrade:task-1" ||
			recorder.appended[0].text != "[Scheduled task agent_job task-1]\n\n"+upgradeNoticeText(task) {
			t.Fatalf("with its chat %s, recorded %+v", origin, recorder.appended)
		}
		if moved := origins.set["task-1"]; (moved == "main") != (want == "main") {
			t.Errorf("with its chat %s, the task moved to %q", origin, moved)
		}
	}
}

// A notice no push reached is still copied into its conversation, once however many times the
// start tries again: a miss a retry may fix says Aura tries again, a permanent one carries the
// note a run's record carries. Nothing is queued.
func TestAFailedUpgradeNoticeIsCopiedOnceWithItsNote(t *testing.T) {
	t.Parallel()
	down := upgradedTask("down", string(RouteTelegram), "report settimanale")
	down.OriginConversationID, down.TelegramRecipients = "conv-2", []int64{7}
	gone := upgradedTask("gone", string(RouteTelegram), "report mensile")
	gone.OriginConversationID, gone.TelegramRecipients = "conv-3", []int64{8}
	channel := &accountChannel{results: map[int64]error{7: errors.New("telegram is down"), 8: permanentErr{"bot blocked"}}}
	recorder := &fakeConversationRecorder{}
	queue := &fakeNotificationStore{}
	store := &fakeUpgradeNotices{tasks: []Task{down, gone}, recorded: map[string]int{}}
	d := NewDispatch(nil, DispatchDeps{Store: queue, NotificationStore: queue, ChannelDeliverer: channel,
		ConversationRecorder: recorder, UpgradeNotices: store})

	if notified, err := d.NotifyConsentUpgrade(context.Background()); notified != 1 || err == nil {
		t.Fatalf("first attempt = %d, %v; want the blocked account's notice recorded, the other owed", notified, err)
	}
	if notified, err := d.NotifyConsentUpgrade(context.Background()); notified != 0 || err == nil {
		t.Fatalf("Telegram still down = %d, %v; want the notice owed", notified, err)
	}
	delete(channel.results, 7)
	if notified, err := d.NotifyConsentUpgrade(context.Background()); notified != 1 || err != nil {
		t.Fatalf("Telegram back = %d, %v; want the notice recorded", notified, err)
	}
	if store.recorded["down"] != 1 || store.recorded["gone"] != 1 {
		t.Fatalf("recorded %v; want each notice once", store.recorded)
	}
	want := []string{
		"[Scheduled task agent_job down]\n\n" + upgradeNoticeText(down) + "\n\nNot delivered via telegram yet, Aura will try again: telegram is down",
		"[Scheduled task agent_job gone]\n\n" + upgradeNoticeText(gone) + "\n\nNot delivered via telegram: bot blocked",
	}
	if len(recorder.appended) != 2 || recorder.appended[0].text != want[0] || recorder.appended[1].text != want[1] {
		t.Fatalf("copies %+v; want one per task, each saying how its push failed", recorder.appended)
	}
	if want := []string{"text 7", "text 8", "text 7", "text 7"}; !slices.Equal(channel.calls, want) || len(queue.inserted) != 0 {
		t.Fatalf("pushes %v, queued %d; want %v and no queued row", channel.calls, len(queue.inserted), want)
	}
}
