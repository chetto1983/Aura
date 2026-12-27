-- A removed device has no place without its mark, so its row goes: one that still holds
-- its subscription is back on the list at its next start.
DELETE FROM aura.push_devices WHERE removed_at IS NOT NULL;

CREATE OR REPLACE FUNCTION aura.push_claim_endpoint(hash bytea) RETURNS void
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, aura
    AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended('aura.push_devices:' || encode(hash, 'hex'), 0));
    DELETE FROM aura.push_devices
    WHERE endpoint_hash = hash
      AND identity_id IS DISTINCT FROM NULLIF(current_setting('app.current_identity', true), '')::uuid;
END;
$$;

DROP INDEX aura.push_devices_endpoint_hash_live;
ALTER TABLE aura.push_devices ADD CONSTRAINT push_devices_endpoint_hash_key UNIQUE (endpoint_hash);
ALTER TABLE aura.push_devices
    DROP COLUMN name,
    DROP COLUMN reached_at,
    DROP COLUMN failing_since,
    DROP COLUMN removed_at;
