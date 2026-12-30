package cron

// dispatch.go is the TaskKind → Handler routing seam the 10-03 tick loop drives (the
// Dispatcher interface). There is NO big dispatch switch (Slice 0.9): each TaskKind
// is one Handler exposing a HandlerMeta, looked up in a kind→handler map. The
// dispatcher owns the run lifecycle the handlers stay free of: it runs the handler,
// writes the audit summary via CompleteRun (idempotent on completed_with_hash, SC#2),
// notifies the per-task route (D-19) — on success AND on failure (D-21) — and rides
// RISKY/DESTRUCTIVE through the Notifier as an immediate alert (D-27).
//
// Handler is a cron-LOCAL interface (consumer-declared, the 10-04 taskStore pattern):
// the real per-kind impls live in internal/cron/handlers (which imports
// internal/agent/tools — and tools imports cron, so cron CANNOT import handlers
// without a cycle). The composition root (cmd/aura, which imports both) adapts each
// handlers.Handler into this interface and supplies the map. dispatch.go therefore
// unit-tests against fake handlers with zero LLM/tool wiring.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/scoring"
	"github.com/google/uuid"
)

// HandlerMeta is the per-kind static contract (Slice 0.9): the kind it serves, its
// wall-clock budget, and whether a missed window reschedules it on recovery (D-18).
type HandlerMeta struct {
	Kind                  TaskKind
	MaxDuration           time.Duration
	ReschedulesOnRecovery bool
}

// Job is the plain-value input a Handler runs against (the cron-local mirror of
// handlers.Job; the composition-root adapter translates between them).
type Job struct {
	// TaskID is the task this run belongs to: a message finds its reviewed draft by it.
	TaskID     string
	Payload    []byte
	StepBudget int
	RunID      string
	// MissedSince is non-zero only for a boot catch-up run (D-18): the original
	// slipped fire. A handler (backup) uses it to decide whether to emit the SC#3
	// missed-past-the-window alert; it is the zero value for a normal tick run.
	MissedSince time.Time
	// OriginConversationID is the conversation UUID the run works in. An agent_job has one
	// unless there is no chat to be had (task_home.go). The adapter relays it to handlers.Job
	// so a headless agent_job's gateway decision-fact keys on a real conversation UUID, never
	// the flat run session (Open Q1), which is not a UUID and fails every reservation.
	OriginConversationID string
	// Tell sets the notification's and the origin record's text for this run, leaving the
	// returned summary to the ledger (dispatch_tell.go). A failed run reports its failure
	// instead. A handler that never calls it notifies and records its summary.
	Tell func(notice, record string)
	// Offer sets the answer buttons that go out with the told notice on a channel that shows them
	// (deliver.go). Nil outside the dispatcher.
	Offer func(buttons []NoticeButton)
}

// NoticeButton is an answer a told notice offers: its label, and the data its press carries back.
type NoticeButton struct {
	Text string `json:"text"`
	Data string `json:"data"`
}

// Handler is the per-kind unit of work the dispatcher routes to. Run returns the
// audit summary + a terminal error (nil on success).
type Handler interface {
	Meta() HandlerMeta
	Run(ctx context.Context, job Job) (summary string, err error)
}

// RunCompleter writes a terminal run state — the run-lifecycle seam the dispatcher
// needs (the concrete *Store satisfies it; unit tests inject a fake without a pool).
type RunCompleter interface {
	CompleteRun(ctx context.Context, p CompleteRunParams) error
}

var _ RunCompleter = (*Store)(nil)

// PendingNotificationStore is the durable notification queue seam. *Store
// satisfies it; tests can inject a small fake without a database.
type PendingNotificationStore interface {
	InsertPendingNotification(ctx context.Context, p InsertPendingNotificationParams) (PendingNotification, error)
	SweepDueNotifications(ctx context.Context, attemptBound, limit int) ([]PendingNotification, error)
	MarkNotificationDelivered(ctx context.Context, id string) error
	MarkNotificationFailed(ctx context.Context, id, lastErr string) error
	MarkNotificationUndeliverable(ctx context.Context, id, lastErr string) error
}

