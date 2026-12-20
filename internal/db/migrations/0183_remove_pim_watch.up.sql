-- The PIM watch is gone: mail alerts (0175) replaced it, and the PIM it read is retired
-- (docs/superpowers/plans/2026-12-19-remove-the-pim.md, Task 2).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0182 was the head.
--
-- Every removal is "if present": an install that never ran the watch has none of these tasks, and
-- one that did has only what the person left of them.

-- A task with no handler fails on every tick, so the tasks and their runs go before the kind does.
DELETE FROM aura.agent_job_runs
WHERE task_id IN (
    SELECT id FROM aura.scheduler_tasks WHERE kind IN ('pim_watch', 'pim_digest')
);
DELETE FROM aura.scheduler_tasks WHERE kind IN ('pim_watch', 'pim_digest');

DROP INDEX IF EXISTS aura.scheduler_tasks_one_pim_digest;
DROP INDEX IF EXISTS aura.scheduler_tasks_one_pim_watch;

-- 0175's list without the two kinds.
ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_kind_check;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_kind_check
    CHECK (kind IN ('reminder', 'agent_job', 'backup_postgres',
        'skill_ttl_sweep', 'identity_purge', 'sandbox_reap', 'share_expiry_sweep',
        'retention_sweep', 'memory_embed_backfill', 'observability_check',
        'memory_mention_link', 'backup_objects', 'message',
        'memory_tidy', 'mail_alert'));

-- What points at a label goes before it. Policies, indexes and grants go with their tables.
DROP TABLE IF EXISTS aura.pim_watch_verdicts;
DROP TABLE IF EXISTS aura.pim_watch_rules;
DROP TABLE IF EXISTS aura.pim_watch_corrections;
DROP TABLE IF EXISTS aura.pim_watch_labels;
DROP TABLE IF EXISTS aura.pim_watch_cursors;
DROP TABLE IF EXISTS aura.pim_watch_settings;
DROP TABLE IF EXISTS aura.pim_watch_accounts;
