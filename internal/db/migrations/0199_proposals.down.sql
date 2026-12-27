-- Reverse 0199: a proposals row violates the narrowed CHECK, so the tasks and their runs go first
-- (same shape as 0190). The proposals go with the feature.
DROP TABLE IF EXISTS aura.proposals;
DROP INDEX IF EXISTS aura.scheduler_tasks_one_proposals;

DELETE FROM aura.agent_job_runs
WHERE task_id IN (SELECT id FROM aura.scheduler_tasks WHERE kind = 'proposals');
DELETE FROM aura.scheduler_tasks WHERE kind = 'proposals';

ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_kind_check;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_kind_check
    CHECK (kind IN ('reminder', 'agent_job', 'backup_postgres',
        'skill_ttl_sweep', 'identity_purge', 'sandbox_reap', 'share_expiry_sweep',
        'retention_sweep', 'memory_embed_backfill', 'observability_check',
        'memory_mention_link', 'backup_objects', 'message',
        'memory_tidy', 'mail_alert', 'mail_follow'));
