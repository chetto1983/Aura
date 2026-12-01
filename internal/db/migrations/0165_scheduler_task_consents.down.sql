-- Reverts 0165: scheduled tasks carry no consent again.
DROP TABLE IF EXISTS aura.scheduler_task_consent_events;
DROP FUNCTION IF EXISTS aura.reject_scheduler_task_consent_events_mutation();
DROP TABLE IF EXISTS aura.scheduler_task_consents;
