package cron

// store_manage.go holds the cockpit scheduler-management reads/writes (GOV-03 write):
// the active+pending board list and the run-now / reschedule verbs the
// governance API exposes. They are thin sqlc wrappers (the :execrows queries return
// rows-affected so a miss maps to ErrTaskNotFound). The board read leaves system tasks
// out; the write guard lives in the handler (IsUserManageableKind, IsCancellableKind) —
// a store method mutates by id + status only.

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// personKinds is what a person schedules and may stop. With the memory tidy, which only its switch
// stops, the follow-ups' sweep and the proposals, it is also all an identity's deactivation or purge
// may touch: enrolment hands the deployment's sweeps to the operator's identity
// (retireLegacyLocalIdentity), so owning a task does not make it that person's. The queries take the
// list as a parameter, so Go and SQL cannot name two different sets.
var personKinds = []TaskKind{KindReminder, KindAgentJob, KindMessage}

// identityKindsWithout is IdentityTaskKinds without some: a deactivation pauses all but the
// message, which it cancels instead, and the Activity panel leaves out what nobody scheduled.
func identityKindsWithout(without ...TaskKind) []string {
	return slices.DeleteFunc(IdentityTaskKinds(), func(kind string) bool { return slices.Contains(without, TaskKind(kind)) })
}

// IdentityTaskKinds is every kind an identity owns: what a person schedules, plus the memory tidy,
// the follow-ups' sweep and the proposals. The system's own sweeps are not in it.
func IdentityTaskKinds() []string {
	kinds := make([]string, 0, len(personKinds)+3)
	for _, kind := range personKinds {
		kinds = append(kinds, string(kind))
	}
	return append(kinds, string(KindMemoryTidy), string(KindMailFollow), string(KindProposals))
}

// IsUserManageableKind reports whether a task kind is operator-managed (reminder, agent_job,
// message, the two backups) rather than one of the system-seeded sweeps.
// The cockpit write handlers refuse to run/edit/pause/cancel a system sweep: those are
// seeded on a fixed cadence and must never be operator-mutated.
func IsUserManageableKind(k TaskKind) bool {
	return IsCancellableKind(k) || k == KindBackupPostgres || k == KindBackupObjects
}

// IsCancellableKind reports whether the operator may cancel a task of this kind: an
// operator-managed one other than a backup. The operator decided on 2026-10-05 that the
// database backup must never be stopped from the cockpit or the agent, and the object backup
// is its sibling.
func IsCancellableKind(k TaskKind) bool {
	return slices.Contains(personKinds, k)
}

// ListLiveTasksOfKind returns one identity's active and paused tasks of a kind, the ones a
// repeated enable must find instead of creating a second.
func (s *Store) ListLiveTasksOfKind(ctx context.Context, identityID string, kind TaskKind) ([]Task, error) {
	rows, err := s.q.ListLiveTasksOfKind(ctx, sqlc.ListLiveTasksOfKindParams{IdentityID: identityID, Kind: string(kind)})
	if err != nil {
		return nil, fmt.Errorf("list live %s tasks: %w", kind, err)
	}
	out := make([]Task, 0, len(rows))
	for _, r := range rows {
		out = append(out, taskFromRow(r))
	}
	return out, nil
}

// DeleteIdentityTasks removes what a purged identity scheduled (IdentityTaskKinds), then every
// ended run of the identity whose task is gone, with those runs' notifications: the deleted tasks'
// runs and a fired one-shot's history (0184). Deleting an identity's row reaches none of them:
// identity_id is text with no foreign key on both tables. A system task stays and keeps firing,
// with its runs, owned by an id that no longer exists: nothing on its path reads the identity's
// row. A run still running is left to the tick's prune once it ends.
func (s *Store) DeleteIdentityTasks(ctx context.Context, identityID string) error {
	err := s.q.DeleteIdentityTaskRows(ctx, sqlc.DeleteIdentityTaskRowsParams{IdentityID: identityID, Kinds: IdentityTaskKinds()})
	if err != nil {
		return fmt.Errorf("delete tasks of identity %q: %w", identityID, err)
	}
	// Valid even when empty: a NULL identity would prune every identity's runs. Every ended run,
	// whatever the clocks say: one the database stamped ahead of the daemon's clock still goes.
	identity := pgtype.Text{String: identityID, Valid: true}
	everEnded := pgtype.Timestamptz{InfinityModifier: pgtype.Infinity, Valid: true}
	if _, err := s.pruneEndedRuns(ctx, identity, everEnded); err != nil {
		return fmt.Errorf("delete runs of identity %q: %w", identityID, err)
	}
	return nil
}

// ListManageableTasks returns the active, pending_approval and paused tasks a person scheduled
// (the cockpit board), so a message awaiting its draft review shows beside the running tasks and
// a paused one can be resumed. System tasks are left out, the two backups included (operator,
// 2026-12-12): they keep running, and `aura task run_now` still runs one.
func (s *Store) ListManageableTasks(ctx context.Context) ([]Task, error) {
	rows, err := s.q.ListManageableTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list manageable tasks: %w", err)
	}
	out := make([]Task, 0, len(rows))
	for _, r := range rows {
		if task := taskFromRow(r); IsCancellableKind(task.Kind) {
			out = append(out, task)
		}
	}
	return out, nil
}