var _ PendingNotificationStore = (*Store)(nil)

// RunOutcomeRecorder applies a finished run to its task: the failure count and the auto-pause.
type RunOutcomeRecorder interface {
	RecordRunOutcome(ctx context.Context, taskID string, succeeded bool, pauseAfter int) (RunOutcome, error)
}

var _ RunOutcomeRecorder = (*Store)(nil)

// ConversationRecorder appends a finished run's outcome to the conversation it is told in
// (task_home.go), so a person finds it in their chats rather than only on whatever channel can
// push to them. A record is written once for each deliveryKey, which also tells it from a turn of
// the conversation: a message sent before the chat showed it still continues after it.
type ConversationRecorder interface {
	AppendAssistantTurn(ctx context.Context, conversationID, deliveryKey, text string) error
	// AppendReportTurn records generated text, an agent_job's report, under its author line.
	// The recorder stores the report in the untrusted envelope, which cron cannot mint without
	// importing the agent.
	// note is Aura's own text (a failed delivery), recorded after the envelope, outside it; ""
	// for none.
	AppendReportTurn(ctx context.Context, conversationID, deliveryKey, author, report, note string) error
}

// Dispatch routes a claimed task to its handler and owns the run lifecycle. It
// satisfies the Dispatcher seam the tick loop calls on the held conn (claim.go).
type Dispatch struct {
	deps     DispatchDeps
	handlers map[TaskKind]Handler
	// upgradeSettled and upgradeCopied hold the ids of the tasks whose upgrade notice this
	// process already pushed or settled, and already copied into its conversation, so a retry
	// of the start's pass repeats neither (upgrade_notice.go).
	upgradeSettled sync.Map
	upgradeCopied  sync.Map
	waiting        *waitingRecords
}

var _ Dispatcher = (*Dispatch)(nil)

// ReschedulesOnRecovery reports a kind's HandlerMeta.ReschedulesOnRecovery (M-g) — the
// handler-meta lookup seam the boot catch-up consults (recover.go). An unknown kind
// (no handler) reports false: the dispatcher would fail that kind loud at dispatch
// time anyway, so the catch-up should not re-fire a kind it cannot route. The
// composition root passes this method as SchedulerConfig.ReschedulesOnRecovery.
func (d *Dispatch) ReschedulesOnRecovery(kind TaskKind) bool {
	h, ok := d.handlers[kind]
	if !ok {
		return false
	}
	return h.Meta().ReschedulesOnRecovery
}

// NewDispatch builds the dispatcher from the kind→handler map (no dispatch switch)
// and the run-lifecycle deps. The map is supplied by the composition root, which
// adapts the internal/cron/handlers impls into the cron-local Handler interface.
func NewDispatch(handlers map[TaskKind]Handler, deps DispatchDeps) *Dispatch {
	if deps.AlertThreshold == "" {
		deps.AlertThreshold = scoring.Risky
	}
	if deps.NotificationStore == nil {
		if store, ok := deps.Store.(PendingNotificationStore); ok {
			deps.NotificationStore = store
		}
	}
	if deps.LapsedApprovals == nil {
		if store, ok := deps.Store.(LapsedApprovalStore); ok {
			deps.LapsedApprovals = store
		}
	}
	if deps.OutcomeRecorder == nil {
		if store, ok := deps.Store.(RunOutcomeRecorder); ok {
			deps.OutcomeRecorder = store
		}
	}
	if deps.PauseAfterFailures == nil {
		n := pauseAfterFailures()
		deps.PauseAfterFailures = &n
	}
	if deps.RetryScheduler == nil {
		if store, ok := deps.Store.(TransientRetryScheduler); ok {
			deps.RetryScheduler = store
		}
	}
	if deps.TaskOrigins == nil {
		if store, ok := deps.Store.(TaskOriginSetter); ok {
			deps.TaskOrigins = store
		}
	}
	if deps.UpgradeNotices == nil {
		if store, ok := deps.Store.(UpgradeNoticeStore); ok {
			deps.UpgradeNotices = store
		}
	}
	return &Dispatch{deps: deps, handlers: handlers, waiting: newWaitingRecords()}
}

