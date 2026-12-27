-- name: InsertRun :one
-- A run copies its task's owner, kind, payload and conversation, so it outlives the task (0184).
-- A task that is gone inserts nothing, and the caller reads no row as an error. FOR KEY SHARE is
-- the lock the dropped foreign key took (0189): a delete committing meanwhile makes the task gone.
INSERT INTO aura.agent_job_runs (id, task_id, status, step_budget,
    identity_id, task_kind, task_payload, origin_conversation_id)
SELECT sqlc.arg(id)::uuid, t.id, 'running', sqlc.narg(step_budget)::integer,
    t.identity_id, t.kind, t.payload, t.origin_conversation_id
FROM aura.scheduler_tasks AS t
WHERE t.id = sqlc.arg(task_id)::uuid
FOR KEY SHARE OF t
RETURNING id, task_id, status, step_budget, started_at, last_heartbeat_at,
    completed_with_hash, summary, last_error, missed_since, paused_state_token, completed_at,
    identity_id, task_kind, task_payload, origin_conversation_id;

-- name: GetRun :one
SELECT id, task_id, status, step_budget, started_at, last_heartbeat_at,
    completed_with_hash, summary, last_error, missed_since, paused_state_token, completed_at,
    identity_id, task_kind, task_payload, origin_conversation_id
FROM aura.agent_job_runs
WHERE id = $1;

-- name: ListRunsForTask :many
SELECT id, task_id, status, step_budget, started_at, last_heartbeat_at,
    completed_with_hash, summary, last_error, missed_since, paused_state_token, completed_at,
    identity_id, task_kind, task_payload, origin_conversation_id
FROM aura.agent_job_runs
WHERE task_id = $1
ORDER BY started_at DESC
LIMIT $2 OFFSET $3;

-- name: CompleteRun :exec
UPDATE aura.agent_job_runs
SET status = $2, summary = $3, last_error = $4, completed_with_hash = $5, completed_at = now()
WHERE id = $1;

-- name: SetRunConversation :exec
-- InsertRun copied the chat the task was asked for in; the run is told in this one.
UPDATE aura.agent_job_runs SET origin_conversation_id = $2 WHERE id = $1;

-- name: ScanStaleRuns :many
SELECT id, task_id
FROM aura.agent_job_runs
WHERE status = 'running'
  AND last_heartbeat_at < now() - make_interval(secs => $1);

-- name: MarkUnknownRecovery :exec
UPDATE aura.agent_job_runs
SET status = 'unknown_recovery', missed_since = now()
WHERE id = $1;

-- name: ListRunsForIdentity :many
-- agent_job_runs has no RLS: its identity_id, copied from the task when the run opened, is the
-- isolation, and keeps a fired one-shot's runs readable after its task is deleted (0184).
-- @kinds is what the Activity panel shows (cron.IdentityTaskKinds minus the mail sweep, which runs
-- every few minutes, and the proposals).
SELECT id, task_id, status, step_budget, started_at, last_heartbeat_at,
    completed_with_hash, summary, last_error, missed_since, paused_state_token, completed_at,
    identity_id, task_kind, task_payload, origin_conversation_id
FROM aura.agent_job_runs
WHERE identity_id = @identity_id AND task_kind = ANY(@kinds::text[])
  AND started_at >= @from_time AND started_at < @to_time
ORDER BY started_at ASC, id ASC;

-- name: PruneEndedRuns :one
-- The daemon has no DELETE on the ledger: aura.prune_ended_runs (0184) removes the runs whose
-- task is gone and that ended before @ended_before, for one identity or, when NULL, all of them.
SELECT aura.prune_ended_runs(sqlc.narg(identity_id)::text, sqlc.arg(ended_before)::timestamptz)::bigint AS pruned;
