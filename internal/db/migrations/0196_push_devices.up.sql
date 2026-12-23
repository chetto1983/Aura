-- Notifications on the phone from the installed cockpit, Web Push
-- (docs/superpowers/specs/2026-12-23-push-notifications-design.md): the install's key pair and the
-- devices that turned the notifications on.
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0195 was the head.

-- The install's one VAPID pair (RFC 8292). It belongs to no person, so it has no row-level security;
-- the private half is sealed.
CREATE TABLE aura.push_keys (
    id              boolean PRIMARY KEY DEFAULT true CHECK (id),
    public_key      text    NOT NULL,
    private_key_enc bytea   NOT NULL
);
GRANT SELECT, INSERT, UPDATE ON aura.push_keys TO aura_app;
GRANT ALL ON aura.push_keys TO aura_migrate;

-- One row per person and browser; device_id is the id the browser made. endpoint_hash is the
-- endpoint's SHA-256: an address belongs to whoever saved it last.
CREATE TABLE aura.push_devices (
    identity_id   uuid        NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    device_id     uuid        NOT NULL,
    endpoint_enc  bytea       NOT NULL,
    endpoint_hash bytea       NOT NULL UNIQUE,
    p256dh        text        NOT NULL,
    auth_enc      bytea       NOT NULL,
    origin        text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (identity_id, device_id)
);
GRANT SELECT, INSERT, UPDATE, DELETE ON aura.push_devices TO aura_app;
GRANT ALL ON aura.push_devices TO aura_migrate;
ALTER TABLE aura.push_devices ENABLE ROW LEVEL SECURITY;
CREATE POLICY push_devices_owner_isolation ON aura.push_devices
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY push_devices_require_identity ON aura.push_devices
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');

-- A browser that changes hands meets the unique hash in a row the policies hide, so the claim runs
-- as its owner, as aura.prune_ended_runs (0184) does. It takes one endpoint from everybody but the
-- caller, whose own row the save updates. The lock makes a second claim of the endpoint wait for the
-- first save to commit; plpgsql, because each of its statements sees what committed before it.
CREATE FUNCTION aura.push_claim_endpoint(hash bytea) RETURNS void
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

REVOKE ALL ON FUNCTION aura.push_claim_endpoint(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION aura.push_claim_endpoint(bytea) TO aura_app;