// Dispatch runs the handler for task.Kind, writes the terminal run state, and
// notifies. A failure the handler marked retryable re-arms the task instead of being
// reported (transient_retry.go). A missing handler for an unknown kind is a terminal
// failed run (never a silent drop, D-21). The held conn (claim.go) keeps the advisory lock for the run's
// lifetime; CompleteRun writes through the pool but the lock is unaffected.
func (d *Dispatch) Dispatch(ctx context.Context, task Task, c *Claim) (err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = context.WithoutCancel(ctx)
	ctx, end := schedulerJobBoundary.Start(ctx)
	defer end.PanicSafe(&err)
	ctx, err = scheduledOperationContext(ctx, task, c)
	if err != nil {
		return err
	}
	h, ok := d.handlers[task.Kind]
	if !ok {
		err := fmt.Errorf("no handler for kind %q", task.Kind)
		d.complete(ctx, task, c.RunID, "failed", "", err)
		_ = d.notify(ctx, task, c.RunID, "", nil, err)
		return err
	}

	maxDuration := h.Meta().MaxDuration
	if maxDuration <= 0 {
		err := fmt.Errorf("handler for kind %q has invalid max duration %s", task.Kind, maxDuration)
		d.complete(ctx, task, c.RunID, "failed", "", err)
		_ = d.notify(ctx, task, c.RunID, "", nil, err)
		return err
	}
	runCtx, cancel := context.WithTimeout(ctx, maxDuration)
	defer cancel()
	task, workplace := d.homeTask(ctx, task, c.RunID)
	var told toldText
	job := Job{TaskID: task.ID, Payload: task.Payload, StepBudget: task.StepBudget, RunID: c.RunID, MissedSince: c.MissedSince, OriginConversationID: workplace, Tell: told.tell}
	// Buttons go out with a notice; where none goes, the cockpit draws them beside the record.
	if task.NotifyRoute != string(RouteStdout) && task.NotifyRoute != string(RouteNone) {
		job.Offer = told.offer
	}
	summary, runErr := h.Run(runCtx, job)
	if !isQuietJob(task.Kind) {
		// The person may have deleted or archived the chat while the job ran.
		task = d.moveHome(ctx, task)
	}

	status := "completed"
	if runErr != nil {
		status = "failed"
	}
	d.complete(ctx, task, c.RunID, status, summary, runErr)
	if d.scheduleRetry(ctx, task, c.RunID, runErr) {
		return runErr
	}
	reported := d.recordOutcome(ctx, task, runErr)
	notice, record := told.texts(task, summary)
	undelivered := d.notify(ctx, task, c.RunID, notice, told.offered(reported), reported)
	d.recordToOrigin(ctx, task, c.RunID, record, reported, undelivered)
	return runErr
}

// recordOutcome applies the run to its task's failure count and returns the error to report.
// When this failure paused the task, the report says so, so the operator learns why it stopped
// firing from the same notification that told them it failed. The run ledger keeps the raw
// error (complete ran first). A task the operator may not stop is never counted or paused. A quiet
// job is counted, because the outcome also ends its chain of transient retries, and never paused.
func (d *Dispatch) recordOutcome(ctx context.Context, task Task, runErr error) error {
	pauseAfter := *d.deps.PauseAfterFailures
	if isQuietJob(task.Kind) {
		pauseAfter = 0
	}
	if d.deps.OutcomeRecorder == nil || (!IsPausableKind(task.Kind) && !isQuietJob(task.Kind)) {
		return runErr
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), completeRunTimeout)
	defer cancel()
	outcome, err := d.deps.OutcomeRecorder.RecordRunOutcome(writeCtx, task.ID, runErr == nil, pauseAfter)
	if err != nil {
		slog.Warn("dispatch record run outcome", "task", task.ID, "err", err)
		return runErr
	}
	if !outcome.PausedNow {
		return runErr
	}
	return newPausedRunError(runErr, outcome.ConsecutiveFailures)
}

