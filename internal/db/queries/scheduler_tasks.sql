-- name: CreateTask :one
INSERT INTO aura.scheduler_tasks (
    id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
    step_budget, status, next_run_at, notify_route, identity_id, origin_conversation_id,
    telegram_recipients, origin_tool_call_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, sqlc.narg(origin_tool_call_id))
-- A retried turn parks the same model call again: it must find this row, not add a second
-- (migration 0155, decision 30). No row back means GetTaskByOriginCall has it.
ON CONFLICT (identity_id, origin_conversation_id, origin_tool_call_id)
    WHERE origin_tool_call_id IS NOT NULL DO NOTHING
RETURNING id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
    step_budget, status, next_run_at, notify_route, identity_id, origin_conversation_id,
    created_at, updated_at, consecutive_failures, paused_reason, transient_retries,
    telegram_recipients, origin_tool_call_id;

-- name: GetTask :one
SELECT id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
    step_budget, status, next_run_at, notify_route, identity_id, origin_conversation_id,
    created_at, updated_at, consecutive_failures, paused_reason, transient_retries,
    telegram_recipients, origin_tool_call_id
FROM aura.scheduler_tasks
WHERE id = $1;

-- name: GetTaskByOriginCall :one
SELECT id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
    step_budget, status, next_run_at, notify_route, identity_id, origin_conversation_id,
    created_at, updated_at, consecutive_failures, paused_reason, transient_retries,
    telegram_recipients, origin_tool_call_id
FROM aura.scheduler_tasks
WHERE identity_id = sqlc.arg(identity_id) AND origin_conversation_id = sqlc.arg(origin_conversation_id)
  AND origin_tool_call_id = sqlc.arg(origin_tool_call_id);

-- name: ListActiveTasks :many
SELECT id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
    step_budget, status, next_run_at, notify_route, identity_id, origin_conversation_id,
    created_at, updated_at, consecutive_failures, paused_reason, transient_retries,
    telegram_recipients, origin_tool_call_id
FROM aura.scheduler_tasks
WHERE status = 'active'
ORDER BY next_run_at ASC NULLS LAST, id ASC;

-- name: ListLiveTasksOfKind :many
-- One identity's tasks of a kind that still fire or could be resumed.
SELECT id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
    step_budget, status, next_run_at, notify_route, identity_id, origin_conversation_id,
    created_at, updated_at, consecutive_failures, paused_reason, transient_retries,
    telegram_recipients, origin_tool_call_id
FROM aura.scheduler_tasks
WHERE identity_id = $1 AND kind = $2 AND status IN ('active', 'paused')
ORDER BY created_at, id;

-- name: DueTasks :many
-- Claim correctness is held by the per-task pg_try_advisory_lock (claim.go), NOT a
-- row lock here: this SELECT runs on the autocommit pool, so any FOR UPDATE SKIP
-- LOCKED would release the instant the SELECT returns (inert, L5). The advisory lock
-- is what makes each due task a singleton across concurrent workers.
SELECT id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
    step_budget, status, next_run_at, notify_route, identity_id, origin_conversation_id,
    created_at, updated_at, consecutive_failures, paused_reason, transient_retries,
    telegram_recipients, origin_tool_call_id
FROM aura.scheduler_tasks
WHERE status = 'active' AND next_run_at <= now()
ORDER BY next_run_at ASC
LIMIT $1;

-- name: CancelTask :exec
-- A paused task cancels too; its pause reason goes with the pause (migration 0138 ties a
-- reason to the paused status).
UPDATE aura.scheduler_tasks
SET status = 'cancelled', paused_reason = NULL, updated_at = now()
WHERE id = $1;

-- name: UpdateNextRunAt :exec
UPDATE aura.scheduler_tasks
SET next_run_at = $2, updated_at = now()
WHERE id = $1;

