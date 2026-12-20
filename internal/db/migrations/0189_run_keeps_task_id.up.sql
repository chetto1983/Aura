-- A deleted one-shot's runs keep their task's id (operator, 2026-12-20). Under 0184 the delete set
-- it NULL, so the Activity panel could not tell a one-shot's retries from another one-shot's runs:
-- the four retries of a failed agent_job showed as four rows, the storm CollapseRetries folds into
-- one. The id now stays with no foreign key, as identity_id does, and "the task is gone" is read
-- from scheduler_tasks instead of from a NULL.
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0188 was the head.
--
-- A run whose task went under 0184 keeps its NULL: nothing can name its task any more, and the
-- prune's NOT EXISTS takes it all the same.
--
-- The prune loses 0184's index path (agent_job_runs_task_idx on the NULLs): NOT EXISTS is a hash
-- anti-join over the whole ledger, every tick (the lab VM held 16K runs on 2026-12-20; the scan's
-- time there is not measured yet). Revisit at about 50 ms a tick or 500K runs, by pruning less
-- often, not by an index on the runs: the selective predicate lives in scheduler_tasks.
ALTER TABLE aura.agent_job_runs DROP CONSTRAINT agent_job_runs_task_id_fkey;

-- CREATE OR REPLACE keeps the owner and the grants 0184 set (EXECUTE for aura_app, none for
-- PUBLIC), but a function's other properties are the new definition's, so SECURITY DEFINER and the
-- pinned search_path are stated again, as 0184 wrote them.
CREATE OR REPLACE FUNCTION aura.prune_ended_runs(p_identity text, p_ended_before timestamptz) RETURNS bigint
    LANGUAGE sql
    SECURITY DEFINER
    SET search_path = pg_catalog, aura
    AS $$
    WITH pruned AS (
        DELETE FROM aura.agent_job_runs AS r
        WHERE NOT EXISTS (SELECT 1 FROM aura.scheduler_tasks AS t WHERE t.id = r.task_id)
          AND r.status <> 'running'
          AND COALESCE(r.completed_at, r.last_heartbeat_at, r.started_at) < p_ended_before
          AND (p_identity IS NULL OR r.identity_id = p_identity)
        RETURNING 1
    )
    SELECT count(*) FROM pruned;
$$;

COMMENT ON FUNCTION aura.prune_ended_runs(text, timestamptz) IS
    'Migrations 0184 and 0189: deletes the runs whose task is gone, that are not running and that '
    'ended before p_ended_before, for one identity or (NULL) all. The scheduler tick calls it with '
    'now() - 48h (prd.md §15, 2026-12-20); an identity purge with the identity, for every ended run. The '
    'daemon has no DELETE on aura.agent_job_runs: this is its only way to remove a run.';

COMMENT ON TABLE aura.agent_job_runs IS
    'Per-run audit ledger (0009). A run carries its task''s id, identity, kind, payload and origin conversation, and outlives the task: task_id has no foreign key (0189), and aura.prune_ended_runs removes the run 48 hours after it ended once its task is gone, or at the identity''s purge (0184). aura_app has no DELETE. completed_with_hash is the SC#2 idempotency key (UNIQUE; a duplicate completion swallows 23505).';
