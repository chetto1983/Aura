package cron

import (
	"context"
	"time"

	"github.com/chetto1983/aura/internal/scoring"
)

// DispatchDeps carries the run lifecycle collaborators: the store (run completion),
// the Notifier (delivery), the alert threshold, and the quiet-hours predicate.
type DispatchDeps struct {
	Store             RunCompleter
	NotificationStore PendingNotificationStore
	Notifier          Notifier
	AlertThreshold    scoring.RiskTier
	// QuietHoursEnd returns the instant the task's person's own "Non disturbare" window ends, on
	// their Profile zone's wall clock, and false outside it (quiet_hours.go, D-23). A held notice
	// keeps that instant as its durable notify_after. Nil = never quiet.
	QuietHoursEnd func(ctx context.Context, identityID string) (time.Time, bool)
	// ChannelDeliverer projects stdout to its exact origin conversation and explicit
	// telegram to the linked identity. The composition root adapts the channel registry.
	ChannelDeliverer ChannelDeliverer
	// ButtonDeliverer shows a told notice's answer buttons on Telegram. Nil, or a channel that does not
	// own the account, sends the text alone.
	ButtonDeliverer ButtonDeliverer
	// ConversationRecorder writes a finished run's outcome back into the conversation
	// the task was scheduled from. It is the cron-LOCAL consumer-declared interface the
	// composition root adapts *conversations.Store onto, mirroring ChannelDeliverer —
	// cron imports neither conversations nor config. Nil → no-op.
	//
	// It exists because a push is not a record. Measured 2026-08-26: an operator
	// scheduled a reminder from the COCKPIT, the run completed, and the result went to
	// Telegram — the only channel in the tree implementing Deliverer — while the cockpit
	// conversation ended at "scheduled ✅" and never learned the outcome. The origin was
	// on the task all along (origin_conversation_id) and only the approval-pause path
	// read it. LibreChat's rule (D-00): the conversation IS the channel.
	ConversationRecorder ConversationRecorder
	// Steer carries a finished agent_job's record to the turn its owner is running in the origin
	// conversation, which never re-reads the store mid-turn (dispatch_record.go). Nil → the
	// record alone, read on the next turn.
	Steer ReportSteerer
	// RunNotices tells the person's devices of a result written in its conversation. Nil → nobody.
	RunNotices RunNotifier
	// TaskConversations and TaskOrigins move a task whose conversation was deleted, or an
	// agent_job that never had one, into one of its own (task_home.go). TaskOrigins defaults
	// from Store; either nil → the task keeps its origin, deleted or absent.
	TaskConversations TaskConversations
	TaskOrigins       TaskOriginSetter
	// OutcomeRecorder counts failed runs and pauses a task after
	// AURA_SCHEDULER_PAUSE_AFTER_FAILURES of them. Nil → defaulted from Store in NewDispatch
	// when the concrete *Store is supplied; still nil means no counting and no auto-pause.
	OutcomeRecorder RunOutcomeRecorder
	// PauseAfterFailures overrides AURA_SCHEDULER_PAUSE_AFTER_FAILURES when non-nil (tests).
	PauseAfterFailures *int
	// RetryScheduler re-arms a job that failed on a transient model error before any tool ran.
	// Nil → defaulted from Store in NewDispatch; still nil means such a job is never retried.
	RetryScheduler TransientRetryScheduler
	// LapsedApprovals, LapsedPauseCloser and LapsedMessages back the expiry of a one-shot whose
	// time passed unapproved (deliver_lapsed.go). LapsedApprovals defaults from Store; the other
	// two may be nil: no pause to close, no message to settle.
	LapsedApprovals   LapsedApprovalStore
	LapsedOrigin      LapsedOriginRecorder
	LapsedPauseCloser LapsedPauseCloser
	LapsedMessages    LapsedMessages
	// UpgradeNotices backs the one notice per agent_job the consent upgrade paused
	// (upgrade_notice.go). Nil → defaulted from Store in NewDispatch; still nil means no notice.
	UpgradeNotices UpgradeNoticeStore
}