// scheduledOperationContext derives identity from the durable task row and the
// logical key from immutable task/run IDs. Re-dispatching one Claim produces the
// same operation; a later claimed run necessarily produces a different key.
func scheduledOperationContext(ctx context.Context, task Task, claim *Claim) (context.Context, error) {
	if claim == nil {
		return nil, errors.New("cron dispatch: nil claim")
	}
	identityID := operationIdentity(task.IdentityID)
	fingerprint, err := idempotency.FingerprintTyped(struct {
		TaskID  string   `json:"task_id"`
		RunID   string   `json:"run_id"`
		Kind    TaskKind `json:"kind"`
		Payload []byte   `json:"payload"`
	}{TaskID: task.ID, RunID: claim.RunID, Kind: task.Kind, Payload: append([]byte(nil), task.Payload...)})
	if err != nil {
		return nil, fmt.Errorf("cron dispatch operation fingerprint: %w", err)
	}
	operation := idempotency.Operation{
		Key: idempotency.OperationKey{
			IdentityID: identityID,
			Scope:      idempotency.ScopeSchedulerRun,
			Key:        task.ID + ":" + claim.RunID,
		},
		Fingerprint: fingerprint,
		Correlation: claim.RunID,
	}
	trusted := identityctx.WithIdentityID(ctx, identityID)
	operationCtx, err := idempotency.WithOperation(trusted, operation)
	if err != nil {
		return nil, fmt.Errorf("cron dispatch operation: %w", err)
	}
	return operationCtx, nil
}

// operationIdentity is the identity a scheduled effect runs as, for the run and for every
// retry of its notification. System scheduler rows may carry the "local" sentinel rather
// than a UUID (the column is text with DEFAULT 'local', and the boot seeders create their
// sweeps with no identity at all). The effect still retains task.IdentityID for delivery,
// while registry ownership maps that non-tenant sentinel to a durable owner. A valid
// tenant UUID is preserved exactly.
//
// That owner is the SERVICE identity, not the local seed. This is the same defect
// idempotency_http.go already fixed for the public mutations, in the same registry:
// idempotency_operations.identity_id is FK'd to aura.identities ON DELETE CASCADE, and
// serve_auth.go DELETES the local seed the moment an operator enrolls. Every boot after
// that re-seeds the system sweeps with the sentinel again, so this fallback wrote a
// foreign key to a row that no longer existed and the dispatch failed — for the
// scheduler's own system tasks, on every tick, forever. The service identity survives
// (migration 0049 seeds it kind=service) and carries no user capabilities.
func operationIdentity(identityID string) string {
	if _, err := uuid.Parse(identityID); err != nil {
		return identityctx.CLIServiceIdentity
	}
	return identityID
}

// completeRunTimeout bounds the terminal run-state write on the detached ctx (M-h): a
// short deadline so a wedged DB during shutdown can never hang the drain, while still
// leaving ample room for the single UPDATE to land.
const completeRunTimeout = 5 * time.Second

// complete writes the terminal run state. The idempotency key is the run id (each
// claim opens a unique run; a redelivered completion of the SAME run trips the
// completed_with_hash UNIQUE constraint and is swallowed as ErrAlreadyRunning, SC#2).
//
// The write runs on a ctx DETACHED from the (possibly signal-cancelled) root via
// context.WithoutCancel + a short deadline (M-h). On graceful shutdown the dispatch
// ctx is already cancelled, and pgx rejects a query on a cancelled ctx — so the
// terminal write would only be logged and the run would stay 'running' until the 90s
// orphan scan reclaimed it. WithoutCancel preserves any tracing values while severing
// the cancellation, so the run-state ledger stays accurate even mid-shutdown.
func (d *Dispatch) complete(ctx context.Context, task Task, runID, status, summary string, runErr error) {
	lastErr := ""
	if runErr != nil {
		lastErr = runErr.Error()
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), completeRunTimeout)
	defer cancel()
	err := d.deps.Store.CompleteRun(writeCtx, CompleteRunParams{
		RunID:         runID,
		Status:        status,
		Summary:       summary,
		LastError:     lastErr,
		CompletedHash: runID,
	})
	if err != nil {
		slog.Warn("dispatch complete run", "task", task.ID, "run", runID, "status", status, "err", err)
	}
}

