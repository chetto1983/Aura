-- A scheduled agent_job's consent binds its destructive calls only (spec
-- docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md, amended 2026-12-03),
-- so nothing writes a subject's domains or its MCP definition pin any more: both columns go.
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0167 was the head.
--
-- 0167's `code` CHECK still accepts 'domain'. The events table is append-only, so a refusal a run
-- wrote before this migration keeps its code; narrowing the CHECK would validate those rows and
-- abort the migration, and no row may be rewritten to pass it. Nothing writes 'domain' now.
--
-- Dropping a column rewrites no row, so the log's append-only trigger is not involved; the values
-- the dropped columns held are gone, and the down migration brings the columns back empty.
ALTER TABLE aura.scheduler_task_consents
    DROP COLUMN domains,
    DROP COLUMN definition_digest;

ALTER TABLE aura.scheduler_task_consent_events
    DROP COLUMN domains,
    DROP COLUMN definition_digest;

COMMENT ON TABLE aura.scheduler_task_consents IS
    'The consent in force of a scheduled agent_job: one row per destructive (tool, action) its runs may call, with the recipients a send may reach and its trial mark.';
COMMENT ON COLUMN aura.scheduler_task_consent_events.code IS
    'For a refused event, the refusal code: outside_consent or recipient (domain only on a refusal written before 0168). NULL otherwise.';
