package cron

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// queuedRuns is the queue of the person's devices: what was queued, and how many records the
// conversation held at that moment.
type queuedRuns struct {
	recorder *fakeConversationRecorder
	runs     []string
	records  []int
	deadline bool
	err      error
}

func (q *queuedRuns) QueueRun(ctx context.Context, identityID, runID string) error {
	q.runs = append(q.runs, identityID+" "+runID)
	q.records = append(q.records, len(q.recorder.appended))
	_, q.deadline = ctx.Deadline()
	return q.err
}

type silentFailure struct{ error }

func (silentFailure) SuppressSchedulerNotification() bool { return true }

// A result the person can read in the conversation is told to their devices, once, after it was
// written there. Everything else is told nowhere.
func TestAFinishedRunIsQueuedForTheDevices(t *testing.T) {
	t.Parallel()
	told := []string{"id-1 run-1"}
	boom := errors.New("boom")
	for name, c := range map[string]struct {
		kind      TaskKind
		route     NotifyRoute
		origin    string
		handler   Handler
		recordErr error
		retried   bool
		want      []string
	}{
		"a reminder":                    {kind: KindReminder, want: told},
		"an agent_job":                  {kind: KindAgentJob, want: told},
		"a memory tidy":                 {kind: KindMemoryTidy, handler: &tellingHandler{record: "Ho unito due voci."}, want: told},
		"a failed agent_job":            {kind: KindAgentJob, handler: &fakeHandler{err: boom}, want: told},
		"a failure at its last try":     {kind: KindAgentJob, handler: &fakeHandler{err: retryableErr{msg: "502"}}, want: told},
		"a failure that will be tried":  {kind: KindAgentJob, handler: &fakeHandler{err: retryableErr{msg: "502"}}, retried: true},
		"a silent failure":              {kind: KindMemoryTidy, handler: &fakeHandler{err: silentFailure{boom}}},
		"a tidy with nothing to say":    {kind: KindMemoryTidy, handler: &tellingHandler{}},
		"an empty summary":              {kind: KindAgentJob, handler: &fakeHandler{}},
		"a record that was not written": {kind: KindReminder, recordErr: boom},
		"no conversation to read it in": {kind: KindReminder, origin: "none"},
		"on Telegram":                   {kind: KindReminder, route: RouteTelegram},
		"on WhatsApp":                   {kind: KindAgentJob, route: RouteWhatsApp},
		"told to nobody":                {kind: KindAgentJob, route: RouteNone},
		"a reviewed message":            {kind: KindMessage},
		"the mail alerts":               {kind: KindMailAlert},
		"the followed mails":            {kind: KindMailFollow},
		"a system task":                 {kind: KindBackupPostgres},
		"a system task that failed":     {kind: KindIdentityPurge, handler: &fakeHandler{err: boom}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			recorder := &fakeConversationRecorder{err: c.recordErr}
			queue := &queuedRuns{recorder: recorder}
			if c.handler == nil {
				c.handler = &fakeHandler{summary: "done"}
			}
			task := Task{ID: "task-1", Kind: c.kind, NotifyRoute: string(RouteStdout), IdentityID: "id-1", OriginConversationID: "conv-1"}
			if c.route != "" {
				task.NotifyRoute = string(c.route)
			}
			if c.origin == "none" {
				task.OriginConversationID = ""
			}
			d, claim := newDispatchFor(t, c.handler, c.kind, DispatchDeps{
				Store: &fakeCompleter{}, Notifier: &captureNotifier{}, ConversationRecorder: recorder, RunNotices: queue,
				RetryScheduler: &fakeRetryScheduler{ok: c.retried},
			})
			_ = d.Dispatch(t.Context(), task, claim)
			if !slices.Equal(queue.runs, c.want) {
				t.Fatalf("queued %q, want %q", queue.runs, c.want)
			}
			if len(c.want) > 0 && (queue.records[0] != 1 || !queue.deadline) {
				t.Errorf("queued over %d records, bounded %t; want it after its record and bounded", queue.records[0], queue.deadline)
			}
		})
	}
}

// The turn that runs in the conversation has the report before the queue is asked, however long the
// queue takes.
func TestARunIsQueuedAfterItsSteer(t *testing.T) {
	t.Parallel()
	steer := &fakeReportSteerer{}
	queue := &queueAfterSteer{steer: steer}
	d, claim := newDispatchFor(t, &fakeHandler{summary: "done"}, KindAgentJob, DispatchDeps{
		Store: &fakeCompleter{}, ConversationRecorder: &fakeConversationRecorder{}, Steer: steer, RunNotices: queue,
	})
	task := Task{ID: "task-1", Kind: KindAgentJob, NotifyRoute: string(RouteStdout), IdentityID: "id-1", OriginConversationID: "conv-1"}
	if err := d.Dispatch(t.Context(), task, claim); err != nil {
		t.Fatal(err)
	}
	if queue.steered != 1 {
		t.Errorf("queued after %d steers, want one", queue.steered)
	}
}

type queueAfterSteer struct {
	steer   *fakeReportSteerer
	steered int
}

func (q *queueAfterSteer) QueueRun(context.Context, string, string) error {
	q.steered = len(q.steer.steered)
	return nil
}

// A queue that fails is a line in the log: the run is what it was, and its record stays.
func TestAQueueThatFailsIsNotTheRunsFailure(t *testing.T) {
	log := captureSlog(t)
	recorder, completer := &fakeConversationRecorder{}, &fakeCompleter{}
	d, claim := newDispatchFor(t, &fakeHandler{summary: "Titolo segreto"}, KindReminder, DispatchDeps{
		Store: completer, ConversationRecorder: recorder, RunNotices: &queuedRuns{recorder: recorder, err: errors.New("no database")},
	})
	task := Task{ID: "task-1", Kind: KindReminder, NotifyRoute: string(RouteStdout), IdentityID: "id-1", OriginConversationID: "conv-1"}
	if err := d.Dispatch(t.Context(), task, claim); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(completer.calls) != 1 || completer.calls[0].Status != "completed" || len(recorder.appended) != 1 {
		t.Errorf("completed %+v with %d records", completer.calls, len(recorder.appended))
	}
	if !strings.Contains(log.String(), "no database") || !strings.Contains(log.String(), "run-1") || strings.Contains(log.String(), "segreto") {
		t.Errorf("the log says %q, want the run and the cause without its words", log)
	}
}

// Aura stopping does not take the notice of a run that just ended.
func TestARunIsQueuedWhileAuraStops(t *testing.T) {
	t.Parallel()
	recorder := &fakeConversationRecorder{}
	queue := &liveQueue{}
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	stop()
	d, claim := newDispatchFor(t, &fakeHandler{summary: "done"}, KindReminder, DispatchDeps{
		Store: &fakeCompleter{}, ConversationRecorder: recorder, RunNotices: queue,
	})
	task := Task{ID: "task-1", Kind: KindReminder, NotifyRoute: string(RouteStdout), IdentityID: "id-1", OriginConversationID: "conv-1"}
	if err := d.Dispatch(ctx, task, claim); err != nil {
		t.Fatal(err)
	}
	if queue.err != nil || !queue.asked {
		t.Errorf("queued %t on a context that says %v", queue.asked, queue.err)
	}
}

type liveQueue struct {
	asked bool
	err   error
}

func (q *liveQueue) QueueRun(ctx context.Context, _, _ string) error {
	q.asked, q.err = true, ctx.Err()
	return nil
}