// notify delivers the run outcome to the per-task route (D-19). It notifies on
// success (the summary) AND on failure (D-21, "<kind> failed: <LastError>"). A
// RISKY/DESTRUCTIVE task rides the same route as an immediate alert (D-27). A
// non-destructive, non-immediate notification inside quiet hours is deferred —
// skipped this tick (D-23); a reminder still fires (its delivery IS the task, not an
// advisory notification). buttons go with the text where a channel shows them, and a deferred
// or queued push keeps them (deliver.go). It returns the error of a push that failed now and was
// queued for the bounded retry, and nil when the push was delivered, deferred or not wanted.
func (d *Dispatch) notify(ctx context.Context, task Task, runID, summary string, buttons []NoticeButton, runErr error) error {
	if task.NotifyRoute == string(RouteNone) {
		return nil
	}
	if d.deps.Notifier == nil {
		return nil
	}
	// A transition-aware system probe returns an empty healthy summary so routine
	// success stays on metrics/the run ledger only. It may also return a typed error
	// for an outage already reported; keep the run failed without paging every tick.
	if runErr == nil && strings.TrimSpace(summary) == "" {
		return nil
	}
	if suppressed(runErr) {
		return nil
	}
	text := summary
	if runErr != nil {
		text = failureText(task, runErr, summary)
	}

	if notifyAfter, deferred := d.deferral(ctx, task, runErr); deferred {
		left, kept := d.deferPending(ctx, task, runID, text, buttons, notifyAfter)
		if kept {
			slog.Info("notification deferred to quiet-hours window end", "task", task.ID)
			return nil
		}
		// A notice that cannot be kept for later is told now, to the recipients whose row failed:
		// quiet hours are not worth losing it.
		task = left
	}
	// Prefer the origin channel (R4/R7): a reminder set in a Telegram DM lands back
	// in that DM. deliverToOrigin returns true when delivery is the channel's concern
	// (delivered, or owns-but-failed-and-queued) — only fall through to the per-task
	// route when the explicit route is not a channel projection.
	if handled, undelivered := d.deliverToOrigin(ctx, task, runID, text, buttons); handled {
		if undelivered != nil {
			slog.Warn("dispatch channel push undelivered", "task", task.ID, "route", task.NotifyRoute, "err", undelivered)
		}
		return undelivered
	}
	err := d.deps.Notifier.Notify(ctx, NotifyRoute(task.NotifyRoute), text)
	if err != nil {
		slog.Warn("dispatch notify undelivered (bound-retry on a later tick)", "task", task.ID, "err", err)
		if perr := d.insertPendingNotification(ctx, task, runID, text, buttons, time.Now().UTC(), "failed", err.Error()); perr != nil {
			slog.Warn("persist failed scheduler notification", "task", task.ID, "run", runID, "err", perr)
		}
	}
	return err
}

// deferral returns the instant a notice of this task waits for, under its person's own quiet
// hours (D-23); false sends it now. A failure, a reminder and an immediate alert are never held,
// and none of them reads the window. A nil QuietHoursEnd never defers.
func (d *Dispatch) deferral(ctx context.Context, task Task, runErr error) (time.Time, bool) {
	if runErr != nil || task.Kind == KindReminder || d.deps.QuietHoursEnd == nil ||
		scoring.RequiresImmediateAlert(d.taskTier(task), d.deps.AlertThreshold) {
		return time.Time{}, false
	}
	return d.deps.QuietHoursEnd(ctx, task.IdentityID)
}