// RunTaskNow advances an active task's next fire to now so the next tick claims it. A
// non-active task (pending/cancelled/absent) is ErrTaskNotFound.
func (s *Store) RunTaskNow(ctx context.Context, id string) error {
	u, err := db.ParseUUID("uuid", id)
	if err != nil {
		return fmt.Errorf("run task now: %w", err)
	}
	n, err := s.q.RunTaskNowRow(ctx, u)
	if err != nil {
		return fmt.Errorf("run task now %q: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("run task now %q: %w", id, ErrTaskNotFound)
	}
	return nil
}

// SetTaskOrigin records the conversation a task answers in from now on, or a quiet job works in
// (task_home.go). An absent or cancelled task is ErrTaskNotFound.
func (s *Store) SetTaskOrigin(ctx context.Context, id, conversationID string) error {
	u, err := db.ParseUUID("uuid", id)
	if err != nil {
		return fmt.Errorf("set task origin: %w", err)
	}
	conv, err := db.ParseUUID("origin_conversation_id", conversationID)
	if err != nil {
		return fmt.Errorf("set task origin: %w", err)
	}
	n, err := s.q.SetTaskOriginRow(ctx, sqlc.SetTaskOriginRowParams{ID: u, OriginConversationID: conv})
	if err != nil {
		return fmt.Errorf("set task origin %q: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("set task origin %q: %w", id, ErrTaskNotFound)
	}
	return nil
}

// SetRunConversation records the conversation a quiet job's run is told in (task_home.go).
func (s *Store) SetRunConversation(ctx context.Context, runID, conversationID string) error {
	run, err := db.ParseUUID("run_id", runID)
	if err != nil {
		return fmt.Errorf("set run conversation: %w", err)
	}
	conv, err := db.ParseUUID("origin_conversation_id", conversationID)
	if err != nil {
		return fmt.Errorf("set run conversation: %w", err)
	}
	if err := s.q.SetRunConversation(ctx, sqlc.SetRunConversationParams{ID: run, OriginConversationID: conv}); err != nil {
		return fmt.Errorf("set conversation of run %q: %w", runID, err)
	}
	return nil
}

// SetTaskDelivery moves an active or paused task's delivery. An empty origin is a task told in the
// main chat; nil recipients push to every linked account the route reaches. A task that is not live is ErrTaskNotFound.
func (s *Store) SetTaskDelivery(ctx context.Context, id, route, origin string, recipients []int64) error {
	u, err := db.ParseUUID("uuid", id)
	if err != nil {
		return fmt.Errorf("set task delivery: %w", err)
	}
	n, err := s.q.SetTaskDeliveryRow(ctx, sqlc.SetTaskDeliveryRowParams{
		ID: u, NotifyRoute: route, OriginConversationID: uuidOrNull(origin), TelegramRecipients: recipients,
	})
	if err != nil {
		return fmt.Errorf("set task delivery %q: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("set task delivery %q: %w", id, ErrTaskNotFound)
	}
	return nil
}

// UpdateTaskParams carries a reschedule edit: the new grammar (validated by the caller
// via ParseSchedule + FirstFire), the recomputed first fire, and the payload/notify. An empty
// OriginConversationID or TelegramRecipients keeps the task's own.
type UpdateTaskParams struct {
	Spec                 ScheduleSpec
	NextRunAt            time.Time
	Payload              []byte
	NotifyRoute          string
	OriginConversationID string
	TelegramRecipients   []int64
}

// UpdateTask rewrites a task's schedule, payload and notify route. Active, paused and
// pending tasks are editable until a pending one-shot reaches its approval deadline.
func (s *Store) UpdateTask(ctx context.Context, id string, p UpdateTaskParams) error {
	if !ValidNotifyRoute(p.NotifyRoute) {
		return fmt.Errorf("update task: notify route %q is not explicit", p.NotifyRoute)
	}
	u, err := db.ParseUUID("uuid", id)
	if err != nil {
		return fmt.Errorf("update task: %w", err)
	}
	n, err := s.q.UpdateTaskScheduleRow(ctx, sqlc.UpdateTaskScheduleRowParams{
		ID:                   u,
		ScheduleKind:         string(p.Spec.Kind),
		CronExpr:             text(p.Spec.CronExpr),
		EveryMinutes:         int4OrNull(p.Spec.EveryMinutes),
		RunAt:                tsOrNull(p.Spec.RunAt),
		Tz:                   p.Spec.TZ,
		Payload:              payloadOrEmpty(p.Payload),
		NotifyRoute:          p.NotifyRoute,
		NextRunAt:            tsOrNull(p.NextRunAt),
		OriginConversationID: uuidOrNull(p.OriginConversationID),
		TelegramRecipients:   p.TelegramRecipients,
	})
	if err != nil {
		return fmt.Errorf("update task %q: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("update task %q: %w", id, ErrTaskNotFound)
	}
	return nil
}
