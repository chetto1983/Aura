-- Every write Aura makes to an identity's bucket, so the ingest follows the changes instead of
-- re-listing the whole bucket every minute (20,041 objects measured on the lab VM).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0173 was the head.
-- Spec: docs/superpowers/specs/2026-12-16-ingest-live-changes-design.md, §Design.
--
-- The columns after seq and identity_id are RustFS 1.0.7's PostgreSQL notification target in its
-- `access` format (crates/targets/src/target/postgres.rs), so a switch to RustFS changes only the
-- writer. key is <bucket>/<object key>. The writer sends NOTIFY aura_object_changes with the
-- identity id in the same transaction.
--
-- The FK cascades an identity purge: the ingest prunes only its own identity's rows, and a purged
-- identity has no ingest left to prune them.

CREATE TABLE aura.object_changes (
    seq          bigserial PRIMARY KEY,
    identity_id  uuid      NOT NULL REFERENCES aura.identities (id) ON DELETE CASCADE,
    event_id     text      NOT NULL UNIQUE,
    event_name   text      NOT NULL,
    key          text      NOT NULL,
    value        jsonb     NOT NULL DEFAULT '{}',
    queued_at_ms bigint    NOT NULL
);

CREATE INDEX object_changes_identity_seq_idx ON aura.object_changes (identity_id, seq);

-- The default privileges of 0001 would also give aura_app UPDATE: a recorded change is never
-- rewritten, only read and pruned.
REVOKE ALL ON aura.object_changes FROM aura_app;
GRANT SELECT, INSERT, DELETE ON aura.object_changes TO aura_app;
GRANT ALL                    ON aura.object_changes TO aura_migrate;
REVOKE ALL ON SEQUENCE aura.object_changes_seq_seq FROM aura_app;
GRANT USAGE ON SEQUENCE aura.object_changes_seq_seq TO aura_app;

-- Fail-closed owner isolation, the 0099 pair (as 0165).
ALTER TABLE aura.object_changes ENABLE ROW LEVEL SECURITY;
CREATE POLICY object_changes_owner_isolation ON aura.object_changes
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid)
    WITH CHECK (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY object_changes_require_identity ON aura.object_changes
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (NULLIF(current_setting('app.current_identity', true), '') IS NOT NULL)
    WITH CHECK (NULLIF(current_setting('app.current_identity', true), '') IS NOT NULL);

COMMENT ON TABLE aura.object_changes IS
    'Every write Aura makes to an identity bucket, in RustFS''s access notification format, followed by the ingest.';