// taskTier recomputes the risk tier at dispatch from the task's kind + payload (the
// schedule-time gate already routed Destructive to pending_approval; this recompute
// drives the immediate-alert decision, D-27). scoring takes the threshold as an
// argument, never reads env (the purity contract).
func (d *Dispatch) taskTier(task Task) scoring.RiskTier {
	return scoring.ComputeTaskTier(scoring.TaskArgs{
		Kind:         string(task.Kind),
		ScheduleKind: string(task.ScheduleKind),
		Payload:      task.Payload,
	})
}

// The default bound gives a failed notice 8 retries over about an hour, because the sweep backs
// off 30 s doubling per failure (MarkNotificationFailed). Before the backoff, the old bound of 3
// was spent in 32 s of an outage on 2026-10-09 (prd.md §15).
const (
	defaultPendingNotificationAttemptBound = 8
	pendingNotificationSweepLimit          = 50
)

func pendingNotificationAttemptBound() int {
	return envInt("AURA_SCHEDULER_NOTIFY_RETRY_ATTEMPTS", defaultPendingNotificationAttemptBound)
}

func (d *Dispatch) sweepNotifications(ctx context.Context) error {
	if d.deps.NotificationStore == nil || d.deps.Notifier == nil {
		return nil
	}
	rows, err := d.deps.NotificationStore.SweepDueNotifications(ctx, pendingNotificationAttemptBound(), pendingNotificationSweepLimit)
	if err != nil {
		return err
	}
	for _, n := range rows {
		// The retry runs as the row's owner, as the first attempt did: the tick's own
		// context carries no identity, and every MCP self-send refuses a call without one
		// (measured 2026-10-05, all three WhatsApp retries).
		rowCtx := identityctx.WithIdentityID(ctx, operationIdentity(n.IdentityID))
		// Prefer the origin channel keyed on the ROW's identity snapshot (R6/Step 2):
		// a quiet-hours-deferred / failed notification routes back to the channel it
		// came from after the sweep, not the default route. The gate is the SAME one
		// the live-task path uses (deliver.go originGate).
		outcome, derr := d.deliverSweptRow(rowCtx, n)
		switch outcome {
		case sweepDelivered:
			d.markSweptDelivered(ctx, n.ID)
			continue
		case sweepKeep:
			// owns-but-failed: keep the row (same-channel retry next sweep), do NOT
			// fall back to Notifier (no cross-channel double-delivery, Pitfall 3).
			d.markSweptFailed(ctx, n.ID, derr.Error())
			continue
		case sweepUndeliverable:
			d.markSweptUndeliverable(ctx, n.ID, derr.Error())
			continue
		case sweepFallback:
			// The explicit route is not a conversation projection; use its notifier.
		}
		if err := d.deps.Notifier.Notify(rowCtx, NotifyRoute(n.NotifyRoute), n.Body); err != nil {
			d.markSweptFailed(ctx, n.ID, err.Error())
			continue
		}
		d.markSweptDelivered(ctx, n.ID)
	}
	return nil
}

func (d *Dispatch) markSweptDelivered(ctx context.Context, id string) {
	if err := d.deps.NotificationStore.MarkNotificationDelivered(ctx, id); err != nil {
		slog.Warn("mark scheduler notification delivered", "notification", id, "err", err)
	}
}

func (d *Dispatch) markSweptUndeliverable(ctx context.Context, id, lastErr string) {
	if err := d.deps.NotificationStore.MarkNotificationUndeliverable(ctx, id, lastErr); err != nil {
		slog.Warn("mark scheduler notification undeliverable", "notification", id, "err", err)
	}
}

func (d *Dispatch) markSweptFailed(ctx context.Context, id, lastErr string) {
	if err := d.deps.NotificationStore.MarkNotificationFailed(ctx, id, lastErr); err != nil {
		slog.Warn("mark scheduler notification failed", "notification", id, "err", err)
	}
}
