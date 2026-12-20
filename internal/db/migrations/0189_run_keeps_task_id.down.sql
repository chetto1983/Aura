-- Reverse 0189: the run's task id has its foreign key again, ON DELETE SET NULL as 0184 set it, and
-- the prune reads a NULL as "the task is gone". The id of a task already deleted would refuse the
-- constraint, so it becomes the NULL 0184 would have written: those runs stay, and are pruned as
-- before.
UPDATE aura.agent_job_runs AS r SET task_id = NULL
WHERE r.task_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM aura.scheduler_tasks AS t WHERE t.id = r.task_id);

ALTER TABLE aura.agent_job_runs
    ADD CONSTRAINT agent_job_runs_task_id_fkey
        FOREIGN KEY (task_id) REFERENCES aura.scheduler_tasks (id) ON DELETE SET NULL;

CREATE OR REPLACE FUNCTION aura.prune_ended_runs(p_identity text, p_ended_before timestamptz) RETURNS bigint
    LANGUAGE sql
    SECURITY DEFINER
    SET search_path = pg_catalog, aura
    AS $$
    WITH pruned AS (
        DELETE FROM aura.agent_job_runs
        WHERE task_id IS NULL
          AND status <> 'running'
          AND COALESCE(completed_at, last_heartbeat_at, started_at) < p_ended_before
          AND (p_identity IS NULL OR identity_id = p_identity)
        RETURNING 1
    )
    SELECT count(*) FROM pruned;
$$;

COMMENT ON FUNCTION aura.prune_ended_runs(text, timestamptz) IS
    'Migration 0184: deletes the runs whose task is gone, that are not running and that ended '
    'before p_ended_before, for one identity or (NULL) all. The scheduler tick calls it with '
    'now() - 48h (prd.md §15, 2026-12-20); an identity purge with the identity and now(). The '
    'daemon has no DELETE on aura.agent_job_runs: this is its only way to remove a run.';

COMMENT ON TABLE aura.agent_job_runs IS
    'Per-run audit ledger (0009). A run carries its task''s identity, kind, payload and origin conversation, and outlives the task: aura.prune_ended_runs removes it 48 hours after it ended once its task is gone, or at the identity''s purge (0184). aura_app has no DELETE. completed_with_hash is the SC#2 idempotency key (UNIQUE; a duplicate completion swallows 23505).';
