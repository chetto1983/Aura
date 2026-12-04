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

-- name: ListConsentPausedAgentJobs :many
-- The agent_jobs paused for their consent and owned by an identity: the tasks an upgrade notice
-- may be owed to. aura.scheduler_tasks has no row-level security, so this one read spans owners,
-- and whether a notice is owed is read in each owner's transaction (UpgradeNoticeOwed). A task
-- the 'local' sentinel owns has no upgraded_paused event (0166), so it is left out here; so is
-- one whose owner was deactivated, who can no longer ask Aura in chat as the notice says.
SELECT id, kind, schedule_kind, cron_expr, every_minutes, run_at, tz, payload,
    step_budget, status, next_run_at, notify_route, identity_id, origin_conversation_id,
    created_at, updated_at, consecutive_failures, paused_reason, transient_retries,
    telegram_recipients, origin_tool_call_id
FROM aura.scheduler_tasks
WHERE kind = 'agent_job' AND status = 'paused' AND paused_reason = 'consent'
    AND identity_id ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
    AND NOT EXISTS (SELECT 1 FROM aura.identities AS i
        WHERE i.id::text = lower(identity_id) AND i.deactivated_at IS NOT NULL)
ORDER BY created_at, id;

-- name: TryLockUpgradeNotice :one
-- The task's notice lock for the rest of the transaction, or false while another start holds it.
-- Two-key advisory locks live apart from the scheduler's one-key run claims (claim.go).
SELECT pg_try_advisory_xact_lock(
    hashtext('aura.upgrade_notified'), hashtext(sqlc.arg(task_id)::uuid::text)
)::boolean AS locked;

-- name: UpgradeNoticeOwed :one
-- A notice is owed while the task is still paused for its consent, the upgrade paused it, and no
-- notice was recorded. Read after TryLockUpgradeNotice, in its own statement, so it sees a notice
-- another start committed before this one took the lock.
SELECT EXISTS (
    SELECT 1 FROM aura.scheduler_tasks AS t
    WHERE t.id = sqlc.arg(task_id) AND t.status = 'paused' AND t.paused_reason = 'consent'
        AND EXISTS (SELECT 1 FROM aura.scheduler_task_consent_events AS e
            WHERE e.task_id = t.id AND e.kind = 'upgraded_paused')
        AND NOT EXISTS (SELECT 1 FROM aura.scheduler_task_consent_events AS e
            WHERE e.task_id = t.id AND e.kind = 'upgrade_notified')
)::boolean AS owed;
