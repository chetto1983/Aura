-- name: GetPushKeys :one
SELECT public_key, private_key_enc FROM aura.push_keys;

-- name: InsertPushKeysIfAbsent :exec
INSERT INTO aura.push_keys (public_key, private_key_enc) VALUES ($1, $2)
ON CONFLICT (id) DO NOTHING;

-- ReplacePushKeys names the pair it replaces, so of two that find it unreadable only one wins.
-- name: ReplacePushKeys :exec
UPDATE aura.push_keys SET public_key = sqlc.arg(public_key), private_key_enc = sqlc.arg(private_key_enc)
WHERE public_key = sqlc.arg(replaced_public_key);

-- name: ClaimPushEndpoint :exec
SELECT aura.push_claim_endpoint(sqlc.arg(endpoint_hash));

-- The same browser under a new id, as after its storage was cleared.
-- name: DeletePushDeviceTwin :exec
DELETE FROM aura.push_devices
WHERE identity_id = sqlc.arg(identity_id) AND endpoint_hash = sqlc.arg(endpoint_hash) AND device_id <> sqlc.arg(device_id);

-- xmax is 0 only on a row this statement inserted.
-- name: UpsertPushDevice :one
INSERT INTO aura.push_devices (identity_id, device_id, endpoint_enc, endpoint_hash, p256dh, auth_enc, origin)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (identity_id, device_id) DO UPDATE SET
    endpoint_enc = EXCLUDED.endpoint_enc,
    endpoint_hash = EXCLUDED.endpoint_hash,
    p256dh = EXCLUDED.p256dh,
    auth_enc = EXCLUDED.auth_enc,
    origin = EXCLUDED.origin
RETURNING (xmax = 0)::boolean AS added;

-- name: DeletePushDevice :exec
DELETE FROM aura.push_devices WHERE identity_id = $1 AND device_id = $2;

-- name: ListPushDevices :many
SELECT device_id, endpoint_enc, p256dh, auth_enc, origin FROM aura.push_devices
WHERE identity_id = $1
ORDER BY created_at, device_id;

-- By its endpoint, not its id: the browser may have saved a new subscription under the same id since.
-- name: DeletePushEndpoint :exec
DELETE FROM aura.push_devices WHERE identity_id = $1 AND endpoint_hash = $2;

-- QueuePushNotice runs in the transaction that wrote the pause. A person with no device gets no row.
-- name: QueuePushNotice :exec
INSERT INTO aura.push_notices (identity_id, kind, ref, due_at, expires_at)
SELECT p.identity_id, 'waiting', p.token, now() + interval '20 seconds', now() + interval '24 hours'
FROM aura.paused_states p
WHERE p.token = sqlc.arg(pause_token)
  AND EXISTS (SELECT 1 FROM aura.push_devices d WHERE d.identity_id = p.identity_id);

-- name: DeleteExpiredPushNotices :exec
DELETE FROM aura.push_notices WHERE expires_at <= now();

-- ClaimPushNotice takes the notice due the longest, for one minute. No transaction stays open while
-- it is sent: another sweep skips the row, and a sweep that died leaves it due again.
-- name: ClaimPushNotice :one
UPDATE aura.push_notices SET due_at = now() + interval '1 minute'
WHERE id = (
    SELECT n.id FROM aura.push_notices n
    WHERE n.due_at <= now() AND n.expires_at > now()
    ORDER BY n.due_at, n.id
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING id, identity_id, ref, told, floor(extract(epoch FROM expires_at - now()))::integer AS seconds_left;

-- name: MarkPushNoticeTold :exec
UPDATE aura.push_notices SET told = array_append(told, sqlc.arg(device_id)::uuid) WHERE id = sqlc.arg(id);

-- HoldPushNotice looks again within 5 minutes, so a window that changed meanwhile counts.
-- name: HoldPushNotice :exec
UPDATE aura.push_notices SET due_at = LEAST(now() + interval '5 minutes', sqlc.arg(quiet_until)::timestamptz)
WHERE id = sqlc.arg(id);

-- RetryPushNotice waits 30 seconds, then 1, 2 and 4 minutes, then 5 each time.
-- name: RetryPushNotice :exec
UPDATE aura.push_notices
SET due_at = now() + LEAST(interval '30 seconds' * power(2, LEAST(attempts, 4)), interval '5 minutes'),
    attempts = attempts + 1
WHERE id = $1;

-- name: DeletePushNotice :exec
DELETE FROM aura.push_notices WHERE id = $1;
