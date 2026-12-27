-- name: InsertPendingNotification :one
-- Exactly one of run_id / steer_queue_id owns the row (migration 0109). Route and
-- identity are mandatory snapshots; cron.Store mirrors all three invariants before the
-- round trip. buttons is NULL for a notice that offers none (migration 0179).
INSERT INTO aura.pending_notifications (
    id, run_id, notify_route, body, notify_after, attempts, last_error, status,
    identity_id, steer_queue_id, telegram_user_id, buttons
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING id, run_id, notify_route, body, notify_after, attempts, last_error,
    status, created_at, updated_at, identity_id, steer_queue_id, telegram_user_id, buttons;

-- name: SweepDueNotifications :many
-- The conversation says which channel may push. The task's comes first: it is the one it was asked
-- for in, and a changed delivery (SetTaskDeliveryRow) moves it after a run. Once the task is gone,
-- the run's own (0184) stands in.
SELECT n.id, n.run_id, n.notify_route, n.body, n.notify_after, n.attempts, n.last_error,
    n.status, n.created_at, n.updated_at, n.identity_id, n.steer_queue_id, n.telegram_user_id,
    n.buttons, COALESCE(t.origin_conversation_id::text, r.origin_conversation_id::text,
        s.conversation_id, '') AS origin_conversation_id
FROM aura.pending_notifications AS n
LEFT JOIN aura.agent_job_runs AS r ON r.id = n.run_id
LEFT JOIN aura.scheduler_tasks AS t ON t.id = r.task_id
LEFT JOIN aura.steer_queue AS s ON s.id = n.steer_queue_id
WHERE n.notify_after <= now()
  AND (n.status = 'pending' OR (n.status = 'failed' AND n.attempts < $1))
ORDER BY n.notify_after ASC, n.created_at ASC
LIMIT $2
FOR UPDATE OF n SKIP LOCKED;

-- name: MarkNotificationDelivered :exec
-- A row outlives its push as a trail, but its text does not: a body can name a mail's sender and
-- subject, and this table holds those only while the push waits.
UPDATE aura.pending_notifications
SET status = 'delivered', body = '', updated_at = now()
WHERE id = $1;

-- name: MarkNotificationUndeliverable :exec
-- A push no retry can deliver (migration 0145): it leaves the sweep for good, and its text with it.
UPDATE aura.pending_notifications
SET status = 'undeliverable',
    body = '',
    attempts = attempts + 1,
    last_error = $2,
    updated_at = now()
WHERE id = $1;

-- name: MarkNotificationFailed :exec
-- The next retry waits 30 s, doubled for every earlier failed retry (attempts is read before
-- the increment), so the attempt bound spans an outage instead of being spent in one minute
-- (prd.md §15, measured 2026-10-09). The exponent is capped so a large bound cannot overflow.
-- The failure that reaches the bound ends the row's wait, so its text goes.
UPDATE aura.pending_notifications
SET status = 'failed',
    attempts = attempts + 1,
    last_error = $2,
    notify_after = now() + interval '30 seconds' * power(2, LEAST(attempts, 7)),
    body = CASE WHEN attempts + 1 >= sqlc.arg(attempt_bound)::int THEN '' ELSE body END,
    updated_at = now()
WHERE id = $1;
