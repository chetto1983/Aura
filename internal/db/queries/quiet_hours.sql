-- name: GetIdentityQuietHours :one
-- The person's "Non disturbare" window; no row is none.
SELECT start_min, end_min FROM aura.identity_quiet_hours WHERE identity_id = $1;

-- name: SetIdentityQuietHours :exec
INSERT INTO aura.identity_quiet_hours (identity_id, start_min, end_min)
VALUES (@identity_id, @start_min, @end_min)
ON CONFLICT (identity_id) DO UPDATE SET
    start_min = EXCLUDED.start_min, end_min = EXCLUDED.end_min, updated_at = now();

-- name: DeleteIdentityQuietHours :exec
DELETE FROM aura.identity_quiet_hours WHERE identity_id = $1;

-- name: LockHeldQuietNotices :many
-- The person's notices held by quiet hours, with their task's zone, locked in one order so two
-- saves of the window take turns and never deadlock. A held notice is a pending row not yet due:
-- only the quiet-hours deferral writes a pending row due later. A send that failed waits on its
-- backoff as a failed row, and a delivered or undeliverable row is done; neither is held.
-- pending_notifications carries no RLS (a daemon table, 0087), so the identity predicate is the
-- scope.
SELECT n.id, COALESCE(t.tz, '') AS tz
FROM aura.pending_notifications AS n
LEFT JOIN aura.agent_job_runs AS r ON r.id = n.run_id
LEFT JOIN aura.scheduler_tasks AS t ON t.id = r.task_id
WHERE n.identity_id = @identity_id AND n.status = 'pending' AND n.notify_after > now()
ORDER BY n.id
FOR UPDATE OF n;

-- name: RestampHeldQuietNotice :exec
-- Moves one held notice to the instant the person's new window gives it.
UPDATE aura.pending_notifications
SET notify_after = @notify_after, updated_at = now()
WHERE id = @id AND identity_id = @identity_id AND status = 'pending';
