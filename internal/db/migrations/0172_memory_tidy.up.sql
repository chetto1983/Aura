-- A person's weekly memory tidy, off until they switch it on in the cockpit
-- (docs/superpowers/specs/2026-12-12-memory-tidy-system-job-design.md).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0171 was the head.
ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_kind_check;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_kind_check
    CHECK (kind IN ('reminder', 'agent_job', 'backup_postgres',
        'skill_ttl_sweep', 'identity_purge', 'sandbox_reap', 'share_expiry_sweep',
        'retention_sweep', 'memory_embed_backfill', 'observability_check',
        'memory_mention_link', 'backup_objects', 'pim_watch', 'pim_digest', 'message',
        'memory_tidy'));

-- Two clicks on the switch, or two tabs, leave one tidy. A switched-off one is paused and keeps
-- its slot, with its conversation and its runs.
CREATE UNIQUE INDEX scheduler_tasks_one_memory_tidy
    ON aura.scheduler_tasks (identity_id)
    WHERE kind = 'memory_tidy' AND status IN ('active', 'paused');