-- name: DeleteSettledOneShots :execrows
-- A one-shot task is finished once it fired (it keeps status 'active' with its next fire
-- cleared) or was cancelled. Once nothing is left for it to do -- no run still running, no
-- notification still owed a retry (one is owed while pending, or failed under the attempt
-- bound $1) -- it is deleted: the operator's decision of 2026-10-05. Its runs stay, with its id and
-- no task, until PruneEndedRuns removes them 48 hours after they ended (0184 and 0189, prd.md §15
-- 2026-12-20). An active one-shot that never ran keeps its row; the board flags it unschedulable.
DELETE FROM aura.scheduler_tasks AS t
WHERE t.schedule_kind = 'at'
    AND (t.status = 'cancelled'
        OR (t.status = 'active'
            AND t.next_run_at IS NULL
            AND EXISTS (SELECT 1 FROM aura.agent_job_runs AS r WHERE r.task_id = t.id)))
    AND NOT EXISTS (
        SELECT 1 FROM aura.agent_job_runs AS r
        WHERE r.task_id = t.id AND r.status = 'running')
    AND NOT EXISTS (
        SELECT 1 FROM aura.pending_notifications AS n
        JOIN aura.agent_job_runs AS r ON r.id = n.run_id
        WHERE r.task_id = t.id
            AND (n.status = 'pending' OR (n.status = 'failed' AND n.attempts < $1)));

-- name: ListManageableTasks :many
-- The cockpit scheduler board (GOV-03 write): active, pending_approval and paused tasks, so
-- an operator sees a message awaiting its draft review beside the running tasks and can resume
-- a paused one on-screen. Nothing is approved from the board: a message is approved from its
-- draft card. Ordered by next fire (pending rows have a non-null next_run_at too — it is the
-- first fire computed at schedule time).
SELECT id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
    step_budget, status, next_run_at, notify_route, identity_id, origin_conversation_id,
    created_at, updated_at, consecutive_failures, paused_reason, transient_retries,
    telegram_recipients, origin_tool_call_id
FROM aura.scheduler_tasks
WHERE status IN ('active', 'pending_approval', 'paused')
ORDER BY next_run_at ASC NULLS LAST, id ASC;

-- name: RunTaskNowRow :execrows
-- Advance an active task's next fire to now so the next tick claims it. Returns rows
-- affected so the caller distinguishes a hit from a non-active (pending/cancelled) task.
UPDATE aura.scheduler_tasks
SET next_run_at = now(), updated_at = now()
WHERE id = $1 AND status = 'active';

-- name: SetTaskOriginRow :execrows
-- Move a task to the conversation it answers in from now on (task_home.go). A cancelled task's outbox
-- already targets its origin. A run that is on its way copied the old conversation, and names the new
-- one too. The call that made the task belongs to the old one: a provider may give the same id to a
-- call of the new one, which must make a task of its own.
WITH answering AS (
    UPDATE aura.agent_job_runs SET origin_conversation_id = $2
    WHERE task_id = $1 AND status = 'running'
)
UPDATE aura.scheduler_tasks AS t
SET origin_conversation_id = $2, origin_tool_call_id = NULL, updated_at = now()
WHERE t.id = $1 AND t.status <> 'cancelled';

-- name: SetTaskDeliveryRow :execrows
-- Move a live task's delivery: its route, the conversation it answers in and the Telegram users it
-- pushes to. A NULL conversation is a task told in the main chat (task_home.go).
UPDATE aura.scheduler_tasks
SET notify_route = @notify_route,
    origin_conversation_id = sqlc.narg('origin_conversation_id')::uuid,
    telegram_recipients = sqlc.narg('telegram_recipients')::bigint[],
    updated_at = now()
WHERE id = @id AND status IN ('active', 'paused');

-- name: UpdateTaskScheduleRow :execrows
-- Reschedule + re-payload a user task (the cockpit edit): rewrite the schedule grammar,
-- payload, notify route, and the recomputed first fire. Guarded to active/pending/paused rows
-- so a cancelled/completed task is not silently revived; a paused task stays paused. A delivery
-- that names a conversation or recipients moves them with the route, and NULL keeps the task's
-- own: the cockpit edit knows neither. As with approval, a pending one-shot's deadline
-- closes edits while it waits for the expiry scan.
WITH locked AS MATERIALIZED (
    SELECT t.id, t.status, t.schedule_kind, t.next_run_at FROM aura.scheduler_tasks AS t
    WHERE t.id = @id AND t.status IN ('active', 'pending_approval', 'paused')
    FOR UPDATE
)
UPDATE aura.scheduler_tasks AS t
SET schedule_kind = @schedule_kind, cron_expr = @cron_expr, every_minutes = @every_minutes,
    run_at = @run_at, tz = @tz, payload = @payload, notify_route = @notify_route,
    next_run_at = @next_run_at,
    origin_conversation_id = COALESCE(sqlc.narg('origin_conversation_id')::uuid, origin_conversation_id),
    telegram_recipients = COALESCE(sqlc.narg('telegram_recipients')::bigint[], telegram_recipients),
    updated_at = now()
