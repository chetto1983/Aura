-- The delegation loops wake on work (plans/2026-12-26-host-sized-limits.md, Task 2). Their work
-- starts at three kinds of write, made from a dozen store methods: a job created, a job's status
-- changed (a claim, a retry, a park, an unpark, a child's end), and a worker's pause answered. A
-- trigger on each table sends the owning identity on aura_ingestion_jobs, so no writer can forget
-- to; CreateBatch stops sending it itself.
--
-- NOTIFY delivers at commit and not at all on rollback, and folds the identical notifications of
-- one transaction into one (PostgreSQL manual, NOTIFY, "Description"): a batch of rows for one
-- identity wakes its listeners once. A heartbeat or an idempotent re-create, which change no
-- status, send nothing: UPDATE OF fires when the column is in the SET list, so WHEN compares the
-- values (CREATE TRIGGER, "Notes").
--
-- Not SECURITY DEFINER: the function reads no table, and pg_notify is executable by PUBLIC.
CREATE FUNCTION aura.notify_ingestion_jobs() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    PERFORM pg_notify('aura_ingestion_jobs', NEW.identity_id::text);
    RETURN NULL;
END;
$$;

CREATE TRIGGER ingestion_jobs_notify_insert
    AFTER INSERT ON aura.ingestion_jobs
    FOR EACH ROW
    EXECUTE FUNCTION aura.notify_ingestion_jobs();

CREATE TRIGGER ingestion_jobs_notify_status
    AFTER UPDATE OF status ON aura.ingestion_jobs
    FOR EACH ROW
    WHEN (OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION aura.notify_ingestion_jobs();

-- identity_id is nullable on paused_states (0027); a worker pause always carries it, and a row
-- without one would send an empty payload no listener can use.
CREATE TRIGGER paused_states_notify_worker_answer
    AFTER UPDATE OF resumed_at ON aura.paused_states
    FOR EACH ROW
    WHEN (OLD.resumed_at IS NULL AND NEW.resumed_at IS NOT NULL
          AND NEW.owning_worker_id IS NOT NULL AND NEW.identity_id IS NOT NULL)
    EXECUTE FUNCTION aura.notify_ingestion_jobs();
