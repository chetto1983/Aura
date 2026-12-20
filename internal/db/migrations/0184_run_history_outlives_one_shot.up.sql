-- A fired one-shot's runs outlive it by 48 hours (prd.md §15, 2026-12-20, operator). The task is
-- still deleted on the next tick, but 0009's ON DELETE CASCADE took its runs with it, so a reminder
-- never reached the Activity panel. A run now keeps what the panel needs of its task, survives the
-- task, and is pruned 48 hours after it ended (docs/superpowers/specs/2026-12-20-activity-panel-design.md).
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0183 was the head.
--
-- identity_id is text with no foreign key, as scheduler_tasks.identity_id is (0009, 0014): a system
-- task carries the 'local' sentinel, and one owned by a purged identity keeps firing after the
-- identity's row is gone, so a uuid foreign key would refuse its runs.
ALTER TABLE aura.agent_job_runs
    ADD COLUMN identity_id text,
    ADD COLUMN task_kind text,
    ADD COLUMN task_payload jsonb,
    ADD COLUMN origin_conversation_id uuid;

-- Every existing run has its task: until now the cascade removed a run with it.
UPDATE aura.agent_job_runs AS r
SET identity_id = t.identity_id, task_kind = t.kind, task_payload = t.payload,
    origin_conversation_id = t.origin_conversation_id
FROM aura.scheduler_tasks AS t
WHERE t.id = r.task_id;

ALTER TABLE aura.agent_job_runs
    ALTER COLUMN identity_id SET NOT NULL,
    ALTER COLUMN task_kind SET NOT NULL,
    ALTER COLUMN task_id DROP NOT NULL,
    DROP CONSTRAINT agent_job_runs_task_id_fkey,
    ADD CONSTRAINT agent_job_runs_task_id_fkey
        FOREIGN KEY (task_id) REFERENCES aura.scheduler_tasks (id) ON DELETE SET NULL;

-- The Activity panel reads one identity's runs in a day's window. The prune's `task_id IS NULL`
-- is served by 0009's agent_job_runs_task_idx: a btree indexes NULLs.
CREATE INDEX agent_job_runs_identity_started_idx ON aura.agent_job_runs (identity_id, started_at);

-- The daemon has no DELETE on the ledger: a run stays as the repudiation trail while its task
-- exists. 0009 granted aura_app only SELECT, INSERT, UPDATE, but 0001's default privileges had
-- already given it DELETE on every new table, so the grant never held (measured 2026-12-20: a plain
-- DELETE as aura_app succeeded, and the local database's ACL reads aura_app=arwd). Revoked here.
REVOKE DELETE ON aura.agent_job_runs FROM aura_app;

-- This function is the daemon's one way to remove a run, and only one whose task is gone
-- and that ended before p_ended_before; a NULL p_identity means every identity's. SECURITY
-- DEFINER, as aura.conversation_owner (0103) is: it runs as its owner aura_migrate, and
-- search_path is pinned per the PostgreSQL manual, "Writing SECURITY DEFINER Functions Safely".
-- A run's pending_notifications go with it (0013).
CREATE FUNCTION aura.prune_ended_runs(p_identity text, p_ended_before timestamptz) RETURNS bigint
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

REVOKE ALL ON FUNCTION aura.prune_ended_runs(text, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION aura.prune_ended_runs(text, timestamptz) TO aura_app;

COMMENT ON FUNCTION aura.prune_ended_runs(text, timestamptz) IS
    'Migration 0184: deletes the runs whose task is gone, that are not running and that ended '
    'before p_ended_before, for one identity or (NULL) all. The scheduler tick calls it with '
    'now() - 48h (prd.md §15, 2026-12-20); an identity purge with the identity and now(). The '
    'daemon has no DELETE on aura.agent_job_runs: this is its only way to remove a run.';

COMMENT ON TABLE aura.agent_job_runs IS
    'Per-run audit ledger (0009). A run carries its task''s identity, kind, payload and origin conversation, and outlives the task: aura.prune_ended_runs removes it 48 hours after it ended once its task is gone, or at the identity''s purge (0184). aura_app has no DELETE. completed_with_hash is the SC#2 idempotency key (UNIQUE; a duplicate completion swallows 23505).';
