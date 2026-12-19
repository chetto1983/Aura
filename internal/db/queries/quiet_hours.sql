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
