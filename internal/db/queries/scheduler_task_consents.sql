-- A scheduled agent_job's consent and its append-only events (migration 0165). Every statement
-- runs in the task owner's identity transaction: both tables carry owner-isolation RLS.

-- name: InsertTaskConsent :exec
INSERT INTO aura.scheduler_task_consents (
    task_id, identity_id, tool, action, recipients, domains, definition_digest, tried
)
VALUES (
    sqlc.arg(task_id), sqlc.arg(identity_id), sqlc.arg(tool), sqlc.arg(action),
    sqlc.narg(recipients)::text[], sqlc.narg(domains)::text[], sqlc.narg(definition_digest), sqlc.arg(tried)
);

-- name: InsertConsentEvent :exec
INSERT INTO aura.scheduler_task_consent_events (
    task_id, identity_id, kind, tool, action, recipients, domains, definition_digest, tried,
    run_id, source, actor, code
)
VALUES (
    sqlc.arg(task_id), sqlc.arg(identity_id), sqlc.arg(kind), sqlc.arg(tool), sqlc.arg(action),
    sqlc.narg(recipients)::text[], sqlc.narg(domains)::text[], sqlc.narg(definition_digest),
    sqlc.narg(tried), sqlc.narg(run_id), sqlc.arg(source), sqlc.arg(actor), sqlc.narg(code)
);

-- name: ListTaskConsent :many
SELECT tool, action, recipients, domains, definition_digest, tried
FROM aura.scheduler_task_consents
WHERE task_id = sqlc.arg(task_id)
ORDER BY tool, action;

-- What a chat trial ran in a conversation since a time: the calls that ended ok, and the message
-- drafts the operator resolved. A scheduled run writes its ledger rows into its origin
-- conversation too, so rows whose meta names a scheduled run are left out. A draft with a send
-- time belongs to a scheduled message, whose decline can be the system's (a task cancel, an
-- identity deactivation), so only immediate drafts count; a declined draft never got effective
-- arguments, so its original ones name its recipient. Arguments come back as text: args_raw is
-- redacted and capped, and one unreadable row must not fail the read.
-- name: ListTrialEvidence :many
SELECT ti.tool_name, COALESCE(ti.args_raw, '')::text AS args
FROM aura.tool_invocations AS ti
WHERE ti.conversation_id = sqlc.arg(conversation_id)::uuid
    AND ti.event_kind = 'end' AND ti.status = 'ok'
    AND ti.ts >= sqlc.arg(since)::timestamptz
    AND NOT COALESCE(ti.meta ? 'scheduled_run_id', false)
UNION ALL
SELECT md.registered_tool_name AS tool_name, COALESCE(md.effective_args, md.original_args)::text AS args
FROM aura.message_drafts AS md
WHERE md.conversation_id = sqlc.arg(conversation_id)::uuid::text
    AND md.status IN ('sent', 'declined') AND md.send_at IS NULL
    AND md.resolved_at >= sqlc.arg(since)::timestamptz;
