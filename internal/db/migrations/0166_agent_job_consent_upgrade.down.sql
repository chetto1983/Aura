-- Reverse 0166: restore 0150's paused_reason list. A task paused for its consent violates the
-- narrowed list, so it goes first: it stays paused, with 'operator', the reason the narrowed list
-- has for a pause nothing lifts by itself (as 0150's down does for 'identity_deactivated').
--
-- Not reversed: the upgraded_paused events, which the consent log's append-only trigger keeps, and
-- the agent_jobs the up cancelled, which a rollback cannot tell from those cancelled since.
UPDATE aura.scheduler_tasks SET paused_reason = 'operator' WHERE paused_reason = 'consent';
ALTER TABLE aura.scheduler_tasks DROP CONSTRAINT scheduler_tasks_paused_reason_chk;
ALTER TABLE aura.scheduler_tasks ADD CONSTRAINT scheduler_tasks_paused_reason_chk
    CHECK (paused_reason IN ('operator', 'failures', 'identity_deactivated'));
