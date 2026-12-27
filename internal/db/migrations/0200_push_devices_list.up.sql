-- The list of the devices that get notifications
-- (docs/superpowers/plans/2026-12-27-push-notifications-2.md): what each is called, when it was last
-- reached, since when it does not answer, and a mark on one the person removed. The mark outlives
-- the device's next start, which would otherwise save it again.
ALTER TABLE aura.push_devices
    ADD COLUMN name          text        NOT NULL DEFAULT '',
    ADD COLUMN reached_at    timestamptz,
    ADD COLUMN failing_since timestamptz,
    ADD COLUMN removed_at    timestamptz;

-- A mark holds no address: another person can turn the notifications on in the same browser, and
-- the mark is still there for the one who removed it.
ALTER TABLE aura.push_devices DROP CONSTRAINT push_devices_endpoint_hash_key;
CREATE UNIQUE INDEX push_devices_endpoint_hash_live ON aura.push_devices (endpoint_hash) WHERE removed_at IS NULL;

-- As in 0196, but it leaves the marks.
CREATE OR REPLACE FUNCTION aura.push_claim_endpoint(hash bytea) RETURNS void
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, aura
    AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended('aura.push_devices:' || encode(hash, 'hex'), 0));
    DELETE FROM aura.push_devices
    WHERE endpoint_hash = hash
      AND removed_at IS NULL
      AND identity_id IS DISTINCT FROM NULLIF(current_setting('app.current_identity', true), '')::uuid;
END;
$$;
