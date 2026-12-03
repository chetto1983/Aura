-- A scheduled agent_job's consent and its append-only events (migration 0165). Every statement
-- runs in the task owner's identity transaction: both tables carry owner-isolation RLS.

-- name: InsertTaskConsent :exec
INSERT INTO aura.scheduler_task_consents (
    task_id, identity_id, tool, action, recipients
)
VALUES (
    sqlc.arg(task_id), sqlc.arg(identity_id), sqlc.arg(tool), sqlc.arg(action),
    sqlc.narg(recipients)::text[]
);

-- name: InsertConsentEvent :exec
INSERT INTO aura.scheduler_task_consent_events (
    task_id, identity_id, kind, tool, action, recipients,
    run_id, source, actor, code
)
VALUES (
    sqlc.arg(task_id), sqlc.arg(identity_id), sqlc.arg(kind), sqlc.arg(tool), sqlc.arg(action),
    sqlc.narg(recipients)::text[], sqlc.narg(run_id), sqlc.arg(source), sqlc.arg(actor), sqlc.narg(code)
);

-- name: ListTaskConsent :many
SELECT tool, action, recipients
FROM aura.scheduler_task_consents
WHERE task_id = sqlc.arg(task_id)
ORDER BY tool, action;
