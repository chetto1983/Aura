-- A person's "Non disturbare" (operator, 2026-12-18), which replaces the one window an env var
-- set for the whole appliance: the minutes of the day, on the task's zone's wall clock, when a
-- notice that is neither destructive nor immediate waits for the window's end. A person with no
-- row has no quiet hours. start_min after end_min wraps midnight; equal is no window.
CREATE TABLE aura.identity_quiet_hours (
    identity_id uuid        PRIMARY KEY REFERENCES aura.identities (id) ON DELETE CASCADE,
    start_min   integer     NOT NULL CHECK (start_min BETWEEN 0 AND 1439),
    end_min     integer     NOT NULL CHECK (end_min BETWEEN 0 AND 1439),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (start_min <> end_min)
);
GRANT SELECT, INSERT, UPDATE, DELETE ON aura.identity_quiet_hours TO aura_app;
GRANT ALL ON aura.identity_quiet_hours TO aura_migrate;
ALTER TABLE aura.identity_quiet_hours ENABLE ROW LEVEL SECURITY;
CREATE POLICY identity_quiet_hours_owner_isolation ON aura.identity_quiet_hours
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY identity_quiet_hours_require_identity ON aura.identity_quiet_hours
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (current_setting('app.current_identity', true) IS NOT NULL
           AND current_setting('app.current_identity', true) <> '');
