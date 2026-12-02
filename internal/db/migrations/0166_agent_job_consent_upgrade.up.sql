-- Every scheduled agent_job runs under the consent its operator approved on its trial card
-- (docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md, §Upgrade). A task
-- scheduled before the consent has none, so it stops here until a chat trial schedules it again.
-- Slot measured with `ls internal/db/migrations/ | tail -1`: 0165 was the head.
--
-- 0150's paused_reason list plus 'consent': a task paused until its consent is approved again,
-- which a resume never clears (ResumeTaskRow). The other CHECK on the column,
-- scheduler_tasks_paused_reason_iff_paused_chk (0138), holds a reason on every pause and is kept.
ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_paused_reason_chk;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_paused_reason_chk
    CHECK (paused_reason IN ('operator', 'failures', 'identity_deactivated', 'consent'));

-- An active or paused agent_job with no consent row pauses for its consent, with one
-- upgraded_paused event. A task born from a trial card already has its consent and is left alone.
-- A second pass, or a down and up again, changes no task twice and writes no second event. The
-- migration runs as aura_migrate, the tables' owner, which the consent tables' row-level security
-- does not bind. The events table keys its owner as a uuid: a task whose owner is the 'local'
-- sentinel still pauses, with no event.
WITH paused AS (
    UPDATE aura.scheduler_tasks AS t
    SET status = 'paused', paused_reason = 'consent', updated_at = now()
    WHERE t.kind = 'agent_job' AND t.status IN ('active', 'paused')
        AND t.paused_reason IS DISTINCT FROM 'consent'
        AND NOT EXISTS (SELECT 1 FROM aura.scheduler_task_consents AS c WHERE c.task_id = t.id)
    RETURNING t.id, t.identity_id
)
INSERT INTO aura.scheduler_task_consent_events (task_id, identity_id, kind, source, actor)
SELECT paused.id, paused.identity_id::uuid, 'upgraded_paused', 'migration', 'migration'
FROM paused
WHERE paused.identity_id ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
    AND NOT EXISTS (SELECT 1 FROM aura.scheduler_task_consent_events AS e
        WHERE e.task_id = paused.id AND e.kind = 'upgraded_paused');

-- An agent_job still waiting for the approval its creation parked is cancelled: that approval no
-- longer exists for an agent_job, which a trial card now creates already approved.
UPDATE aura.scheduler_tasks
SET status = 'cancelled', updated_at = now()
WHERE kind = 'agent_job' AND status = 'pending_approval';
