-- An agent_job is scheduled with no trial (spec
-- docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md, amended 2026-12-03:
-- "there is no trial"), so nothing marks a subject as tried any more and its card carries no ✓/⚠:
-- the trial mark goes from the consent and from its log.
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0168 was the head.
--
-- Dropping a column rewrites no row, so the log's append-only trigger is not involved; the marks
-- the column held are gone, and the down migration brings it back with every subject untried.
ALTER TABLE aura.scheduler_task_consents
    DROP COLUMN tried;

ALTER TABLE aura.scheduler_task_consent_events
    DROP COLUMN tried;

COMMENT ON TABLE aura.scheduler_task_consents IS
    'The consent in force of a scheduled agent_job: one row per destructive (tool, action) its runs may call, with the recipients a send may reach.';
