-- Reverse 0169: the trial mark comes back as 0165 made it, NOT NULL on the consent and nullable
-- on its log. The marks dropped are gone: every existing consent row reads untried (false), the
-- default is dropped again at once, and the log's rows read NULL.
ALTER TABLE aura.scheduler_task_consents
    ADD COLUMN tried boolean NOT NULL DEFAULT false;
ALTER TABLE aura.scheduler_task_consents
    ALTER COLUMN tried DROP DEFAULT;

ALTER TABLE aura.scheduler_task_consent_events
    ADD COLUMN tried boolean;

COMMENT ON TABLE aura.scheduler_task_consents IS
    'The consent in force of a scheduled agent_job: one row per destructive (tool, action) its runs may call, with the recipients a send may reach and its trial mark.';
