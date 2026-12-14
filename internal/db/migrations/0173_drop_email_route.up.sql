-- Mail is Gofer's (docs/superpowers/plans/2026-12-14-gofer-is-the-agents-mail.md, decisions 15
-- and 16): a fixed mail later is one send with send_at, a computed one an agent_job's own send.
-- Rows first, then the constraints, as 0109 did. Slot measured with
-- `ls internal/db/migrations/ | tail -1`: 0172 was the head.

-- A notification on email goes to the owning conversation in the cockpit. Not Telegram: that
-- route needs recipients the row does not hold.
UPDATE aura.scheduler_tasks SET notify_route = 'stdout', updated_at = now() WHERE notify_route = 'email';
UPDATE aura.pending_notifications SET notify_route = 'stdout', updated_at = now() WHERE notify_route = 'email';

-- '' is "not set": the task tool asks for a channel again.
UPDATE aura.identity_profiles SET default_notify = '' WHERE default_notify = 'email';

-- A scheduled mail was approved for the PIM's send, and is not resent through another tool
-- without a new approval. It is cancelled as CancelTask cancels a message: its draft is declined
-- first, so nothing can claim it, and a paused task loses its reason with its pause (0138).
WITH cancelled AS (
    UPDATE aura.scheduler_tasks
    SET status = 'cancelled', paused_reason = NULL, updated_at = now()
    WHERE kind = 'message' AND payload->>'channel' = 'email'
        AND status IN ('active', 'paused', 'pending_approval')
    RETURNING id
)
UPDATE aura.message_drafts AS d
SET status = 'declined', resolved_at = now(), updated_at = now()
FROM cancelled
WHERE d.scheduled_task_id = cancelled.id AND d.status IN ('pending', 'approved');

ALTER TABLE aura.scheduler_tasks
    DROP CONSTRAINT scheduler_tasks_notify_route_chk,
    ADD CONSTRAINT scheduler_tasks_notify_route_chk
        CHECK (notify_route IN ('none', 'stdout', 'telegram', 'whatsapp'));

ALTER TABLE aura.pending_notifications
    DROP CONSTRAINT pending_notifications_notify_route_chk,
    ADD CONSTRAINT pending_notifications_notify_route_chk
        CHECK (notify_route IN ('none', 'stdout', 'telegram', 'whatsapp'));

ALTER TABLE aura.identity_profiles
    DROP CONSTRAINT identity_profiles_default_notify_check,
    ADD CONSTRAINT identity_profiles_default_notify_check
        CHECK (default_notify IN ('', 'none', 'stdout', 'telegram', 'whatsapp'));