FROM locked
WHERE t.id = locked.id
    AND (locked.status <> 'pending_approval' OR locked.schedule_kind <> 'at' OR locked.next_run_at > clock_timestamp());

-- name: PauseTaskRow :execrows
-- The operator pause: an active task stops firing until resumed. Returns rows affected so a
-- task that is not active (pending, already paused, cancelled, absent) maps to a miss.
UPDATE aura.scheduler_tasks
SET status = 'paused', paused_reason = 'operator', updated_at = now()
WHERE id = $1 AND status = 'active';

-- name: PauseIdentityTaskRows :exec
-- Deactivating an identity stops what it scheduled, in one statement. Only an active task
-- changes: a paused task resumes active, so pausing one that awaits approval would skip the
-- approval. @kinds is what a person may stop (IdentityTaskKinds in internal/cron): enrolment
-- hands the deployment's sweeps to the operator's identity, and they must not stop with it.
UPDATE aura.scheduler_tasks
SET status = 'paused', paused_reason = 'identity_deactivated', updated_at = now()
WHERE identity_id = $1 AND status = 'active' AND kind = ANY(@kinds::text[]);

-- name: DeleteIdentityTaskRows :exec
-- Purging an identity removes what it scheduled, whatever the status, and only that: @kinds is
-- PauseIdentityTaskRows' list. Their runs lose their task (0184); cron.Store prunes them next.
DELETE FROM aura.scheduler_tasks WHERE identity_id = $1 AND kind = ANY(@kinds::text[]);

-- name: ResumeTaskRow :execrows
-- Reactivate a paused task at the next fire the caller computed from now, clearing the
-- failure count that may have paused it and any retry it was waiting for. Returns rows
-- affected: a task that is not paused misses, and so does one paused for its consent, which a
-- resume never lifts (migration 0166).
UPDATE aura.scheduler_tasks
SET status = 'active', paused_reason = NULL, consecutive_failures = 0, transient_retries = 0,
    next_run_at = $2, updated_at = now()
WHERE id = $1 AND status = 'paused' AND paused_reason IS DISTINCT FROM 'consent';

-- name: RecordTaskRunOutcome :one
-- One finished run's effect on its task, in one statement: a success resets the failure count;
-- a failure increments it and, when the caller's pause_after is positive and the new count
-- reaches it, pauses an active task with reason 'failures'. Every SET expression reads the
-- row as it was before the update, so consecutive_failures + 1 is the new count. A reported
-- outcome ends any chain of transient retries, so their count starts over.
UPDATE aura.scheduler_tasks
SET consecutive_failures = CASE WHEN sqlc.arg(succeeded)::boolean THEN 0 ELSE consecutive_failures + 1 END,
    transient_retries = 0,
    status = CASE
        WHEN NOT sqlc.arg(succeeded)::boolean AND sqlc.arg(pause_after)::integer > 0
            AND consecutive_failures + 1 >= sqlc.arg(pause_after)::integer AND status = 'active'
        THEN 'paused' ELSE status END,
    paused_reason = CASE
        WHEN NOT sqlc.arg(succeeded)::boolean AND sqlc.arg(pause_after)::integer > 0
            AND consecutive_failures + 1 >= sqlc.arg(pause_after)::integer AND status = 'active'
        THEN 'failures' ELSE paused_reason END,
    updated_at = now()
WHERE id = sqlc.arg(id)
RETURNING status, consecutive_failures, paused_reason;

-- name: ScheduleTransientRetry :one
-- Re-arm a task whose run failed on a transient model error before any tool ran (prd.md §15).
-- The next fire becomes the earlier of its regular one and now plus the delay for this retry,
-- taken from the caller's schedule. LEAST ignores a NULL, so a fired one-shot takes the retry.
-- A task past its last delay, or no longer active, is left alone and returns no row.
UPDATE aura.scheduler_tasks
SET transient_retries = transient_retries + 1,
    next_run_at = LEAST(next_run_at,
        now() + make_interval(secs => (sqlc.arg(delay_seconds)::integer[])[transient_retries + 1])),
    updated_at = now()
WHERE id = sqlc.arg(id) AND status = 'active'
    AND transient_retries < cardinality(sqlc.arg(delay_seconds)::integer[])
RETURNING next_run_at, transient_retries;

