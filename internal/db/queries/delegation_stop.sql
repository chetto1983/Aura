-- name: ListChatDelegationWorkers :many
-- The workers of one background job (one fan-out key) of a chat, or without a key those of every
-- job of it that has not ended. Named fields only: a payload can hold a whole history.
SELECT job.id, (job.payload->>'fanout_key')::text AS fanout_key,
    left(COALESCE(NULLIF(btrim(job.payload->>'title'), ''), btrim(job.payload->>'goal'), ''), 60)::text AS title,
    COALESCE(NULLIF(job.payload->>'child_id', ''), job.id::text)::text AS child_id,
    left(btrim(COALESCE(job.payload->>'goal', '')), 200)::text AS goal,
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
-- Ends the workers of one background job of a chat, or without a key of all of them, that have not
-- ended: one whose report is stored has. A running worker loses its lease here, so nothing it says
-- later is taken. The rows are locked in id order: two stops at once cannot hold each other.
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

-- name: CorrectDelegationWorkers :many
-- Keeps a change of the person's with every worker of one background job that has not ended, under
-- the stop's own fence and lock order. A worker that has the change by its id does not get it twice.
WITH target AS (
    SELECT job.id, COALESCE(job.payload->'corrections', '[]'::jsonb) AS corrections
    FROM aura.ingestion_jobs job
    WHERE job.identity_id = sqlc.arg(identity_id)
      AND job.job_type = 'swarm_delegation'
      AND job.payload->>'conversation_id' = sqlc.arg(conversation_id)::text
      AND job.payload->>'fanout_key' = sqlc.arg(fanout_key)::text
      AND job.status IN ('queued', 'running', 'awaiting_input')
      AND NOT job.payload ? 'pending_delivery'
    ORDER BY job.id
    FOR UPDATE
)
UPDATE aura.ingestion_jobs job
SET payload = jsonb_set(job.payload, '{corrections}', target.corrections || CASE
        WHEN target.corrections @> jsonb_build_array(jsonb_build_object('id', sqlc.arg(correction_id)::text)) THEN '[]'::jsonb
        ELSE jsonb_build_array(jsonb_build_object('id', sqlc.arg(correction_id)::text, 'text', sqlc.arg(body)::text)) END),
    updated_at = now()
FROM target WHERE job.id = target.id
RETURNING jsonb_array_length(job.payload->'corrections')::int AS kept;
