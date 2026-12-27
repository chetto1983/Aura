-- The important-mail alerts are gone, their data included (operator, 2026-12-27): two looks a day and
-- the mail client's own notices cover what they told. What they were:
-- docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md.
--
-- Every removal is "if present": an install whose people never turned them on has none of it.
-- pending_notifications.buttons (0179) stays, for the followed mails. So does the conversation the
-- alerts were written in: it is the person's chat history.

-- A run names its task's kind and outlives the task (0184, 0189), so the runs go by kind, those of a
-- task already deleted included. A notice still waiting for the quiet hours goes with its run (0013).
-- A push notice has no foreign key to its run (0202), so it goes first.
DELETE FROM aura.push_notices
WHERE kind = 'run' AND ref IN (SELECT id FROM aura.agent_job_runs WHERE task_kind = 'mail_alert');
DELETE FROM aura.agent_job_runs WHERE task_kind = 'mail_alert';
-- A task with no handler fails on every tick, so the tasks go before the kind does.
DELETE FROM aura.scheduler_tasks WHERE kind = 'mail_alert';

DROP INDEX IF EXISTS aura.scheduler_tasks_one_mail_alert;

-- 0199's list without the kind.
ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_kind_check;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_kind_check
    CHECK (kind IN ('reminder', 'agent_job', 'backup_postgres',
        'skill_ttl_sweep', 'identity_purge', 'sandbox_reap', 'share_expiry_sweep',
        'retention_sweep', 'memory_embed_backfill', 'observability_check',
        'memory_mention_link', 'backup_objects', 'message',
        'memory_tidy', 'mail_follow', 'proposals'));

-- Policies, indexes and grants go with their tables.
DROP TABLE IF EXISTS aura.mail_alert_ledger;
DROP TABLE IF EXISTS aura.mail_alert_settings;
