-- Reverse 0167: the refused events lose their code, as before it.
ALTER TABLE aura.scheduler_task_consent_events DROP COLUMN code;
