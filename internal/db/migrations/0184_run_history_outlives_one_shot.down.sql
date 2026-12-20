-- Reverse 0184: runs cascade with their task again. A run whose task is already gone cannot
-- satisfy NOT NULL task_id, so it is deleted first, with its notifications (0013): rolling back
-- loses up to 48 hours of fired one-shots' history.
DROP FUNCTION IF EXISTS aura.prune_ended_runs(text, timestamptz);
-- The DELETE 0001's default privileges had given aura_app, as it was before 0184.
GRANT DELETE ON aura.agent_job_runs TO aura_app;
DROP INDEX IF EXISTS aura.agent_job_runs_identity_started_idx;

DELETE FROM aura.agent_job_runs WHERE task_id IS NULL;

ALTER TABLE aura.agent_job_runs
    DROP CONSTRAINT agent_job_runs_task_id_fkey,
    ADD CONSTRAINT agent_job_runs_task_id_fkey
        FOREIGN KEY (task_id) REFERENCES aura.scheduler_tasks (id) ON DELETE CASCADE,
    ALTER COLUMN task_id SET NOT NULL,
    DROP COLUMN origin_conversation_id,
    DROP COLUMN task_payload,
    DROP COLUMN task_kind,
    DROP COLUMN identity_id;

COMMENT ON TABLE aura.agent_job_runs IS
    'Per-run audit ledger (Slice 6 / Phase 10). Audit-forever (no aura_app DELETE, PRD OQ4). completed_with_hash is the SC#2 idempotency key (UNIQUE; a duplicate completion swallows 23505).';
