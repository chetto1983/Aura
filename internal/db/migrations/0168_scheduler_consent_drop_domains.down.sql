-- Reverse 0168: the domain and definition-pin columns come back, nullable and empty.
ALTER TABLE aura.scheduler_task_consents
    ADD COLUMN domains text[],
    ADD COLUMN definition_digest text;

ALTER TABLE aura.scheduler_task_consent_events
    ADD COLUMN domains text[],
    ADD COLUMN definition_digest text;

COMMENT ON TABLE aura.scheduler_task_consents IS
    'The consent in force of a scheduled agent_job: one row per (tool, action) its runs may call, with its recipients, domains, MCP definition pin and trial mark.';
COMMENT ON COLUMN aura.scheduler_task_consent_events.code IS
    'For a refused event, the refusal code: outside_consent, recipient or domain. NULL otherwise.';
