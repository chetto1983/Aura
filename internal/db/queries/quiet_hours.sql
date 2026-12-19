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
-- The person's notices held by quiet hours, locked in one order so two saves of the window take
-- turns and never deadlock. A held notice is a pending row not yet due: only the quiet-hours
-- deferral writes a pending row due later. A send that failed waits on its backoff as a failed
-- row, and a delivered or undeliverable row is done; neither is held. pending_notifications
-- carries no RLS (a daemon table, 0087), so the identity predicate is the scope.
SELECT id
FROM aura.pending_notifications
WHERE identity_id = @identity_id AND status = 'pending' AND notify_after > now()
ORDER BY id
FOR UPDATE;

-- name: RestampHeldQuietNotice :exec
-- Moves one held notice to the instant the person's new window gives it.
UPDATE aura.pending_notifications
SET notify_after = @notify_after, updated_at = now()
WHERE id = @id AND identity_id = @identity_id AND status = 'pending';
