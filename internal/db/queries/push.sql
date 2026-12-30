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

-- LockPushDevices finds a browser among the person's rows by its id, or by its address when its
-- storage was cleared, and says which are marked removed. A removal waits for the save, or is seen.
-- name: LockPushDevices :many
SELECT (removed_at IS NOT NULL)::boolean AS removed FROM aura.push_devices
WHERE identity_id = sqlc.arg(identity_id)
  AND (device_id = sqlc.arg(device_id) OR endpoint_hash = sqlc.arg(endpoint_hash))
FOR UPDATE;

-- What a save replaces: the same browser under another id, and the mark of one that comes back.
-- name: DeleteReplacedPushDevices :exec
DELETE FROM aura.push_devices
WHERE identity_id = sqlc.arg(identity_id)
  AND (device_id = sqlc.arg(device_id) OR endpoint_hash = sqlc.arg(endpoint_hash))
  AND (device_id <> sqlc.arg(device_id) OR removed_at IS NOT NULL);

-- xmax is 0 only on a row this statement inserted. A failure is the address's, not the browser's.
-- name: UpsertPushDevice :one
INSERT INTO aura.push_devices (identity_id, device_id, endpoint_enc, endpoint_hash, p256dh, auth_enc, origin, name)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (identity_id, device_id) DO UPDATE SET
    endpoint_enc = EXCLUDED.endpoint_enc,
    endpoint_hash = EXCLUDED.endpoint_hash,
    p256dh = EXCLUDED.p256dh,
    auth_enc = EXCLUDED.auth_enc,
    origin = EXCLUDED.origin,
    name = EXCLUDED.name,
    failing_since = CASE WHEN push_devices.endpoint_hash = EXCLUDED.endpoint_hash THEN push_devices.failing_since END
RETURNING (xmax = 0)::boolean AS added;

-- MarkPushDeviceRemoved keeps the row: a deleted one would be saved again at the device's next start.
-- name: MarkPushDeviceRemoved :exec
UPDATE aura.push_devices SET removed_at = now() WHERE identity_id = $1 AND device_id = $2 AND removed_at IS NULL;

-- A sign-out: the device renews itself when its person signs in again, unless they removed it.
-- name: DeletePushDevice :exec
DELETE FROM aura.push_devices WHERE identity_id = $1 AND device_id = $2 AND removed_at IS NULL;

-- name: ListPushDevices :many
SELECT device_id, endpoint_enc, p256dh, auth_enc, origin FROM aura.push_devices
WHERE identity_id = $1 AND removed_at IS NULL
ORDER BY created_at, device_id;

-- name: ListPushDeviceStates :many
SELECT device_id, name, reached_at, failing_since FROM aura.push_devices
WHERE identity_id = $1 AND removed_at IS NULL
ORDER BY created_at, device_id;

-- How a device answered is written by its endpoint, not its id: the browser may have saved a new
-- subscription under the same id since. A device removed meanwhile keeps its mark.
-- name: DeletePushEndpoint :exec
DELETE FROM aura.push_devices WHERE identity_id = $1 AND endpoint_hash = $2 AND removed_at IS NULL;

-- name: MarkPushDeviceReached :exec
UPDATE aura.push_devices SET reached_at = now(), failing_since = NULL
WHERE identity_id = $1 AND endpoint_hash = $2 AND removed_at IS NULL;

-- A device reached since the failed send began, by another notice, is not failing.
-- name: MarkPushDeviceFailing :exec
UPDATE aura.push_devices SET failing_since = COALESCE(failing_since, now())
WHERE identity_id = sqlc.arg(identity_id) AND endpoint_hash = sqlc.arg(endpoint_hash) AND removed_at IS NULL
  AND (reached_at IS NULL OR reached_at < now() - make_interval(secs => sqlc.arg(took_seconds)::double precision));

-- name: DropFailingPushDevice :execrows
DELETE FROM aura.push_devices
WHERE identity_id = $1 AND endpoint_hash = $2 AND removed_at IS NULL AND failing_since <= now() - interval '7 days';

-- QueuePushNotice runs in the transaction that wrote the pause. A person with no device gets no row.
-- name: QueuePushNotice :exec
INSERT INTO aura.push_notices (identity_id, kind, ref, due_at, expires_at)
SELECT p.identity_id, 'waiting', p.token, now() + interval '20 seconds', now() + interval '24 hours'
FROM aura.paused_states p
WHERE p.token = sqlc.arg(pause_token)
  AND EXISTS (SELECT 1 FROM aura.push_devices d WHERE d.identity_id = p.identity_id AND d.removed_at IS NULL);

-- QueueRunNotice runs once the run's result is in its conversation. The run names its person, since
-- neither table has row-level security. A run queued twice is told once.
-- name: QueueRunNotice :exec
INSERT INTO aura.push_notices (identity_id, kind, ref, due_at, expires_at)
SELECT sqlc.arg(identity_id)::uuid, 'run', r.id, now() + interval '20 seconds', now() + interval '24 hours'
FROM aura.agent_job_runs r
WHERE r.id = sqlc.arg(run_id) AND r.identity_id = sqlc.arg(identity_id)::uuid::text
  AND EXISTS (SELECT 1 FROM aura.push_devices d WHERE d.identity_id = sqlc.arg(identity_id)::uuid AND d.removed_at IS NULL)
ON CONFLICT (kind, ref) DO NOTHING;

-- QueueJobNotice runs in the transaction that settles a job's answer. Its ref is the job's first
-- worker, because a ref is a uuid and the job's own key is not. A job queued twice is told once.
-- name: QueueJobNotice :exec
INSERT INTO aura.push_notices (identity_id, kind, ref, due_at, expires_at)
SELECT j.identity_id, 'job', j.id, now() + interval '20 seconds', now() + interval '24 hours'
FROM aura.ingestion_jobs j
WHERE j.identity_id = sqlc.arg(identity_id)
  AND j.job_type = 'swarm_delegation'
  AND j.payload->>'fanout_key' = sqlc.arg(fanout_key)::text
  AND EXISTS (SELECT 1 FROM aura.push_devices d WHERE d.identity_id = j.identity_id AND d.removed_at IS NULL)
ORDER BY j.created_at, j.id
LIMIT 1
ON CONFLICT (kind, ref) DO NOTHING;

-- name: DeleteExpiredPushNotices :exec
DELETE FROM aura.push_notices WHERE expires_at <= now();

-- ClaimPushNotice takes the notice due the longest, for one minute. No transaction stays open while
-- it is sent: another sweep skips the row, and a sweep that died leaves it due again.
-- A disabled person's notices are left to expire.
-- name: ClaimPushNotice :one
UPDATE aura.push_notices SET due_at = now() + interval '1 minute'
WHERE id = (
    SELECT n.id FROM aura.push_notices n
    WHERE n.due_at <= now() AND n.expires_at > now()
      AND NOT EXISTS (SELECT 1 FROM aura.identities i WHERE i.id = n.identity_id AND i.deactivated_at IS NOT NULL)
    ORDER BY n.due_at, n.id
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING id, identity_id, kind, ref, told, floor(extract(epoch FROM expires_at - now()))::integer AS seconds_left;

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
