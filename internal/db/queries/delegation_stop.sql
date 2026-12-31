-- name: ListChatDelegationWorkers :many
-- The workers of one background job (one fan-out key) of a chat, or without a key those of every
-- job of the chat that has not ended. Named fields only: a payload can hold a parked worker's whole
-- history. worked is a worker that did its part, whose report may still be on its way.
SELECT job.id, (job.payload->>'fanout_key')::text AS fanout_key,
    left(COALESCE(NULLIF(btrim(job.payload->>'title'), ''), btrim(job.payload->>'goal'), ''), 60)::text AS title,
    COALESCE(NULLIF(job.payload->>'child_id', ''), job.id::text)::text AS child_id,
    job.status, job.created_at,
    (job.payload ? 'pending_delivery')::boolean AS reported,
    (job.status = 'succeeded'
     OR COALESCE(job.payload->'pending_delivery'->>'target_status', '') = 'succeeded')::boolean AS worked
FROM aura.ingestion_jobs job
WHERE job.identity_id = sqlc.arg(identity_id)
  AND job.job_type = 'swarm_delegation'
  AND job.payload->>'conversation_id' = sqlc.arg(conversation_id)::text
  AND CASE WHEN sqlc.narg(fanout_key)::text IS NOT NULL THEN job.payload->>'fanout_key' = sqlc.narg(fanout_key)::text
      ELSE job.payload->>'fanout_key' IN (
          SELECT open.payload->>'fanout_key' FROM aura.ingestion_jobs open
          WHERE open.identity_id = sqlc.arg(identity_id)
            AND open.job_type = 'swarm_delegation'
            AND open.payload->>'conversation_id' = sqlc.arg(conversation_id)::text
            AND open.status IN ('queued', 'running', 'awaiting_input'))
      END
ORDER BY job.created_at, COALESCE((job.payload->>'goal_index')::int, 0), job.id;

-- name: StopDelegationWorkers :many
-- Ends the workers of one background job of a chat, or without a key of all of them, that are still
-- at work or wait. The stop is this write alone: a running worker loses its lease with it, so nothing
-- it says later is taken, whether or not its process hears of the stop. A worker whose report is
-- already stored has ended, and is left to deliver it. The rows are locked in one order, so that two
-- stops at once cannot hold each other.
WITH target AS (
    SELECT job.id, job.status AS prior_status
    FROM aura.ingestion_jobs job
    WHERE job.identity_id = sqlc.arg(identity_id)
      AND job.job_type = 'swarm_delegation'
      AND job.payload->>'conversation_id' = sqlc.arg(conversation_id)::text
      AND (sqlc.narg(fanout_key)::text IS NULL OR job.payload->>'fanout_key' = sqlc.narg(fanout_key)::text)
      AND job.status IN ('queued', 'running', 'awaiting_input')
      AND NOT job.payload ? 'pending_delivery'
    ORDER BY job.id
    FOR UPDATE
), stopped AS (
    UPDATE aura.ingestion_jobs job
    SET status = 'canceled', locked_by = NULL, locked_until = NULL,
        completed_at = now(), updated_at = now()
    FROM target WHERE job.id = target.id
    RETURNING job.*, target.prior_status
), events AS (
    INSERT INTO aura.ingestion_events (
        identity_id, entity_type, entity_id, job_id, from_status, to_status,
        event_type, message, attempt_generation, lease_generation
    )
    SELECT stopped.identity_id, 'ingestion_job', stopped.id, stopped.id,
           stopped.prior_status, 'canceled', 'swarm_delegation.canceled',
           'stopped by the person', stopped.attempt_generation, stopped.lease_generation
    FROM stopped
    RETURNING job_id
)
SELECT stopped.id, stopped.prior_status, stopped.payload FROM stopped JOIN events ON events.job_id = stopped.id;
