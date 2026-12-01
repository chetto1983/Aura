-- A scheduled agent_job's consent: what the operator approved its runs to use, on the card its
-- chat trial produced, and the append-only record of every change to it.
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0164 was the head.
-- Spec: docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md, §Storage.
--
-- identity_id on both tables, beside the spec's columns: the owner-isolation RLS of 0099 needs a
-- uuid owner on the row, and aura.scheduler_tasks keys its owner as text with no RLS (0009, 0089).
-- The writer copies the task's owner and refuses a task whose owner is not a uuid.

CREATE TABLE aura.scheduler_task_consents (
    task_id           uuid    NOT NULL REFERENCES aura.scheduler_tasks (id) ON DELETE CASCADE,
    identity_id       uuid    NOT NULL,
    tool              text    NOT NULL CHECK (length(tool) BETWEEN 1 AND 128),
    -- '' for a tool with no verb, as in aura.gateway_approval_grants (0099).
    action            text    NOT NULL DEFAULT '' CHECK (length(action) <= 128),
    -- NULL when the subject binds no recipient or domain.
    recipients        text[],
    domains           text[],
    -- NULL for a built-in tool: it changes only with an Aura release.
    definition_digest text,
    -- The card's mark: true when the chat trial ran the subject.
    tried             boolean NOT NULL,
    PRIMARY KEY (task_id, tool, action)
);

CREATE TABLE aura.scheduler_task_consent_events (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id           uuid        NOT NULL REFERENCES aura.scheduler_tasks (id) ON DELETE CASCADE,
    identity_id       uuid        NOT NULL,
    at                timestamptz NOT NULL DEFAULT now(),
    kind              text        NOT NULL CHECK (kind IN
        ('granted', 'added', 'suspended', 'reapproved', 'refused', 'upgraded_paused')),
    tool              text        NOT NULL DEFAULT '' CHECK (length(tool) <= 128),
    action            text        NOT NULL DEFAULT '' CHECK (length(action) <= 128),
    recipients        text[],
    domains           text[],
    definition_digest text,
    tried             boolean,
    run_id            uuid        REFERENCES aura.agent_job_runs (id) ON DELETE CASCADE,
    -- The card's pause token, button:<run id>|<index>, cli, migration, or run for a refusal.
    source            text        NOT NULL CHECK (length(source) BETWEEN 1 AND 256),
    -- The operator who acted, or run.
    actor             text        NOT NULL CHECK (length(actor) BETWEEN 1 AND 128)
);

CREATE INDEX scheduler_task_consent_events_task_idx ON aura.scheduler_task_consent_events (task_id, at);

-- Append-only, as aura.tool_invocations (0011, 0016): UPDATE, DELETE and TRUNCATE are refused,
-- except the cascade of a task's delete (the one-shot cleanup, an identity purge), which runs
-- after the task row is gone.
CREATE FUNCTION aura.reject_scheduler_task_consent_events_mutation() RETURNS trigger
    LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE'
        AND NOT EXISTS (SELECT 1 FROM aura.scheduler_tasks t WHERE t.id = OLD.task_id) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'aura.scheduler_task_consent_events is append-only: % is not permitted', TG_OP
        USING ERRCODE = 'insufficient_privilege';
END;
$$;

CREATE TRIGGER scheduler_task_consent_events_no_update_delete
    BEFORE UPDATE OR DELETE ON aura.scheduler_task_consent_events
    FOR EACH ROW EXECUTE FUNCTION aura.reject_scheduler_task_consent_events_mutation();

CREATE TRIGGER scheduler_task_consent_events_no_truncate
    BEFORE TRUNCATE ON aura.scheduler_task_consent_events
    FOR EACH STATEMENT EXECUTE FUNCTION aura.reject_scheduler_task_consent_events_mutation();

GRANT SELECT, INSERT, UPDATE, DELETE ON aura.scheduler_task_consents TO aura_app;
GRANT ALL                            ON aura.scheduler_task_consents TO aura_migrate;
GRANT SELECT, INSERT                 ON aura.scheduler_task_consent_events TO aura_app;
GRANT ALL                            ON aura.scheduler_task_consent_events TO aura_migrate;

-- Fail-closed owner isolation, the 0099 pair on each table.
ALTER TABLE aura.scheduler_task_consents ENABLE ROW LEVEL SECURITY;
CREATE POLICY scheduler_task_consents_owner_isolation ON aura.scheduler_task_consents
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid)
    WITH CHECK (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY scheduler_task_consents_require_identity ON aura.scheduler_task_consents
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (NULLIF(current_setting('app.current_identity', true), '') IS NOT NULL)
    WITH CHECK (NULLIF(current_setting('app.current_identity', true), '') IS NOT NULL);

ALTER TABLE aura.scheduler_task_consent_events ENABLE ROW LEVEL SECURITY;
CREATE POLICY scheduler_task_consent_events_owner_isolation ON aura.scheduler_task_consent_events
    USING (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid)
    WITH CHECK (identity_id = NULLIF(current_setting('app.current_identity', true), '')::uuid);
CREATE POLICY scheduler_task_consent_events_require_identity ON aura.scheduler_task_consent_events
    AS RESTRICTIVE FOR ALL TO aura_app
    USING (NULLIF(current_setting('app.current_identity', true), '') IS NOT NULL)
    WITH CHECK (NULLIF(current_setting('app.current_identity', true), '') IS NOT NULL);

COMMENT ON TABLE aura.scheduler_task_consents IS
    'The consent in force of a scheduled agent_job: one row per (tool, action) its runs may call, with its recipients, domains, MCP definition pin and trial mark.';
COMMENT ON TABLE aura.scheduler_task_consent_events IS
    'Append-only audit of a scheduled task''s consent: grants, additions, suspensions, re-approvals, refusals and upgrade pauses.';
