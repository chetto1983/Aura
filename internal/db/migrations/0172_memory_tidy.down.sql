-- Reverse 0172: a memory_tidy row violates the narrowed CHECK, so the rows and their runs go
-- first (same shape as 0150). Who had it switched on is lost; their memory is not touched.
DROP INDEX IF EXISTS aura.scheduler_tasks_one_memory_tidy;

DELETE FROM aura.agent_job_runs
WHERE task_id IN (SELECT id FROM aura.scheduler_tasks WHERE kind = 'memory_tidy');
DELETE FROM aura.scheduler_tasks WHERE kind = 'memory_tidy';

ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_kind_check;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_kind_check
    CHECK (kind IN ('reminder', 'agent_job', 'backup_postgres',
        'skill_ttl_sweep', 'identity_purge', 'sandbox_reap', 'share_expiry_sweep',
        'retention_sweep', 'memory_embed_backfill', 'observability_check',
        'memory_mention_link', 'backup_objects', 'pim_watch', 'pim_digest', 'message'));