-- Only the draft review activates a message task (spec 2026-11-05 Part 2). Idempotent, so a
-- review whose answer commit is retried activates again without error.
-- name: ActivateReviewedMessageTask :execrows
UPDATE aura.scheduler_tasks SET status = 'active', updated_at = now()
WHERE id = sqlc.arg(id) AND identity_id = sqlc.arg(identity_id) AND kind = 'message'
  AND status IN ('pending_approval', 'active');

-- name: CancelReviewedMessageTask :execrows
UPDATE aura.scheduler_tasks SET status = 'cancelled', updated_at = now()
WHERE id = sqlc.arg(id) AND identity_id = sqlc.arg(identity_id) AND kind = 'message'
  AND status IN ('pending_approval', 'cancelled');

-- Deactivation cancels an identity's message tasks rather than pausing them: a paused message
-- could resume, and a message is only ever cancelled (decisions 14 and 37).
-- name: CancelIdentityMessageTasks :many
UPDATE aura.scheduler_tasks SET status = 'cancelled', updated_at = now()
WHERE identity_id = sqlc.arg(identity_id) AND kind = 'message'
  AND status IN ('pending_approval', 'active')
RETURNING id;

-- A one-shot whose time passed while it waited for approval (spec 2026-11-05 Part 3, items 5-6).
-- No age floor: a task stuck before this existed is taken on the first pass.
-- name: ListLapsedApprovals :many
SELECT id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
    step_budget, status, next_run_at, notify_route, identity_id, origin_conversation_id,
    created_at, updated_at, consecutive_failures, paused_reason, transient_retries,
    telegram_recipients, origin_tool_call_id
FROM aura.scheduler_tasks
WHERE status = 'pending_approval' AND schedule_kind = 'at' AND next_run_at <= now()
ORDER BY next_run_at
LIMIT $1
-- An edit that acquired the row before its deadline may still be committing its
-- replacement schedule. Never close the old pause from the previous MVCC version.
FOR UPDATE SKIP LOCKED;

-- name: ExpireLapsedApproval :one
-- Only the winner creates the terminal run. Return the current delivery details from
-- the cancelled row so the outbox cannot use a destination changed since the scan.
WITH expired AS (
    UPDATE aura.scheduler_tasks AS t SET status = 'cancelled', updated_at = now(),
        origin_conversation_id = sqlc.narg(home_id)::uuid,
        origin_tool_call_id = CASE WHEN t.origin_conversation_id = sqlc.narg(home_id)::uuid THEN t.origin_tool_call_id END
    WHERE t.id = sqlc.arg(task_id) AND t.identity_id = sqlc.arg(identity_id)
      AND t.status = 'pending_approval' AND t.schedule_kind = 'at'
      AND t.next_run_at = sqlc.arg(deadline) AND t.next_run_at <= now()
      AND t.origin_conversation_id IS NOT DISTINCT FROM sqlc.narg(origin_id)::uuid
    RETURNING t.id, t.notify_route, t.telegram_recipients, t.origin_conversation_id,
        t.identity_id, t.kind, t.payload
), recorded AS (
    INSERT INTO aura.agent_job_runs (id, task_id, status, summary, last_error, completed_with_hash, completed_at,
        identity_id, task_kind, task_payload, origin_conversation_id)
    SELECT sqlc.arg(run_id)::uuid, expired.id, 'failed', sqlc.arg(notice)::text,
        sqlc.arg(notice)::text, sqlc.arg(run_id)::uuid::text, now(),
        expired.identity_id, expired.kind, expired.payload, expired.origin_conversation_id FROM expired
    RETURNING task_id
)
SELECT e.notify_route, e.telegram_recipients, e.origin_conversation_id
FROM expired AS e JOIN recorded AS r ON r.task_id = e.id;

-- name: ListUpcomingForIdentity :many
-- The Activity panel's "next" list: what one identity has scheduled and will still fire (or is
-- waiting on its approval), soonest first. @kinds is cron.IdentityTaskKinds. An active task with no
-- next fire will not fire: a fired one-shot waiting for its deletion, or one that never got a fire.
SELECT id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
    step_budget, status, next_run_at, notify_route, identity_id, origin_conversation_id,
    created_at, updated_at, consecutive_failures, paused_reason, transient_retries,
    telegram_recipients, origin_tool_call_id
FROM aura.scheduler_tasks
WHERE identity_id = @identity_id AND status IN ('active', 'pending_approval')
  AND (next_run_at IS NOT NULL OR status = 'pending_approval')
  AND kind = ANY(@kinds::text[])
ORDER BY next_run_at ASC NULLS LAST, id ASC
LIMIT @row_limit;
