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
